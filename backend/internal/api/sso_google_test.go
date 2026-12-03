package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/authdb"
	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/codex"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type fakeSignIns struct {
	mu        sync.Mutex
	allowed   map[string]bool
	checkErr  error
	recordErr error
	events    []authdb.SignInEvent
}

func (f *fakeSignIns) IsAllowed(_ context.Context, email string) (bool, error) {
	if f.checkErr != nil {
		return false, f.checkErr
	}
	return f.allowed[email], nil
}

func (f *fakeSignIns) RecordSignIn(_ context.Context, event authdb.SignInEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
	return f.recordErr
}

func googleServer(t *testing.T, idp *fakeIdP, signIns SignInStore, emails ...string) http.Handler {
	t.Helper()
	idp.issuer = oidc.GoogleIssuer
	srv, _ := newTestServer(t)
	srv.SSO = SSOConfig{
		Provider:      ProviderGoogle,
		Issuer:        oidc.GoogleIssuer,
		AuthorizeURL:  "https://accounts.example.test/o/oauth2/v2/auth",
		TokenURL:      idp.server.URL + "/oauth2/token",
		JWKSURL:       idp.server.URL + "/.well-known/jwks.json",
		ClientID:      idp.clientID,
		ClientSecret:  "test-secret",
		RedirectURL:   "https://manager.example.com/api/v1/auth/sso/callback",
		AllowedEmails: emails,
	}
	if signIns != nil {
		srv.SignIns = signIns
	}
	return srv.Routes(nil)
}

func signedIn(rec *httptest.ResponseRecorder) bool {
	return strings.Contains(rec.Header().Get("Location"), "#sso_token=")
}

func TestSSOGoogleStartUsesConfiguredEndpoint(t *testing.T) {
	idp := newFakeIdP(t)
	handler := googleServer(t, idp, nil, "person@equal.in")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", nil))
	location, _ := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || location.Host != "accounts.example.test" || location.Path != "/o/oauth2/v2/auth" {
		t.Fatalf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	q := location.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("nonce") == "" ||
		q.Get("scope") != "openid email profile" || q.Has("identity_provider") {
		t.Fatalf("authorize query = %v", q)
	}
}

func TestSSOGoogleEnvAllowlist(t *testing.T) {
	for _, iss := range []string{"https://accounts.google.com", "accounts.google.com"} {
		idp := newFakeIdP(t)
		handler := googleServer(t, idp, nil, "person@equal.in")
		idp.overrideClaims = func(c map[string]any) { c["iss"] = iss; delete(c, "token_use") }
		state := startSignIn(t, handler, idp, "")
		if rec := callback(handler, state, "code"); !signedIn(rec) {
			t.Fatalf("iss %q: not signed in: %q", iss, rec.Header().Get("Location"))
		}
	}

	idp := newFakeIdP(t)
	handler := googleServer(t, idp, nil, "someone-else@equal.in")
	state := startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) {
		t.Fatal("an address missing from the env allowlist was signed in")
	}
}

func TestSSOGoogleDatabaseAllowlistRecordsEveryAttempt(t *testing.T) {
	idp := newFakeIdP(t)
	store := &fakeSignIns{allowed: map[string]bool{"person@equal.in": true}}
	handler := googleServer(t, idp, store)

	state := startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); !signedIn(rec) {
		t.Fatalf("allowlisted address refused: %q", rec.Header().Get("Location"))
	}
	if len(store.events) != 1 || !store.events[0].OK || store.events[0].GoogleSub != "google_person" {
		t.Fatalf("events = %+v", store.events)
	}

	idp.overrideClaims = func(c map[string]any) { c["email"] = "stranger@gmail.com" }
	state = startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) {
		t.Fatal("an address missing from the database allowlist was signed in")
	}
	if last := store.events[len(store.events)-1]; last.OK || last.Reason == "" || last.Email != "stranger@gmail.com" {
		t.Fatalf("refusal recorded as %+v", last)
	}

	idp.overrideClaims = func(c map[string]any) { c["email_verified"] = false }
	state = startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) {
		t.Fatal("an unverified address was signed in")
	}

	idp.overrideClaims = func(c map[string]any) { c["aud"] = "another-client" }
	state = startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) {
		t.Fatal("a token for another client was accepted")
	}
	if last := store.events[len(store.events)-1]; last.OK || last.Reason != "ID token rejected" {
		t.Fatalf("rejected token recorded as %+v", last)
	}
}

func TestSSOGoogleFailsClosedWhenDatabaseIsDown(t *testing.T) {
	idp := newFakeIdP(t)
	handler := googleServer(t, idp, &fakeSignIns{checkErr: errors.New("down")})
	state := startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) || !strings.Contains(rec.Header().Get("Location"), "sso_error=") {
		t.Fatalf("allowlist error did not fail closed: %q", rec.Header().Get("Location"))
	}

	idp = newFakeIdP(t)
	handler = googleServer(t, idp, &fakeSignIns{allowed: map[string]bool{"person@equal.in": true}, recordErr: errors.New("down")})
	state = startSignIn(t, handler, idp, "")
	if rec := callback(handler, state, "code"); signedIn(rec) {
		t.Fatal("a sign-in that could not be recorded was let through")
	}
}

func TestHealthzIsPublic(t *testing.T) {
	_, handler := newTestServer(t)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
}

func TestBootstrapReportsSSOProvider(t *testing.T) {
	read := func(handler http.Handler) map[string]any {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bootstrap", nil))
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body
	}
	if body := read(googleServer(t, newFakeIdP(t), nil, "a@b.c")); body["ssoProvider"] != "google" || body["sso"] != true {
		t.Fatalf("google bootstrap = %v", body)
	}
	srv, _ := ssoServer(t, newFakeIdP(t))
	if body := read(srv.Routes(nil)); body["ssoProvider"] != "cognito" {
		t.Fatalf("cognito bootstrap = %v", body)
	}
	_, plain := newTestServer(t)
	if body := read(plain); body["ssoProvider"] != "" || body["sso"] != false {
		t.Fatalf("no-sso bootstrap = %v", body)
	}
}

func TestSSOStateCookieBindsTheBrowser(t *testing.T) {
	idp := newFakeIdP(t)
	handler := googleServer(t, idp, nil, "person@equal.in")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/sso/start", nil))
	location, _ := url.Parse(rec.Header().Get("Location"))
	state := location.Query().Get("state")
	idp.nonce = location.Query().Get("nonce")
	var set *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookie {
			set = c
		}
	}
	if set == nil || set.Value != stateDigest(state) || !set.HttpOnly || !set.Secure ||
		set.SameSite != http.SameSiteLaxMode || set.Path != "/api/v1/auth/sso" || set.MaxAge != int(ssoFlowTTL/time.Second) {
		t.Fatalf("state cookie = %+v", set)
	}

	target := "/api/v1/auth/sso/callback?state=" + url.QueryEscape(state) + "&code=code"
	for _, cookie := range []*http.Cookie{nil, {Name: ssoStateCookie, Value: stateDigest("another-state")}} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		handler.ServeHTTP(rec, req)
		if signedIn(rec) {
			t.Fatalf("callback with cookie %v signed in", cookie)
		}
	}
	if idp.tokenRequests != 0 {
		t.Fatal("a callback without the browser's cookie reached the token endpoint")
	}

	rec = callback(handler, state, "code")
	if !signedIn(rec) {
		t.Fatalf("the flow was consumed by a cookieless callback: %q", rec.Header().Get("Location"))
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		cleared = cleared || (c.Name == ssoStateCookie && c.MaxAge < 0)
	}
	if !cleared {
		t.Fatal("the state cookie was not cleared")
	}
}

func TestSSOSafeReturnToRejectsControlCharsAndAbsoluteURLs(t *testing.T) {
	for _, bad := range []string{"/a\x00b", "/a\tb", "/a\r\nLocation: x", "/a\x7f", "/\x09/evil.com"} {
		if got := safeReturnTo(bad); got != "/" {
			t.Fatalf("safeReturnTo(%q) = %q", bad, got)
		}
	}
	if got := safeReturnTo("/inbox?tab=1#top"); got != "/inbox?tab=1#top" {
		t.Fatalf("a plain path was rewritten to %q", got)
	}
}

func TestInboxAdminOnlyRequiresManageServer(t *testing.T) {
	srv, handler := newTestServer(t)
	srv.Inbox = inbox.NewServerService(srv.Store, srv.Log)
	if !srv.Inbox.Offers("gmail") || !srv.Inbox.Offers("outlook") {
		t.Fatalf("server inbox kinds = %v", srv.Inbox.Kinds())
	}
	ctx := context.Background()
	_, superToken, err := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, opToken, err := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	get := func(token string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox/state", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := get(opToken); code != http.StatusForbidden {
		t.Fatalf("operator got %d, want 403", code)
	}
	if code := get(superToken); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Fatalf("super_admin got %d", code)
	}
}

func TestAdminOnlyInboxHidesInboxDataFromOperators(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := context.Background()
	super, superToken, _ := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	op, opToken, _ := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	opCtx := context.WithValue(ctx, ctxUser, op)
	superCtx := context.WithValue(ctx, ctxUser, super)
	if srv.inboxHiddenFor(opCtx) {
		t.Fatal("desktop/no-inbox mode must not hide anything")
	}
	srv.Inbox = inbox.NewServerService(srv.Store, srv.Log)

	get := func(path, token string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, path := range []string{"/api/v1/contacts", "/api/v1/routines", "/api/v1/pet/drafts", "/api/v1/pet/briefing"} {
		if code := get(path, opToken); code != http.StatusForbidden {
			t.Fatalf("operator %s = %d, want 403", path, code)
		}
		if code := get(path, superToken); code == http.StatusForbidden {
			t.Fatalf("super_admin %s = 403", path)
		}
	}
	if !srv.inboxHiddenFor(opCtx) || srv.inboxHiddenFor(superCtx) {
		t.Fatal("inboxHiddenFor is wrong")
	}
	if got := srv.allowedViewSources(opCtx, []string{"mail", "sessions", "tickets"}); len(got) != 1 || got[0] != "sessions" {
		t.Fatalf("operator view sources = %v", got)
	}
	if got := srv.allowedViewSources(superCtx, []string{"mail", "sessions"}); len(got) != 2 {
		t.Fatalf("super_admin view sources = %v", got)
	}
}

func TestLoopbackOnlyRefusesProxiedRequests(t *testing.T) {
	h := loopbackOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	serve := func(header string) int {
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req.RemoteAddr = "127.0.0.1:5555"
		if header != "" {
			req.Header.Set(header, "203.0.113.9")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if serve("") != http.StatusNoContent {
		t.Fatal("a direct loopback request was refused")
	}
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded"} {
		if serve(header) != http.StatusForbidden {
			t.Fatalf("a request proxied with %s was let through", header)
		}
	}
}

func TestPersonalFeaturesFollowTheAdminOnlyInbox(t *testing.T) {
	srv, _ := newTestServer(t)
	if srv.personalFeatures() {
		t.Fatal("a plain server must not run the pet")
	}
	srv.Inbox = inbox.NewServerService(srv.Store, srv.Log)
	if !srv.personalFeatures() || !srv.Inbox.Offers("whatsapp") || !srv.Inbox.Offers("slack") {
		t.Fatalf("server inbox: personal=%v kinds=%v", srv.personalFeatures(), srv.Inbox.Kinds())
	}
}

func TestServerMCPOnlyForSuperAdminSessions(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = inbox.NewServerService(srv.Store, srv.Log)
	ctx := context.Background()
	super, _, _ := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	op, _, _ := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	if err := srv.Store.SetSessionOwner(ctx, "local", "sess-super", super.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.SetSessionOwner(ctx, "local", "sess-op", op.ID, ""); err != nil {
		t.Fatal(err)
	}
	srv.RestrictMCPToSuperAdmins()
	t.Cleanup(func() { claudecode.MCPAllowed, codex.MCPAllowed, assistantMCPAllowed = nil, nil, nil })

	if !claudecode.MCPAllowed("sess-super") || !codex.MCPAllowed("sess-super") {
		t.Fatal("a super_admin's session lost the MCP wiring")
	}
	for _, id := range []string{"sess-op", "sess-unknown"} {
		if claudecode.MCPAllowed(id) || codex.MCPAllowed(id) {
			t.Fatalf("session %s got the MCP wiring", id)
		}
	}
	if assistantMCPAllowed(context.WithValue(ctx, ctxUser, op)) || !assistantMCPAllowed(context.WithValue(ctx, ctxUser, super)) ||
		assistantMCPAllowed(ctx) {
		t.Fatal("assistant read tools gate is wrong")
	}
}
