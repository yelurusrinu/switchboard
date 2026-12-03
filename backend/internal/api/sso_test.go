package api

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

/**
 * The sign-in flow, end to end, against a fake identity provider.
 *
 * A real provider cannot be reached from a test, so this stands one up: it
 * publishes a JWKS, answers the token endpoint, and mints ID tokens with a
 * throwaway key. Everything else is the real code path — the same handlers,
 * the same verifier, the same store.
 *
 * The cases that matter are the refusals. A sign-in that works is one
 * behaviour; the reasons a sign-in must *not* work are the security of this
 * feature, and each of them is a way in if it is missing.
 */

type fakeIdP struct {
	key      *rsa.PrivateKey
	server   *httptest.Server
	issuer   string
	clientID string

	// nonce last handed out through an authorize redirect. The IdP echoes it
	// into the token, as a real one does.
	nonce string
	// tokenRequests counts exchanges, so a test can prove a code was not
	// redeemed twice.
	tokenRequests int
	// overrideClaims spoils the minted token in one specific way.
	overrideClaims func(map[string]any)
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}
	idp := &fakeIdP{key: key, clientID: "test-client"}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		full := make([]byte, 8)
		binary.BigEndian.PutUint64(full, uint64(key.E))
		exponent := bytes.TrimLeft(full, "\x00")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kid": "test-key",
				"kty": "RSA",
				"alg": "RS256",
				"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(exponent),
			}},
		})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		idp.tokenRequests++
		_ = r.ParseForm()
		claims := map[string]any{
			"iss":            idp.issuer,
			"aud":            idp.clientID,
			"sub":            "google_person",
			"token_use":      "id",
			"exp":            time.Now().Add(time.Hour).Unix(),
			"iat":            time.Now().Unix(),
			"nonce":          idp.nonce,
			"email":          "person@equal.in",
			"email_verified": true,
			"name":           "A Person",
		}
		if idp.overrideClaims != nil {
			idp.overrideClaims(claims)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id_token":   idp.mint(t, claims),
			"token_type": "Bearer",
		})
	})

	idp.server = httptest.NewServer(mux)
	idp.issuer = idp.server.URL
	t.Cleanup(idp.server.Close)
	return idp
}

func (f *fakeIdP) mint(t *testing.T, claims map[string]any) string {
	t.Helper()
	encode := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signing := encode(map[string]any{"alg": "RS256", "kid": "test-key", "typ": "JWT"}) + "." + encode(claims)
	digest := sha256.Sum256([]byte(signing))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// ssoServer wires the API server to the fake provider.
func ssoServer(t *testing.T, idp *fakeIdP, domains ...string) (*Server, http.Handler) {
	t.Helper()
	if len(domains) == 0 {
		domains = []string{"equal.in"}
	}
	srv, _ := newTestServer(t)
	srv.SSO = SSOConfig{
		Issuer:         idp.issuer,
		Domain:         strings.TrimPrefix(idp.server.URL, "http://"),
		ClientID:       idp.clientID,
		ClientSecret:   "test-secret",
		RedirectURL:    "https://manager.example.com/api/v1/auth/sso/callback",
		AllowedDomains: domains,
	}
	// The fake provider speaks plain HTTP on a local port, so the token
	// exchange has to be redirected there: the handler builds an https URL from
	// the configured domain, which is correct in production and unreachable in
	// a test.
	srv.SSOHTTPClient = &http.Client{
		Transport: rewriteToLocal{target: idp.server.URL},
	}
	return srv, srv.Routes(nil)
}

// rewriteToLocal sends the token exchange to the test provider.
type rewriteToLocal struct{ target string }

func (r rewriteToLocal) RoundTrip(req *http.Request) (*http.Response, error) {
	parsed, err := url.Parse(r.target)
	if err != nil {
		return nil, err
	}
	req.URL.Scheme = parsed.Scheme
	req.URL.Host = parsed.Host
	return http.DefaultTransport.RoundTrip(req)
}

// startSignIn calls the start endpoint and returns the state it minted.
func startSignIn(t *testing.T, handler http.Handler, idp *fakeIdP, returnTo string) string {
	t.Helper()
	target := "/api/v1/auth/sso/start"
	if returnTo != "" {
		target += "?returnTo=" + url.QueryEscape(returnTo)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))

	if rec.Code != http.StatusFound {
		t.Fatalf("start returned %d, want a redirect", rec.Code)
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parsing the redirect: %v", err)
	}
	query := location.Query()
	idp.nonce = query.Get("nonce")
	return query.Get("state")
}

func callback(handler http.Handler, state, code string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	target := "/api/v1/auth/sso/callback?state=" + url.QueryEscape(state) + "&code=" + url.QueryEscape(code)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.AddCookie(&http.Cookie{Name: ssoStateCookie, Value: stateDigest(state)})
	handler.ServeHTTP(rec, req)
	return rec
}

// tokenFrom pulls the bearer token out of the success redirect's fragment.
func tokenFrom(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	location := rec.Header().Get("Location")
	_, fragment, found := strings.Cut(location, "#sso_token=")
	if !found {
		t.Fatalf("no token in the redirect: %q", location)
	}
	token, err := url.QueryUnescape(fragment)
	if err != nil {
		t.Fatalf("unescaping the token: %v", err)
	}
	return token
}

func TestSSOStartRedirectsToTheProvider(t *testing.T) {
	idp := newFakeIdP(t)
	_, handler := ssoServer(t, idp)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", nil))

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	query := location.Query()

	for _, required := range []string{"state", "nonce", "code_challenge"} {
		if query.Get(required) == "" {
			t.Errorf("the authorize URL is missing %s", required)
		}
	}
	// PKCE, and specifically the hashed form. "plain" would put the verifier
	// itself in the URL, which is the thing it exists to keep out of one.
	if query.Get("code_challenge_method") != "S256" {
		t.Errorf("code_challenge_method = %q, want S256", query.Get("code_challenge_method"))
	}
	if query.Get("response_type") != "code" {
		t.Errorf("response_type = %q, want code", query.Get("response_type"))
	}
	// One provider is federated, so the hosted UI should not ask which.
	if query.Get("identity_provider") != "" && query.Get("identity_provider") != "Google" {
		t.Errorf("identity_provider = %q", query.Get("identity_provider"))
	}
	// The registered callback, not something assembled from request headers,
	// which the caller controls.
	if query.Get("redirect_uri") != "https://manager.example.com/api/v1/auth/sso/callback" {
		t.Errorf("redirect_uri = %q", query.Get("redirect_uri"))
	}
}

/**
 * Two sign-ins must not share a state or a nonce.
 *
 * Shared values would make one browser's callback redeemable by another's,
 * which is the whole point of both parameters.
 */
func TestSSOStartIsUniquePerSignIn(t *testing.T) {
	idp := newFakeIdP(t)
	_, handler := ssoServer(t, idp)

	first := startSignIn(t, handler, idp, "")
	firstNonce := idp.nonce
	second := startSignIn(t, handler, idp, "")

	if first == second {
		t.Error("two sign-ins were given the same state")
	}
	if firstNonce == idp.nonce {
		t.Error("two sign-ins were given the same nonce")
	}
}

func TestSSOCallbackSignsSomeoneIn(t *testing.T) {
	idp := newFakeIdP(t)
	srv, handler := ssoServer(t, idp)

	state := startSignIn(t, handler, idp, "")
	rec := callback(handler, state, "the-code")

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want a redirect", rec.Code)
	}
	token := tokenFrom(t, rec)

	// The token must actually authenticate: this is the whole product of the
	// flow, and a token that looks right but does not work would pass a
	// weaker assertion.
	user, err := srv.Store.UserByToken(context.Background(), token)
	if err != nil {
		t.Fatalf("the issued token does not authenticate: %v", err)
	}
	if user.Email != "person@equal.in" {
		t.Errorf("email = %q", user.Email)
	}
	// First account into an empty Manager owns it.
	if user.Role != "admin" {
		t.Errorf("role = %q, want the first user to be an administrator", user.Role)
	}
}

/**
 * The token goes back in a fragment, never a query parameter.
 *
 * A fragment is not sent to the server, does not appear in access logs, and is
 * not carried in a Referer header. A query parameter is all three.
 */
func TestSSOCallbackReturnsTheTokenInAFragment(t *testing.T) {
	idp := newFakeIdP(t)
	_, handler := ssoServer(t, idp)

	state := startSignIn(t, handler, idp, "")
	location := callback(handler, state, "the-code").Header().Get("Location")

	before, _, _ := strings.Cut(location, "#")
	if strings.Contains(before, "token") {
		t.Errorf("the token appears before the fragment, where it would be logged: %q", location)
	}
	if !strings.Contains(location, "#sso_token=") {
		t.Errorf("no token fragment in %q", location)
	}
}

func TestSSOCallbackRefusals(t *testing.T) {
	cases := []struct {
		name string
		// prepare spoils the flow. Returns the state to send.
		prepare func(t *testing.T, idp *fakeIdP, handler http.Handler) string
		domains []string
	}{
		{
			// A callback with no matching start. This is what a cross-site
			// request forgery against this endpoint looks like, and the reason
			// state exists at all.
			name: "a state nobody issued",
			prepare: func(_ *testing.T, _ *fakeIdP, _ http.Handler) string {
				return "a-state-we-never-minted"
			},
		},
		{
			// Replay: the same callback URL used twice. The second must fail,
			// or a captured link is a second session.
			name: "a state already redeemed",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				state := startSignIn(t, handler, idp, "")
				if rec := callback(handler, state, "the-code"); rec.Code != http.StatusFound {
					t.Fatalf("the first callback should have succeeded, got %d", rec.Code)
				}
				return state
			},
		},
		{
			// The address is real and verified, and belongs to someone else's
			// company. This is the check that makes the Manager internal.
			name: "an outsider's Google account",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				idp.overrideClaims = func(c map[string]any) { c["email"] = "someone@gmail.com" }
				return startSignIn(t, handler, idp, "")
			},
		},
		{
			// An unverified claim is a string the account holder chose. Without
			// this check, anyone could type an equal.in address into their
			// Google profile.
			name: "an unverified address in our domain",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				idp.overrideClaims = func(c map[string]any) { c["email_verified"] = false }
				return startSignIn(t, handler, idp, "")
			},
		},
		{
			// A token minted for a different app in the same pool.
			name: "a token for another client",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				idp.overrideClaims = func(c map[string]any) { c["aud"] = "some-other-app" }
				return startSignIn(t, handler, idp, "")
			},
		},
		{
			// Replayed from an earlier sign-in: correctly signed, wrong nonce.
			name: "a token from a different sign-in",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				idp.overrideClaims = func(c map[string]any) { c["nonce"] = "some-other-nonce" }
				return startSignIn(t, handler, idp, "")
			},
		},
		{
			name: "an expired token",
			prepare: func(t *testing.T, idp *fakeIdP, handler http.Handler) string {
				idp.overrideClaims = func(c map[string]any) {
					c["exp"] = time.Now().Add(-time.Hour).Unix()
				}
				return startSignIn(t, handler, idp, "")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idp := newFakeIdP(t)
			srv, handler := ssoServer(t, idp, tc.domains...)

			state := tc.prepare(t, idp, handler)
			rec := callback(handler, state, "the-code")

			location := rec.Header().Get("Location")
			if strings.Contains(location, "sso_token=") {
				t.Fatalf("a token was issued for a refused sign-in: %q", location)
			}
			// And it goes back to the sign-in screen with something to show,
			// rather than a blank page.
			if !strings.Contains(location, "sso_error=") {
				t.Errorf("expected a reason on the redirect, got %q", location)
			}

			// No account may be created by a refused sign-in.
			count, err := srv.Store.UserCount(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "a state already redeemed" {
				// The first, successful sign-in in that case made one.
				if count != 1 {
					t.Errorf("user count = %d, want the one account from the first sign-in", count)
				}
				return
			}
			if count != 0 {
				t.Errorf("a refused sign-in created %d account(s)", count)
			}
		})
	}
}

/**
 * The post-login redirect must stay on this site.
 *
 * An open redirect here is a phishing primitive: the link is ours, the sign-in
 * is ours, and the landing page is the attacker's. The last two cases are the
 * ones a naive `strings.HasPrefix(candidate, "/")` lets through.
 */
func TestSafeReturnTo(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "/"},
		{"/", "/"},
		{"/sessions/abc", "/sessions/abc"},
		{"https://evil.example.com", "/"},
		{"http://evil.example.com", "/"},
		// A browser reads this as protocol-relative and leaves the site.
		{"//evil.example.com", "/"},
		// Some parsers normalise the backslash to a slash, giving the same
		// escape by another spelling.
		{"/\\evil.example.com", "/"},
		{"javascript:alert(1)", "/"},
	}
	for _, tc := range cases {
		if got := safeReturnTo(tc.in); got != tc.want {
			t.Errorf("safeReturnTo(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

/**
 * A returnTo that is safe is honoured, so a deep link survives sign-in.
 */
func TestSSOCallbackHonoursASafeReturnTo(t *testing.T) {
	idp := newFakeIdP(t)
	_, handler := ssoServer(t, idp)

	state := startSignIn(t, handler, idp, "/sessions/abc")
	location := callback(handler, state, "the-code").Header().Get("Location")

	if !strings.HasPrefix(location, "/sessions/abc#sso_token=") {
		t.Errorf("location = %q, want a return to the requested page", location)
	}
}

/**
 * With no provider configured, these endpoints do not exist.
 *
 * This is the desktop app's state. A start endpoint that redirected to an
 * empty domain would be a confusing failure in place of a clear one.
 */
func TestSSOEndpointsAreAbsentWithoutAProvider(t *testing.T) {
	srv, _ := newTestServer(t)
	handler := srv.Routes(nil)

	for _, path := range []string{"/api/v1/auth/sso/start", "/api/v1/auth/sso/callback"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s returned %d, want 404 when no provider is configured", path, rec.Code)
		}
	}
}

/**
 * Password sign-in is gone, not merely hidden.
 *
 * A route left mounted is a route that can be called. These endpoints let
 * anyone enrol themselves, which is exactly what this change removes.
 */
func TestPasswordEndpointsAreGone(t *testing.T) {
	srv, _ := newTestServer(t)
	handler := srv.Routes(nil)

	for _, path := range []string{
		"/api/v1/auth/register",
		"/api/v1/auth/login",
		"/api/v1/auth/password",
		"/api/v1/auth/signup-open",
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path,
			strings.NewReader(`{"email":"x@equal.in","password":"correct-horse-battery"}`)))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s answered with %d; it should no longer exist", path, rec.Code)
		}
	}
}

/**
 * Signing in twice is one account, and the second token replaces the first.
 */
func TestSSOCallbackIsIdempotent(t *testing.T) {
	idp := newFakeIdP(t)
	srv, handler := ssoServer(t, idp)

	first := tokenFrom(t, callback(handler, startSignIn(t, handler, idp, ""), "code-1"))
	second := tokenFrom(t, callback(handler, startSignIn(t, handler, idp, ""), "code-2"))

	if first == second {
		t.Error("each sign-in should issue a fresh token")
	}
	count, err := srv.Store.UserCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("user count = %d, want one account for one person", count)
	}
}
