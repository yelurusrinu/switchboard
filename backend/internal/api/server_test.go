package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// newTestServer builds an API server with a real database but no jcode. The
// session service is nil, so these tests cover exactly the layer that must work
// before jcode is reachable: auth, validation, CORS, and bootstrap.
func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()

	// The directory is created before the database, so its cleanup is registered
	// first and therefore runs last: t.Cleanup is LIFO. Using t.TempDir() here
	// instead reverses that, and RemoveAll then races SQLite's -wal and -shm
	// files, failing intermittently with "directory not empty". That surfaced
	// only under load, and only because TMPDIR points at a real jcode directory
	// on this machine, which also meant the leftovers landed there.
	dir, err := os.MkdirTemp("", "jcode-manager-api-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	db, err := store.Open(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	server := &Server{
		Store:          db,
		Bus:            events.NewBus(),
		Log:            slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})),
		Version:        "test",
		AllowedOrigins: []string{"http://127.0.0.1:7777"},
	}
	return server, server.Routes(nil)
}

func do(handler http.Handler, method, path, token string, body string) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestHealthNeedsNoToken(t *testing.T) {
	_, handler := newTestServer(t)
	res := do(handler, "GET", "/api/v1/health", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	// Health must work unauthenticated so a supervisor can probe the process.
	if !strings.Contains(res.Body.String(), `"status":"ok"`) {
		t.Errorf("body = %s", res.Body.String())
	}
}

func TestPrivilegedEndpointsRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	// Every endpoint that reads or drives agents must be authenticated. Designing
	// them as permanently open is what would make remote use unsafe later.
	for _, path := range []string{
		"/api/v1/sessions",
		"/api/v1/servers",
		"/api/v1/diagnostics",
		"/api/v1/projects",
		"/api/v1/users",
		"/api/v1/me",
	} {
		res := do(handler, "GET", path, "", "")
		if res.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", path, res.Code)
		}
		var body errorResponse
		_ = json.Unmarshal(res.Body.Bytes(), &body)
		if body.Error.Code != string("PERMISSION_DENIED") {
			t.Errorf("GET %s code = %q", path, body.Error.Code)
		}
		if body.Error.RequestID == "" {
			t.Errorf("GET %s has no request id", path)
		}
	}
}

func TestBootstrapClaimsOnceThenRefuses(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "GET", "/api/v1/bootstrap", "", "")
	if !strings.Contains(res.Body.String(), `"initialized":false`) {
		t.Fatalf("body = %s", res.Body.String())
	}

	res = do(handler, "POST", "/api/v1/bootstrap", "", `{"name":"admin"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("claim = %d body %s", res.Code, res.Body.String())
	}
	var claim struct {
		Token string     `json:"token"`
		User  store.User `json:"user"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if claim.Token == "" || claim.User.Role != store.RoleAdmin {
		t.Fatalf("claim = %+v", claim)
	}

	// A second claim must be refused, or anyone reaching the port could mint an
	// administrator after setup.
	res = do(handler, "POST", "/api/v1/bootstrap", "", `{"name":"intruder"}`)
	if res.Code != http.StatusConflict {
		t.Errorf("second claim = %d, want 409", res.Code)
	}

	// The minted token must actually work.
	res = do(handler, "GET", "/api/v1/me", claim.Token, "")
	if res.Code != http.StatusOK {
		t.Errorf("me with fresh token = %d", res.Code)
	}
}

func TestRolePermissionsAreEnforcedAtTheBoundary(t *testing.T) {
	server, handler := newTestServer(t)

	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}

	// A viewer may read but must not manage users.
	res := do(handler, "GET", "/api/v1/users", viewerToken, "")
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer listing users = %d, want 403", res.Code)
	}

	res = do(handler, "POST", "/api/v1/sessions", viewerToken, `{"workingDir":"/tmp"}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer creating a session = %d, want 403", res.Code)
	}
}

// The queue-management routes exist and are wired to the same session, not
// two disconnected pieces of the same feature: force-push needs the
// interrupt permission (it stops the running turn), delete needs only send.
func TestQueueRoutesAreWiredAndPermissioned(t *testing.T) {
	server, handler := newTestServer(t)

	_, adminToken, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}

	/**
	 * A read-only account may not touch the queue either way.
	 *
	 * Force-push especially. It delivers a queued message to the agent, which
	 * is how files get written, and it was gated on INTERRUPT rather than
	 * SEND_MESSAGE. That was harmless while every account holding INTERRUPT
	 * could already send; it stopped being harmless when Operator became
	 * read-only and kept INTERRUPT so it could still stop a runaway agent.
	 * This assertion is what caught it.
	 */
	res := do(handler, "DELETE", "/api/v1/sessions/s1/queue/m1", viewerToken, "")
	if res.Code != http.StatusForbidden {
		t.Errorf("read-only delete = %d, want 403", res.Code)
	}
	res = do(handler, "POST", "/api/v1/sessions/s1/queue/m1/force", viewerToken, "")
	if res.Code != http.StatusForbidden {
		t.Errorf("read-only force-push = %d, want 403", res.Code)
	}

	// An admin reaches the handler (no jcode wired here, so the session is
	// not open and the answer is the same 409 every other session action
	// gives without one, not a 404 route-not-found or a 500).
	res = do(handler, "DELETE", "/api/v1/sessions/s1/queue/m1", adminToken, "")
	if res.Code != http.StatusConflict {
		t.Errorf("delete with no open session = %d, want 409, body %s", res.Code, res.Body.String())
	}
	res = do(handler, "POST", "/api/v1/sessions/s1/queue/m1/force", adminToken, "")
	if res.Code != http.StatusConflict {
		t.Errorf("force-push with no open session = %d, want 409, body %s", res.Code, res.Body.String())
	}
}

func TestCreateSessionValidatesTheDirectory(t *testing.T) {
	server, handler := newTestServer(t)

	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		body string
		want int
	}{
		{"empty", `{"workingDir":""}`, http.StatusBadRequest},
		{"missing directory", `{"workingDir":"/definitely/not/here/at/all"}`, http.StatusBadRequest},
		{"malformed json", `{"workingDir":`, http.StatusBadRequest},
		{"unknown field", `{"workingDir":"/tmp","surprise":1}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		res := do(handler, "POST", "/api/v1/sessions", token, tc.body)
		if res.Code != tc.want {
			t.Errorf("%s = %d, want %d (body %s)", tc.name, res.Code, tc.want, res.Body.String())
		}
	}

	// A file is not a directory, and the message should say so rather than
	// failing deep inside the agent later.
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := do(handler, "POST", "/api/v1/sessions", token, `{"workingDir":"`+file+`"}`)
	if res.Code != http.StatusBadRequest {
		t.Errorf("file as working dir = %d, want 400", res.Code)
	}
}

func TestMetadataRoundTripThroughTheAPI(t *testing.T) {
	server, handler := newTestServer(t)

	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "PATCH", "/api/v1/sessions/s1/metadata", token,
		`{"displayName":"Renamed","favorite":true,"tags":["one","two"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("patch = %d body %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", "/api/v1/sessions/s1/metadata", token, "")
	var md store.SessionMetadata
	if err := json.Unmarshal(res.Body.Bytes(), &md); err != nil {
		t.Fatal(err)
	}
	if md.DisplayName != "Renamed" || !md.Favorite || len(md.Tags) != 2 {
		t.Errorf("metadata = %+v", md)
	}
}

func TestUnknownOriginIsRefused(t *testing.T) {
	_, handler := newTestServer(t)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	req.Header.Set("Origin", "http://evil.example.com")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	// A hostile page must not be able to drive the local API, and its origin must
	// not be echoed back as allowed.
	if res.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", res.Code)
	}
	if res.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("an unknown origin must not be echoed in the CORS header")
	}
}

func TestAllowedOriginGetsCorsHeaders(t *testing.T) {
	_, handler := newTestServer(t)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	req.Header.Set("Origin", "http://127.0.0.1:7777")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:7777" {
		t.Errorf("allow-origin = %q", got)
	}
	if res.Header().Get("Vary") != "Origin" {
		t.Error("Vary: Origin is required when the header depends on the request")
	}
}

func TestEveryResponseCarriesARequestID(t *testing.T) {
	_, handler := newTestServer(t)
	res := do(handler, "GET", "/api/v1/health", "", "")
	if res.Header().Get("X-Request-Id") == "" {
		t.Error("no request id header")
	}
}

func TestErrorDetailsAreHiddenOutsideDevMode(t *testing.T) {
	server, handler := newTestServer(t)

	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/sessions", token, `{"workingDir":"/no/such/dir"}`)
	var body errorResponse
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// Production responses must not leak internals; dev mode may.
	if body.Error.Details != "" {
		t.Errorf("details leaked outside dev mode: %q", body.Error.Details)
	}

	server.DevMode = true
	res = do(handler, "POST", "/api/v1/sessions", token, `{"workingDir":"/no/such/dir"}`)
	_ = json.Unmarshal(res.Body.Bytes(), &body)
	if body.Error.Details == "" {
		t.Error("dev mode should include details")
	}
}

func TestWebSocketRejectsMissingAndInvalidTokens(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "GET", "/ws", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", res.Code)
	}

	req := httptest.NewRequest("GET", "/ws?token=bogus", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("bad token = %d, want 401", recorder.Code)
	}
}

func TestOriginPatternsStripScheme(t *testing.T) {
	got := originPatterns([]string{"http://127.0.0.1:7777", "https://example.com", ""})

	// The configured origins come first and keep their order, with the scheme
	// removed and the empty entry dropped. The app origins are appended after
	// them and are covered by TestOriginPatternsIncludeAppOrigins, so this
	// checks the prefix rather than the whole slice: asserting an exact list
	// here would make every future platform origin look like a regression.
	want := []string{"127.0.0.1:7777", "example.com"}
	if len(got) < len(want) {
		t.Fatalf("got %v, want it to start with %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want it to start with %v", got, want)
		}
	}
}

func TestAppOriginsAreAllowed(t *testing.T) {
	// The packaged desktop and Android apps load from their own bundle, so every
	// request they make is cross-origin and carries one of these. Without them
	// the apps sign in and then get a 403 on everything.
	for _, origin := range AppOrigins {
		t.Run(origin, func(t *testing.T) {
			_, handler := newTestServer(t)

			req := httptest.NewRequest("GET", "/api/v1/health", nil)
			req.Header.Set("Origin", origin)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)

			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.Code)
			}
			if got := res.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("allow-origin = %q, want %q", got, origin)
			}
		})
	}
}

func TestAppOriginsDoNotAdmitLookalikes(t *testing.T) {
	// Allowing the app origins must not become a hole a hostile page can walk
	// through: a domain someone can actually register that merely ends in the
	// allowed name is the obvious attempt.
	for _, origin := range []string{
		"http://tauri.localhost.evil.com",
		"http://eviltauri.localhost",
		"https://tauri.localhost:8080",
		"tauri://evil",
	} {
		t.Run(origin, func(t *testing.T) {
			_, handler := newTestServer(t)

			req := httptest.NewRequest("GET", "/api/v1/health", nil)
			req.Header.Set("Origin", origin)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)

			if res.Code != http.StatusForbidden {
				t.Errorf("status = %d, want 403", res.Code)
			}
			if res.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Error("a lookalike origin must not be echoed as allowed")
			}
		})
	}
}

func TestOriginPatternsIncludeAppOrigins(t *testing.T) {
	// The event stream is the product. An app that could sign in but never
	// receive an event would look like a hung agent rather than a rejected
	// upgrade, so the socket allowlist must match the CORS one.
	got := originPatterns([]string{"http://127.0.0.1:7777"})
	for _, want := range AppOrigins {
		found := false
		for _, pattern := range got {
			if pattern == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("socket patterns %v are missing the app origin %q", got, want)
		}
	}
}

/*
The reported total counts what the list actually contains.

`Total` is set by the session service before the Manager's own filtering pass
runs, and that pass drops hidden, unfavourited and out-of-group rows without
telling it. The sidebar read "46 / 65" on a real machine with no way to reach
the other nineteen: they were not on a later page, they had been filtered out.

A count that disagrees with the list is worse than no count, because it invites
hunting for rows that were never coming.
*/
func TestListedTotalMatchesWhatIsListed(t *testing.T) {
	server, handler := newTestServer(t)
	server.LocalTrust = true

	// Two Codex sessions, so there is something to filter. They need no CLI:
	// the manager records them and listing reads its own map.
	first := server.codex().Create(t.TempDir())
	server.codex().Create(t.TempDir())

	count := func(query string) (items, total int) {
		res := do(handler, "GET", "/api/v1/sessions"+query, "", "")
		if res.Code != http.StatusOK {
			t.Fatalf("list %q = %d, body %s", query, res.Code, res.Body.String())
		}
		var body struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return len(body.Items), body.Total
	}

	if items, total := count("?limit=200"); items != total {
		t.Fatalf("before hiding: %d items but total says %d", items, total)
	}

	// Hide one. It must leave both the list and the count.
	hidden := true
	if _, err := server.Store.UpdateSessionMetadata(context.Background(), "local", first.SessionID,
		store.MetadataPatch{Hidden: &hidden}); err != nil {
		t.Fatal(err)
	}

	items, total := count("?limit=200")
	if items != total {
		t.Fatalf("a hidden session left the list but not the count: %d items, total %d", items, total)
	}
	if items != 1 {
		t.Fatalf("want one visible session, got %d", items)
	}

	// And asking for hidden ones brings both back up together.
	if items, total := count("?limit=200&includeHidden=true"); items != total || items != 2 {
		t.Fatalf("includeHidden: %d items, total %d, want 2 and 2", items, total)
	}
}

/**
 * ownSession records a session as belonging to the account behind a token.
 *
 * Sessions are private now, so a test that adopts one into a runtime and then
 * calls a route gets a 404 — correctly, because nothing said whose it is. In
 * production `handleCreateSession` records the owner at creation; these tests
 * construct sessions directly, so they have to say so too.
 *
 * Takes the token rather than a user so a test that only kept the token does
 * not have to thread a second value through.
 */
func ownSession(t *testing.T, srv *Server, token, sessionID string) {
	t.Helper()
	user, err := srv.Store.UserByToken(t.Context(), token)
	if err != nil {
		t.Fatalf("resolving the token: %v", err)
	}
	if err := srv.Store.SetSessionOwner(t.Context(), "local", sessionID, user.ID, ""); err != nil {
		t.Fatalf("recording session ownership: %v", err)
	}
}
