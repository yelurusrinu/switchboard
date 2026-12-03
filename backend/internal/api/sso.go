package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Sign in with Google, and nothing else.
 *
 * The Manager used to hold its own passwords and let people enrol themselves.
 * On a laptop that was defensible; on a public address it is a second identity
 * system to run, with its own resets, its own lockouts and its own way of
 * being wrong. This replaces it with the company's existing one: the internal
 * Cognito pool the console app already signs into, which federates to Google
 * and is where joiners and leavers are already handled.
 *
 * The shape is the standard authorization-code flow with PKCE:
 *
 *   1. the browser asks this server to start
 *   2. this server mints state, nonce and a PKCE verifier, and redirects
 *   3. the person authenticates with Google, through Cognito
 *   4. Cognito redirects back here with a code
 *   5. this server exchanges the code, verifies the ID token, checks the
 *      domain, and issues its own bearer token
 *
 * The exchange happens here rather than in the browser because it needs the
 * client secret, and because the ID token should never be handled by page
 * scripts. What reaches the browser at the end is the same bearer token the
 * API always used, so nothing behind the sign-in screen changed.
 *
 * PKCE is included even though this is a confidential client with a secret.
 * It costs one hash and removes an entire class of failure: a code intercepted
 * in a redirect, from a log or a referrer header, is useless without the
 * verifier that never left this process.
 */

// SSOConfig is everything needed to talk to the identity provider.
//
// A zero value disables SSO, which is what the desktop app and a local
// development server run with. Nothing here is secret except ClientSecret,
// which is never sent to the browser and never logged.
type SSOConfig struct {
	// Issuer is the pool's OIDC issuer, e.g.
	// https://cognito-idp.ap-south-1.amazonaws.com/ap-south-1_eWIgQtxjb
	Issuer string
	// Domain is the Cognito hosted-UI domain, which is *not* the issuer: the
	// authorize and token endpoints live there rather than on the issuer host.
	Domain       string
	ClientID     string
	ClientSecret string
	// RedirectURL is this Manager's callback, registered with the app client.
	// Exact-matched by Cognito, so it must be the deployed URL and not a guess
	// assembled from request headers, which an attacker controls.
	RedirectURL string
	// AllowedDomains are the email domains permitted to sign in. Empty means
	// nobody: see oidc.EmailAllowed.
	AllowedDomains []string
	// IdentityProvider pre-selects the federated provider so the hosted UI does
	// not ask which one. "Google" skips a click that has only one answer.
	IdentityProvider string
}

// Enabled reports whether this Manager signs people in through a provider.
func (c SSOConfig) Enabled() bool {
	return c.Issuer != "" && c.ClientID != "" && c.Domain != ""
}

/**
 * A sign-in in progress.
 *
 * Held in memory rather than in the database. These live for minutes, are
 * worthless after one use, and a restart mid-sign-in should end in "try
 * again" rather than in a row that outlives the browser tab that made it.
 */
type ssoFlow struct {
	nonce    string
	verifier string
	returnTo string
	created  time.Time
	// hub is set when the sign-in is a Mac signing in to the hub (see hub.go): the key of that flow.
	hub string
}

// ssoFlowTTL bounds how long a started sign-in may take to come back.
//
// Long enough to type a password and pass a second factor, short enough that a
// state value captured from a browser's history is dead by the time anyone
// looks at it.
const ssoFlowTTL = 10 * time.Minute

// ssoFlows tracks sign-ins awaiting their callback.
type ssoFlows struct {
	mu    sync.Mutex
	flows map[string]ssoFlow
}

func newSSOFlows() *ssoFlows { return &ssoFlows{flows: map[string]ssoFlow{}} }

func (f *ssoFlows) put(state string, flow ssoFlow) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Opportunistic sweep. Without it an endpoint anyone can call grows a map
	// nobody empties, which is a slow memory leak with a public trigger.
	for key, value := range f.flows {
		if time.Since(value.created) > ssoFlowTTL {
			delete(f.flows, key)
		}
	}
	f.flows[state] = flow
}

/**
 * take returns a pending sign-in and removes it.
 *
 * Single use, deliberately. A state that could be redeemed twice would let a
 * captured callback URL be replayed into a second session.
 */
func (f *ssoFlows) take(state string) (ssoFlow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	flow, ok := f.flows[state]
	if !ok {
		return ssoFlow{}, false
	}
	delete(f.flows, state)
	if time.Since(flow.created) > ssoFlowTTL {
		return ssoFlow{}, false
	}
	return flow, true
}

// randomURLSafe returns n bytes of entropy as a URL-safe string.
func randomURLSafe(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

/**
 * handleSSOStart begins a sign-in and redirects to the identity provider.
 *
 * Unauthenticated, necessarily: this is what people call *before* they have an
 * account. It hands out nothing but a redirect.
 */
func (s *Server) handleSSOStart(w http.ResponseWriter, r *http.Request) {
	s.startSSO(w, r, safeReturnTo(r.URL.Query().Get("returnTo")), "")
}

// startSSO sends the browser to the identity provider. hub, when set, marks the sign-in as a Mac's (hub.go).
func (s *Server) startSSO(w http.ResponseWriter, r *http.Request, returnTo, hub string) {
	if !s.SSO.Enabled() {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected,
			"This Manager is not configured for single sign-on.", nil)
		return
	}

	state, err := randomURLSafe(32)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not start sign-in.", err)
		return
	}
	nonce, err := randomURLSafe(32)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not start sign-in.", err)
		return
	}
	verifier, err := randomURLSafe(48)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not start sign-in.", err)
		return
	}
	challenge := sha256.Sum256([]byte(verifier))

	s.ssoFlows.put(state, ssoFlow{
		nonce:    nonce,
		verifier: verifier,
		// Where to land afterwards. Same-site paths only: see safeReturnTo.
		returnTo: returnTo,
		created:  time.Now(),
		hub:      hub,
	})

	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.SSO.ClientID},
		"redirect_uri":          {s.SSO.RedirectURL},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	if s.SSO.IdentityProvider != "" {
		// One provider is configured, so asking which one would be a question
		// with a single answer.
		query.Set("identity_provider", s.SSO.IdentityProvider)
	}

	http.Redirect(w, r, fmt.Sprintf("https://%s/oauth2/authorize?%s",
		s.SSO.Domain, query.Encode()), http.StatusFound)
}

/**
 * safeReturnTo keeps a post-login redirect on this site.
 *
 * An open redirect on a login endpoint is a phishing primitive: the link is
 * genuinely ours, the sign-in is genuinely ours, and the landing page is the
 * attacker's. Only a path is accepted, and "//host" is refused because a
 * browser reads it as protocol-relative and leaves the site.
 */
func safeReturnTo(candidate string) string {
	if candidate == "" || !strings.HasPrefix(candidate, "/") || strings.HasPrefix(candidate, "//") {
		return "/"
	}
	if strings.Contains(candidate, "\\") {
		return "/"
	}
	return candidate
}

/**
 * handleSSOCallback completes a sign-in.
 *
 * The provider sends the browser here. On success this issues the Manager's
 * own bearer token and hands it to the app; on any failure it returns to the
 * sign-in screen with a reason the page can show.
 */
func (s *Server) handleSSOCallback(w http.ResponseWriter, r *http.Request) {
	if !s.SSO.Enabled() {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected,
			"This Manager is not configured for single sign-on.", nil)
		return
	}

	query := r.URL.Query()
	if providerError := query.Get("error"); providerError != "" {
		// The provider refused, or the person cancelled. Their description is
		// not shown: it is attacker-influenced text arriving in a URL.
		s.Log.Warn("sign-in refused by the identity provider",
			"error", providerError, "description", query.Get("error_description"))
		s.ssoFailure(w, r, "Sign-in was cancelled or refused.")
		return
	}

	state := query.Get("state")
	code := query.Get("code")
	if state == "" || code == "" {
		s.ssoFailure(w, r, "That sign-in link is incomplete. Please try again.")
		return
	}

	flow, ok := s.ssoFlows.take(state)
	if !ok {
		// Unknown or expired state. This is also what a cross-site request
		// forgery against the callback looks like, which is the reason state
		// exists at all.
		s.ssoFailure(w, r, "That sign-in has expired. Please try again.")
		return
	}

	idToken, err := s.exchangeCode(r.Context(), code, flow.verifier)
	if err != nil {
		s.Log.Warn("could not exchange the sign-in code", "error", err)
		s.ssoFailure(w, r, "Could not complete sign-in. Please try again.")
		return
	}

	claims, err := s.ssoVerifier().Verify(r.Context(), idToken, flow.nonce)
	if err != nil {
		// The detail goes to the log, never to the browser: which check failed
		// is useful only to someone shaping a token.
		s.Log.Warn("rejected an ID token", "error", err)
		s.ssoFailure(w, r, "Could not verify that sign-in. Please try again.")
		return
	}

	if flow.hub != "" {
		// A Mac signing in to the hub. Anyone with a verified address may ask; only an approval lets them in (hub.go).
		s.hubFinish(w, r, claims, flow.hub)
		return
	}

	allowed, reason := oidc.EmailAllowed(claims.Email, claims.EmailVerified, s.SSO.AllowedDomains)
	if !allowed {
		// Logged with the address, because "who tried to get in" is exactly
		// what an administrator needs. The person is told only that they are
		// not authorised.
		s.Log.Warn("refused a sign-in", "email", claims.Email, "reason", reason)
		s.ssoFailure(w, r, "That account is not authorized to use this Manager.")
		return
	}

	role, err := s.roleForNewUser(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read the Manager database.", err)
		return
	}

	user, token, err := s.Store.UpsertSSOUser(r.Context(), claims.Subject, claims.Email, claims.Name, role)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not complete sign-in.", err)
		return
	}
	s.Log.Info("signed in", "user", user.Name, "email", user.Email, "role", user.Role)

	/**
	 * Hand the token to the app.
	 *
	 * Through a one-time fragment rather than a query parameter, because a
	 * fragment is not sent to the server, does not appear in access logs and
	 * is not carried in a Referer header. The page reads it and clears it.
	 */
	target := flow.returnTo + "#sso_token=" + url.QueryEscape(token)
	http.Redirect(w, r, target, http.StatusFound)
}

/**
 * roleForNewUser decides what a colleague signing in for the first time gets.
 *
 * The first person into an empty Manager is its administrator, because there
 * is nobody to grant it and someone has to be able to. Everyone after that is
 * an operator: they can drive sessions, and cannot change who else gets in.
 */
func (s *Server) roleForNewUser(ctx context.Context) (string, error) {
	count, err := s.Store.UserCount(ctx)
	if err != nil {
		return "", err
	}
	if count == 0 {
		return store.RoleAdmin, nil
	}
	return store.RoleOperator, nil
}

// ssoFailure returns to the sign-in screen with a message it can display.
func (s *Server) ssoFailure(w http.ResponseWriter, r *http.Request, message string) {
	http.Redirect(w, r, "/?sso_error="+url.QueryEscape(message), http.StatusFound)
}

// ssoVerifier returns the ID token verifier, built once.
func (s *Server) ssoVerifier() *oidc.Verifier {
	s.ssoOnce.Do(func() {
		s.ssoVerify = oidc.NewVerifier(s.SSO.Issuer, s.SSO.ClientID)
	})
	return s.ssoVerify
}

/**
 * exchangeCode trades an authorization code for an ID token.
 *
 * Server to server, with the client secret and the PKCE verifier. The access
 * and refresh tokens Cognito also returns are deliberately dropped: this
 * Manager calls no API as the user, so keeping them would mean storing
 * credentials with no purpose.
 */
func (s *Server) exchangeCode(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {s.SSO.ClientID},
		"code":          {code},
		"redirect_uri":  {s.SSO.RedirectURL},
		"code_verifier": {verifier},
	}

	endpoint := fmt.Sprintf("https://%s/oauth2/token", s.SSO.Domain)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if s.SSO.ClientSecret != "" {
		// Basic auth rather than a form field: it is what the spec prefers and
		// what keeps the secret out of a body that might be logged.
		req.SetBasicAuth(url.QueryEscape(s.SSO.ClientID), url.QueryEscape(s.SSO.ClientSecret))
	}

	client := s.ssoHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	// Bounded read. The response is a small JSON object, and an unbounded read
	// from a remote host is a memory exhaustion primitive.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token endpoint returned %s", resp.Status)
	}

	var payload struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("token endpoint returned unreadable JSON: %w", err)
	}
	if payload.Error != "" {
		return "", errors.New(payload.Error)
	}
	if payload.IDToken == "" {
		return "", errors.New("token endpoint returned no ID token")
	}
	return payload.IDToken, nil
}

// ssoHTTPClient is the client used for the token exchange, overridable in tests.
func (s *Server) ssoHTTPClient() *http.Client {
	if s.SSOHTTPClient != nil {
		return s.SSOHTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// constantTimeEquals compares two secrets without leaking their contents
// through timing.
func constantTimeEquals(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
