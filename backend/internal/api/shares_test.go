package api

/**
 * Sharing a session, from the outside.
 *
 * The store already had the table and the visibility check; these are about
 * the boundary the routes draw around them. What matters is not that a share
 * row can be written, but who may write one and what changes for the person on
 * the other end.
 */

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// shareBody is the JSON both the share and subject routes answer with.
type shareBody struct {
	Items []store.SessionShare `json:"items"`
	Users []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"users"`
	Teams []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"teams"`
}

func decodeShares(t *testing.T, body string) shareBody {
	t.Helper()
	var parsed shareBody
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return parsed
}

/**
 * The point of the feature: a shared session becomes visible.
 *
 * Asserted through the list endpoint rather than the store, because "Bob can
 * see it" means it appears where Bob looks.
 */
func TestSharingMakesASessionVisible(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusNotFound {
		t.Fatalf("before sharing, Bob got %d; want 404", res.Code)
	}

	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"user","subjectId":"`+bob.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("share = %d: %s", res.Code, res.Body.String())
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusOK {
		t.Errorf("after sharing, Bob got %d; want 200: %s", res.Code, res.Body.String())
	}

	// And it is in the list he sees, not merely reachable by id.
	list := do(handler, "GET", "/api/v1/sessions", bobToken, "")
	if !strings.Contains(list.Body.String(), id) {
		t.Errorf("the shared session is not in Bob's list: %s", list.Body.String())
	}
}

// Withdrawing a grant takes the access away again.
func TestUnsharingTakesAccessBack(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"user","subjectId":"`+bob.ID+`"}`)
	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusOK {
		t.Fatalf("setup: Bob cannot see the shared session (%d)", res.Code)
	}

	res := do(handler, "DELETE", "/api/v1/sessions/"+id+"/shares/user/"+bob.ID, aliceToken, "")
	if res.Code != http.StatusNoContent {
		t.Fatalf("unshare = %d: %s", res.Code, res.Body.String())
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("after unsharing, Bob got %d; want 404", res.Code)
	}
}

/**
 * A share is not transitive.
 *
 * The reason sharing is owner-only rather than "anyone who can see it": if the
 * recipient could share onwards, one grant would spread with no way for the
 * owner to see how far it had gone.
 */
func TestARecipientCannotShareOnwards(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	carol, _, err := srv.Store.CreateUser(t.Context(), "carol", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}

	do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"user","subjectId":"`+bob.ID+`"}`)

	// Bob can read it...
	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusOK {
		t.Fatalf("setup: Bob cannot see the session (%d)", res.Code)
	}
	// ...and still cannot pass it on, or even see who else has it.
	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", bobToken,
		`{"subjectKind":"user","subjectId":"`+carol.ID+`"}`)
	if res.Code != http.StatusNotFound {
		t.Errorf("Bob shared someone else's session: %d %s", res.Code, res.Body.String())
	}
	if res := do(handler, "GET", "/api/v1/sessions/"+id+"/shares", bobToken, ""); res.Code != http.StatusNotFound {
		t.Errorf("Bob read the share list: %d", res.Code)
	}
}

// Sharing with a team reaches its members.
func TestSharingWithATeam(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, bobToken := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)
	ctx := t.Context()

	team, err := srv.Store.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.AddTeamMember(ctx, team.ID, bob.ID, store.RoleDeveloper); err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"team","subjectId":"`+team.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("share with team = %d: %s", res.Code, res.Body.String())
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id, bobToken, ""); res.Code != http.StatusOK {
		t.Errorf("a team member cannot see the session: %d", res.Code)
	}

	// The list names the team, so the owner can see what they granted.
	shares := decodeShares(t, do(handler, "GET", "/api/v1/sessions/"+id+"/shares", aliceToken, "").Body.String())
	if len(shares.Items) != 1 || shares.Items[0].SubjectName != "Platform" {
		t.Errorf("share list = %+v; want one entry named Platform", shares.Items)
	}
}

/**
 * Sharing twice is not an error.
 *
 * A share control that fails the second time is worse than one that is simply
 * idempotent, and the duplicate would otherwise be a unique-constraint error
 * shown to someone who did nothing wrong.
 */
func TestSharingTwiceIsFine(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	body := `{"subjectKind":"user","subjectId":"` + bob.ID + `"}`
	do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken, body)
	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken, body)
	if res.Code != http.StatusOK {
		t.Fatalf("second share = %d: %s", res.Code, res.Body.String())
	}
	if shares := decodeShares(t, res.Body.String()); len(shares.Items) != 1 {
		t.Errorf("sharing twice made %d rows; want 1", len(shares.Items))
	}
}

// A share aimed at nobody is refused, rather than stored as a grant that looks
// real and gives nobody access.
func TestShareSubjectMustExist(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	for _, body := range []string{
		`{"subjectKind":"user","subjectId":"nobody"}`,
		`{"subjectKind":"team","subjectId":"nothing"}`,
		`{"subjectKind":"wizard","subjectId":"x"}`,
		`{"subjectKind":"user","subjectId":""}`,
	} {
		res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken, body)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s = %d; want 400", body, res.Code)
		}
	}
}

// Sharing with yourself is refused: it grants nothing and would sit in the
// list saying something untrue about who has access.
func TestCannotShareWithYourself(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, _, aliceToken, _ := twoPeople(t, srv)
	id := aliceSession(t, srv, alice)

	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"user","subjectId":"`+alice.ID+`"}`)
	if res.Code != http.StatusBadRequest {
		t.Errorf("sharing with yourself = %d; want 400", res.Code)
	}
}

/**
 * The subject list offers everyone but you, and is not admin-only.
 *
 * Behind MANAGE_USERS it would mean only administrators could share, which
 * would make the feature useless to the people who own most of the sessions.
 */
func TestShareSubjectsExcludeYourselfAndAreNotAdminOnly(t *testing.T) {
	srv, handler := newTestServer(t)
	alice, bob, aliceToken, _ := twoPeople(t, srv)

	res := do(handler, "GET", "/api/v1/share-subjects", aliceToken, "")
	if res.Code != http.StatusOK {
		t.Fatalf("share-subjects as a developer = %d", res.Code)
	}
	subjects := decodeShares(t, res.Body.String())

	var names []string
	for _, u := range subjects.Users {
		names = append(names, u.ID)
	}
	if !listsSession(names, bob.ID) {
		t.Errorf("Bob is not offered: %v", names)
	}
	if listsSession(names, alice.ID) {
		t.Errorf("the caller offers to share with themselves: %v", names)
	}
}

/**
 * A session nobody owns cannot be shared.
 *
 * These are the pre-ownership backlog. Letting anyone share one would be a way
 * to hand out access to work whose author is unknown; `cmd/claim` is how they
 * get an owner.
 */
func TestAnUnownedSessionCannotBeShared(t *testing.T) {
	srv, handler := newTestServer(t)
	_, bob, aliceToken, _ := twoPeople(t, srv)

	const id = "session_orphan"
	srv.claude().Adopt(id, "/tmp", time.Now(), false)

	res := do(handler, "POST", "/api/v1/sessions/"+id+"/shares", aliceToken,
		`{"subjectKind":"user","subjectId":"`+bob.ID+`"}`)
	if res.Code != http.StatusNotFound {
		t.Errorf("sharing an unowned session = %d; want 404", res.Code)
	}
}
