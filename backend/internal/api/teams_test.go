package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Team endpoints, and session ownership.
 *
 * Two things worth testing here rather than in the store. First, that team
 * administration is actually gated: membership decides who can write where, so
 * an endpoint anyone could call would let a developer promote themselves.
 * Second, that ownership survives the round trip from creation to the list,
 * because a `created_by` recorded and then dropped on the way out looks
 * exactly like one never recorded.
 */

func decodeItems[T any](t *testing.T, body []byte) []T {
	t.Helper()
	var wrapper struct {
		Items []T `json:"items"`
	}
	if err := json.Unmarshal(body, &wrapper); err != nil {
		t.Fatalf("decoding: %v\n%s", err, body)
	}
	return wrapper.Items
}

/**
 * Only an administrator may shape teams.
 *
 * Being able to add yourself to a team is being able to grant yourself write
 * access to its projects, so this is an access-control endpoint wearing the
 * clothes of an organisational one.
 */
func TestTeamAdministrationIsAdminOnly(t *testing.T) {
	server, handler := newTestServer(t)

	_, devToken, err := server.Store.CreateUser(t.Context(), "a-developer", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	_, opToken, err := server.Store.CreateUser(t.Context(), "an-operator", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		who    string
		token  string
		method string
		path   string
		body   string
	}{
		{"developer", devToken, "GET", "/api/v1/teams", ""},
		{"developer", devToken, "POST", "/api/v1/teams", `{"name":"Sneaky"}`},
		{"developer", devToken, "POST", "/api/v1/teams/t1/members", `{"userId":"u1","role":"developer"}`},
		{"developer", devToken, "DELETE", "/api/v1/teams/t1", ""},
		{"operator", opToken, "GET", "/api/v1/teams", ""},
		{"operator", opToken, "POST", "/api/v1/teams", `{"name":"Sneaky"}`},
	} {
		res := do(handler, tc.method, tc.path, tc.token, tc.body)
		if res.Code != http.StatusForbidden {
			t.Errorf("%s %s as %s = %d, want 403", tc.method, tc.path, tc.who, res.Code)
		}
	}
}

/**
 * Everyone can see their own memberships.
 *
 * This is how the UI knows which role the caller holds where, so gating it
 * behind administration would leave the app unable to tell someone whether
 * they may send a message. It discloses only the caller's own rows.
 */
func TestMyTeamsIsAvailableToEveryone(t *testing.T) {
	server, handler := newTestServer(t)
	ctx := t.Context()

	user, token, err := server.Store.CreateUser(ctx, "a-developer", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	platform, err := server.Store.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}
	payments, err := server.Store.CreateTeam(ctx, "Payments", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Store.AddTeamMember(ctx, platform.ID, user.ID, store.RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	// payments exists and they are not in it, which is what makes the
	// assertion below meaningful rather than vacuous.
	_ = payments

	res := do(handler, "GET", "/api/v1/teams/my", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	memberships := decodeItems[store.TeamMembership](t, res.Body.Bytes())
	if len(memberships) != 1 {
		t.Fatalf("memberships = %d, want only the one they belong to", len(memberships))
	}
	if memberships[0].TeamID != platform.ID || memberships[0].Role != store.RoleDeveloper {
		t.Errorf("membership = %+v", memberships[0])
	}
	if memberships[0].TeamID == payments.ID {
		t.Error("a team they are not in must not be listed")
	}
}

/**
 * An admin can build a team end to end through the API.
 *
 * The happy path, asserted through the endpoints rather than the store,
 * because the wiring between them is what this test is for.
 */
func TestTeamLifecycleThroughTheAPI(t *testing.T) {
	server, handler := newTestServer(t)
	ctx := t.Context()

	admin, adminToken, err := server.Store.CreateUser(ctx, "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/teams", adminToken, `{"name":"Platform Team","description":"owns the runtime"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", res.Code, res.Body.String())
	}
	var team store.Team
	if err := json.Unmarshal(res.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if team.Slug != "platform-team" {
		t.Errorf("slug = %q", team.Slug)
	}

	res = do(handler, "POST", "/api/v1/teams/"+team.ID+"/members", adminToken,
		`{"userId":"`+admin.ID+`","role":"operator"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("add member = %d: %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", "/api/v1/teams/"+team.ID+"/members", adminToken, "")
	members := decodeItems[store.TeamMember](t, res.Body.Bytes())
	if len(members) != 1 || members[0].Role != store.RoleOperator {
		t.Fatalf("members = %+v", members)
	}

	res = do(handler, "DELETE", "/api/v1/teams/"+team.ID+"/members/"+admin.ID, adminToken, "")
	if res.Code != http.StatusNoContent {
		t.Errorf("remove member = %d", res.Code)
	}
	res = do(handler, "DELETE", "/api/v1/teams/"+team.ID, adminToken, "")
	if res.Code != http.StatusNoContent {
		t.Errorf("delete team = %d", res.Code)
	}
}

/**
 * A missing role must not grant write access.
 *
 * A client that forgets the field, or sends an empty string, gets the narrower
 * of the two working roles. The alternative is a typo silently handing someone
 * the ability to drive agents.
 */
func TestAddingAMemberWithoutARoleIsReadOnly(t *testing.T) {
	server, handler := newTestServer(t)
	ctx := t.Context()

	admin, adminToken, err := server.Store.CreateUser(ctx, "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	team, err := server.Store.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/teams/"+team.ID+"/members", adminToken,
		`{"userId":"`+admin.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("add = %d: %s", res.Code, res.Body.String())
	}

	role, err := server.Store.EffectiveRole(ctx, admin.ID, team.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Resolved as admin because the account is one; the stored membership is
	// what this asserts.
	members, err := server.Store.TeamMembers(ctx, team.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 || members[0].Role != store.RoleOperator {
		t.Fatalf("stored role = %+v, want the read-only default", members)
	}
	if role != store.RoleAdmin {
		t.Errorf("effective role = %q, want admin to outrank the membership", role)
	}
}

/**
 * A team name that cannot make a usable identifier is refused.
 *
 * The slug names a directory and a unix group in phase 2. A name of "..."
 * quietly becoming an empty string is how a path like /srv/teams/ gets built.
 */
func TestTeamNamesThatCannotBeSlugsAreRefused(t *testing.T) {
	server, handler := newTestServer(t)

	_, adminToken, err := server.Store.CreateUser(t.Context(), "an-admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"...", "///", "", "   ", "x"} {
		body, _ := json.Marshal(map[string]string{"name": name})
		res := do(handler, "POST", "/api/v1/teams", adminToken, string(body))
		if res.Code == http.StatusCreated {
			t.Errorf("a team named %q was created; it cannot make a usable identifier", name)
		}
	}
}

/**
 * Ownership survives the round trip to the session list.
 *
 * Recorded on creation and reported on the way out. A `created_by` that is
 * written and then dropped from the summary is indistinguishable, from the
 * UI's side, from one that was never recorded.
 */
func TestSessionListReportsAndFiltersByOwner(t *testing.T) {
	server, handler := newTestServer(t)
	ctx := t.Context()

	alice, aliceToken, err := server.Store.CreateUser(ctx, "alice", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_, bobToken, err := server.Store.CreateUser(ctx, "bob", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	/**
	 * A session the listing will actually return.
	 *
	 * The list is assembled from the runtimes and only *enriched* from
	 * metadata, so a metadata row alone produces nothing: my first version of
	 * this test wrote one and asserted Bob could not see it, which passed
	 * because nobody could see it. Adopting a Claude Code session puts a real
	 * row in the listing without needing a jcode bridge.
	 */
	server.claude().Adopt("session_alice", "/tmp", time.Now(), false)
	if err := server.Store.SetSessionOwner(ctx, "local", "session_alice", alice.ID, ""); err != nil {
		t.Fatal(err)
	}

	/**
	 * The row carries the owner.
	 *
	 * Asserted explicitly, because dropping `createdBy` from the summary is
	 * invisible to a filter test: `owner=me` would then match nothing and
	 * "Bob does not see Alice's session" would pass for the wrong reason. The
	 * session is listed here from metadata alone, with no runtime wired, which
	 * is exactly the path a Manager without jcode takes.
	 */
	res := do(handler, "GET", "/api/v1/sessions", aliceToken, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d", res.Code)
	}
	var all struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range all.Items {
		if item.SessionID != "session_alice" {
			continue
		}
		found = true
		if item.CreatedBy != alice.ID {
			t.Errorf("createdBy = %q, want %q on the row", item.CreatedBy, alice.ID)
		}
	}
	if !found {
		t.Fatal("the owned session was not listed at all")
	}

	// And Alice sees it under owner=me, which is the other half: a filter that
	// excluded everything would satisfy the Bob assertion below on its own.
	res = do(handler, "GET", "/api/v1/sessions?owner=me", aliceToken, "")
	if err := json.Unmarshal(res.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	found = false
	for _, item := range all.Items {
		if item.SessionID == "session_alice" {
			found = true
		}
	}
	if !found {
		t.Error("owner=me hid the caller's own session")
	}

	// owner=me for Bob must not include a session Alice created.
	res = do(handler, "GET", "/api/v1/sessions?owner=me", bobToken, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d", res.Code)
	}
	var listed struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	for _, item := range listed.Items {
		if item.SessionID == "session_alice" {
			t.Error("owner=me returned a session created by someone else")
		}
	}
}
