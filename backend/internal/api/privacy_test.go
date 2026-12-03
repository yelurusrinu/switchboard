package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Sessions are private to whoever created them.
 *
 * The list being filtered is the product; these tests are about the part
 * underneath, which is what makes the filter true. A session id is
 * unguessable, but ids travel — they sit in the URL, get pasted into chat, and
 * appear in logs — so a list that hides a row while the routes still serve it
 * is a privacy feature that is not one.
 *
 * This is the same shape as the force-push hole: a role that was read-only in
 * the permission table and in the UI, undone by one route gated on the wrong
 * permission. A boundary enforced per-route is a boundary with a hole in it,
 * so the last test here walks the routes rather than trusting a list I typed.
 */

func twoPeople(t *testing.T, srv *Server) (alice, bob *store.User, aliceToken, bobToken string) {
	t.Helper()
	ctx := t.Context()
	// Developers, not admins: an admin can see everything and would make every
	// assertion below pass for the wrong reason.
	alice, aliceToken, err := srv.Store.CreateUser(ctx, "alice", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	bob, bobToken, err = srv.Store.CreateUser(ctx, "bob", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	return alice, bob, aliceToken, bobToken
}

// aliceSession adopts a real session and records Alice as its creator.
func aliceSession(t *testing.T, srv *Server, alice *store.User) string {
	t.Helper()
	const id = "session_alice"
	srv.claude().Adopt(id, "/tmp", time.Now(), false)
	if err := srv.Store.SetSessionOwner(t.Context(), "local", id, alice.ID, ""); err != nil {
		t.Fatal(err)
	}
	return id
}

/**
 * The list shows only what the caller may see.
 */
func TestSessionListIsPrivateByDefault(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	listed := func(token string) []string {
		res := do(handler, "GET", "/api/v1/sessions", token, "")
		if res.Code != http.StatusOK {
			t.Fatalf("list = %d", res.Code)
		}
		var body struct {
			Items []struct {
				SessionID string `json:"sessionId"`
			} `json:"items"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(body.Items))
		for _, item := range body.Items {
			ids = append(ids, item.SessionID)
		}
		return ids
	}

	if !listsSession(listed(aliceToken), id) {
		t.Error("Alice cannot see her own session")
	}
	if listsSession(listed(bobToken), id) {
		t.Error("Bob can see a session Alice created")
	}
}

/**
 * And the routes agree with the list.
 *
 * This is the half that matters. Filtering the list while the routes still
 * answer means a pasted link opens someone else's work.
 */
func TestSessionRoutesRefuseSomeoneElsesSession(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, _, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	for _, route := range []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/v1/sessions/" + id, ""},
		{"GET", "/api/v1/sessions/" + id + "/history", ""},
		{"POST", "/api/v1/sessions/" + id + "/open", ""},
		{"POST", "/api/v1/sessions/" + id + "/message", `{"content":"hello"}`},
		{"POST", "/api/v1/sessions/" + id + "/interrupt", ""},
		{"GET", "/api/v1/sessions/" + id + "/files", ""},
		{"GET", "/api/v1/sessions/" + id + "/git", ""},
		{"PATCH", "/api/v1/sessions/" + id + "/metadata", `{"displayName":"mine now"}`},
		{"POST", "/api/v1/sessions/" + id + "/archive", ""},
	} {
		res := do(handler, route.method, route.path, bobToken, route.body)
		/**
		 * 404, not 403.
		 *
		 * A 403 confirms the session exists, which is a fact about someone
		 * else's work and a probe oracle for anyone holding a guessed id.
		 */
		if res.Code != http.StatusNotFound {
			t.Errorf("%s %s as a stranger = %d, want 404", route.method, route.path, res.Code)
		}
	}
}

/**
 * The owner still reaches their own session.
 *
 * A boundary that refuses everyone is easy and useless. Asserted as "not 404",
 * because these run without a jcode bridge and the honest answer from most
 * session routes is a 409 saying the session is not open.
 */
func TestTheOwnerCanStillReachTheirSession(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	for _, path := range []string{
		"/api/v1/sessions/" + id,
		"/api/v1/sessions/" + id + "/history",
		"/api/v1/sessions/" + id + "/metadata",
	} {
		res := do(handler, "GET", path, aliceToken, "")
		if res.Code == http.StatusNotFound {
			t.Errorf("GET %s as the owner = 404; the owner must reach their own session", path)
		}
	}
}

/**
 * A shared session is reachable by the person it was shared with.
 */
func TestSharingASessionGrantsAccess(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, _, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	before := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", bobToken, "")
	if before.Code != http.StatusNotFound {
		t.Fatalf("before sharing = %d, want 404", before.Code)
	}

	if err := srv.Store.ShareSession(t.Context(), "local", id, store.ShareWithUser, bob.ID, alice.ID); err != nil {
		t.Fatal(err)
	}

	after := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", bobToken, "")
	if after.Code == http.StatusNotFound {
		t.Error("after sharing, the session is still hidden")
	}
}

/**
 * Sharing with a team reaches its members, and only its members.
 */
func TestSharingWithATeamGrantsAccessToMembers(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := t.Context()
	alice, bob, _, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	carol, carolToken, err := srv.Store.CreateUser(ctx, "carol", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	team, err := srv.Store.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.AddTeamMember(ctx, team.ID, bob.ID, store.RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	_ = carol

	if err := srv.Store.ShareSession(ctx, "local", id, store.ShareWithTeam, team.ID, alice.ID); err != nil {
		t.Fatal(err)
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", bobToken, ""); res.Code == http.StatusNotFound {
		t.Error("a team member cannot see a session shared with their team")
	}
	// Carol is in no team, so the share must not reach her.
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", carolToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("a non-member sees a team share: %d", res.Code)
	}
}

/**
 * An unowned session is visible only to the super administrator.
 *
 * These predate ownership or were started from a terminal. Showing them to
 * whoever asks would hand over work that might be anyone's; `cmd/claim`
 * assigns them deliberately instead.
 */
func TestUnownedSessionsAreSuperAdminOnly(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := t.Context()

	const id = "session_orphan"
	srv.claude().Adopt(id, "/tmp", time.Now(), false)

	_, devToken, err := srv.Store.CreateUser(ctx, "dev", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	_, adminToken, err := srv.Store.CreateUser(ctx, "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, superToken, err := srv.Store.CreateUser(ctx, "the-owner", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", devToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("a developer sees an unowned session: %d", res.Code)
	}
	// An ordinary admin manages accounts; that is not a reason to read work.
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", adminToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("an admin sees an unowned session: %d", res.Code)
	}
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", superToken, ""); res.Code == http.StatusNotFound {
		t.Error("the super administrator cannot see an unowned session")
	}
}

/**
 * Administration and access to work are separate privileges.
 */
func TestAdminCannotSeeOtherPeoplesSessions(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, _, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	_, adminToken, err := srv.Store.CreateUser(t.Context(), "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", adminToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("an admin can read a developer's session: %d", res.Code)
	}

	_, superToken, err := srv.Store.CreateUser(t.Context(), "the-owner", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/metadata", superToken, ""); res.Code == http.StatusNotFound {
		t.Error("the super administrator cannot see a session")
	}
}

/**
 * Runtimes and provider credentials are the super administrator's alone.
 *
 * Those routes install software with `npm install -g` and write API keys:
 * whoever holds them can run code as the service user and spend the company's
 * model quota.
 */
func TestServerManagementIsSuperAdminOnly(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := t.Context()

	_, adminToken, err := srv.Store.CreateUser(ctx, "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, superToken, err := srv.Store.CreateUser(ctx, "the-owner", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	for _, route := range []struct {
		method string
		path   string
		body   string
	}{
		{"POST", "/api/v1/jcode/install/codex", ""},
		{"POST", "/api/v1/jcode/providers/anthropic/api-key", `{"apiKey":"sk-test"}`},
		{"DELETE", "/api/v1/jcode/providers/anthropic/api-key", ""},
		{"POST", "/api/v1/jcode/recheck", ""},
	} {
		if res := do(handler, route.method, route.path, adminToken, route.body); res.Code != http.StatusForbidden {
			t.Errorf("%s %s as an admin = %d, want 403", route.method, route.path, res.Code)
		}
		// And the super administrator is not refused on permission.
		if res := do(handler, route.method, route.path, superToken, route.body); res.Code == http.StatusForbidden {
			t.Errorf("%s %s as the super administrator = 403", route.method, route.path)
		}
	}
}

/**
 * Every session route checks ownership.
 *
 * Walks the registered routes instead of trusting a list, because the failure
 * this prevents is a route added later by someone who did not know the rule.
 * A list I typed would have been correct on the day I typed it.
 */
func TestEverySessionRouteChecksOwnership(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	for _, route := range sessionRoutes(t) {
		path := strings.Replace(route.path, "{id}", id, 1)
		if strings.Contains(path, "{") {
			// Routes with a second parameter, e.g. a queue message id. The
			// session check runs before the handler either way, so a
			// placeholder is enough to exercise it.
			path = strings.NewReplacer(
				"{messageId}", "m1",
				"{provider}", "claude",
				// The unshare route's subject. Without these the path keeps its
				// braces, matches no route at all, and 404s for that reason
				// rather than because the check ran: a test that passes whether
				// or not the route is guarded.
				"{kind}", "user",
				"{subjectId}", "u1",
			).Replace(path)
		}
		if strings.Contains(path, "{") {
			t.Errorf("%s: a placeholder was left in the path, so this route is "+
				"not really being tested; add it to the replacer above", path)
			continue
		}
		/**
		 * The owner must reach the handler on this exact path.
		 *
		 * Without this the stranger's 404 below proves nothing: an unmatched
		 * path 404s too, so a typo in the substitution would look like a
		 * passing security check.
		 *
		 * Matched on the body rather than the status, because a handler may
		 * legitimately answer 404 itself — /acknowledge does, for a session
		 * that exists but is not open. Only the mux's own plain-text
		 * "404 page not found" means the route was never reached.
		 */
		if res := do(handler, route.method, path, aliceToken, "{}"); strings.Contains(res.Body.String(), "404 page not found") {
			t.Errorf("%s %s: matches no route, so the check below is vacuous", route.method, path)
			continue
		}

		res := do(handler, route.method, path, bobToken, "{}")
		if res.Code != http.StatusNotFound {
			t.Errorf("%s %s reached the handler as a stranger (%d); it must 404. "+
				"Register it with sessionAuthed rather than authed.",
				route.method, path, res.Code)
		}
	}
	_ = srv
}

/**
 * No session route answers by panicking.
 *
 * Every one of these is reachable with no harness attached, and the handlers
 * reach through `s.Sessions` freely. Three such nil dereferences were found
 * individually, and six more turned up the moment a test walked the routes as
 * their owner rather than as a stranger. They present as a dropped connection
 * with no status and no request id, which is the hardest kind of failure to
 * report.
 *
 * A 5xx that is a considered answer is fine; 500 from a panic is not. The
 * middleware now converts a panic into 500 with UNKNOWN, so that code is what
 * this looks for.
 */
func TestNoSessionRoutePanics(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	for _, route := range sessionRoutes(t) {
		path := strings.NewReplacer(
			"{id}", id, "{messageId}", "m1", "{provider}", "claude",
			"{kind}", "user", "{subjectId}", "u1",
		).Replace(route.path)

		res := do(handler, route.method, path, aliceToken, "{}")
		if res.Code == http.StatusInternalServerError && strings.Contains(res.Body.String(), "UNKNOWN") {
			t.Errorf("%s %s panicked; it must answer with a real status. Body: %s",
				route.method, path, res.Body.String())
		}
	}
}

type routeSpec struct{ method, path string }

/**
 * sessionRoutes reads the routes out of the server source.
 *
 * The mux does not expose its patterns, and a handler list built by hand is
 * the thing this test exists to avoid. Reading the registration is not elegant
 * but it cannot fall behind the code.
 */
func sessionRoutes(t *testing.T) []routeSpec {
	t.Helper()
	source := readServerSource(t)
	var routes []routeSpec
	for _, line := range strings.Split(source, "\n") {
		if !strings.Contains(line, "mux.HandleFunc(") || !strings.Contains(line, "/sessions/{id}") {
			continue
		}
		start := strings.Index(line, `"`)
		end := strings.Index(line[start+1:], `"`)
		if start < 0 || end < 0 {
			continue
		}
		spec := line[start+1 : start+1+end]
		parts := strings.SplitN(spec, " ", 2)
		if len(parts) != 2 {
			continue
		}
		routes = append(routes, routeSpec{method: parts[0], path: parts[1]})
	}
	if len(routes) < 20 {
		t.Fatalf("only found %d session routes; the parser is wrong, not the code", len(routes))
	}
	return routes
}

// listsSession is named for what it asks rather than reusing `contains`, which
// this package already defines for a different shape.
func listsSession(ids []string, id string) bool {
	for _, item := range ids {
		if item == id {
			return true
		}
	}
	return false
}

var _ = context.Background

// readServerSource returns server.go, for the route walk above.
func readServerSource(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatalf("reading server.go: %v", err)
	}
	return string(data)
}
