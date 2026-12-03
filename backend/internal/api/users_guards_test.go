package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * The last administrator cannot be removed.
 *
 * The self-delete rule already stops the obvious mistake. It does not stop
 * this one: two admins can remove each other down to one, and that one going
 * leaves an install nobody can manage — MANAGE_USERS is admin-only, and making
 * a new admin needs it too, so there is no way back from inside the product.
 */
func TestLastAdminCannotBeRemoved(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	/**
	 * A second account of the *same* role, so self-deletion is not what is
	 * being tested.
	 *
	 * super_admin, because the bootstrap account is one and the guard counts
	 * per role: an ordinary admin created here would leave exactly one super
	 * admin, and removing that is correctly refused for a different reason
	 * than the one under test.
	 */
	res := do(handler, "POST", "/api/v1/users", token, `{"name":"second","role":"super_admin"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body.String())
	}
	var made struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	list := do(handler, "GET", "/api/v1/users", made.Token, "")
	var users struct {
		Items []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &users); err != nil {
		t.Fatal(err)
	}

	/**
	 * With two of the same role, removing one is allowed.
	 *
	 * The account that bootstrapped this install is a super administrator, so
	 * the pair being tested is super admins. This said "admin" and found none,
	 * because the first account is no longer one: administration of people and
	 * ownership of the instance are separate roles now.
	 */
	var firstAdmin string
	for _, u := range users.Items {
		if u.Role == "super_admin" && u.ID != made.User.ID {
			firstAdmin = u.ID
		}
	}
	if firstAdmin == "" {
		t.Fatal("expected another super administrator to exist")
	}
	if got := do(handler, "DELETE", "/api/v1/users/"+firstAdmin, made.Token, ""); got.Code != http.StatusOK {
		t.Fatalf("removing one of two admins = %d %s", got.Code, got.Body.String())
	}

	// Now there is one. An operator with a fresh account tries to remove it.
	opRes := do(handler, "POST", "/api/v1/users", made.Token, `{"name":"op","role":"operator"}`)
	var op struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(opRes.Body.Bytes(), &op); err != nil {
		t.Fatal(err)
	}
	// Refused for lacking the permission at all, which is a different rule.
	if got := do(handler, "DELETE", "/api/v1/users/"+made.User.ID, op.Token, ""); got.Code != http.StatusForbidden {
		t.Fatalf("operator deleting a user = %d, want 403", got.Code)
	}

	/*
	 * The store rule itself, reached directly.
	 *
	 * Going through the API here proves nothing: the handler's self-delete
	 * guard fires first and returns 400 for its own reason, so this passed
	 * unchanged with the last-admin rule deleted. It has to be asked of the
	 * store, which is where the rule lives and where a second admin removing
	 * the last one would land.
	 */
	if err := server.Store.DeleteUser(t.Context(), made.User.ID); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("store.DeleteUser on the last admin = %v, want ErrLastAdmin", err)
	}

	// And through the API, where the message must name the fix.
	got := do(handler, "DELETE", "/api/v1/users/"+made.User.ID, made.Token, "")
	if got.Code != http.StatusBadRequest {
		t.Fatalf("last admin removing itself = %d, want 400: %s", got.Code, got.Body.String())
	}
	if !strings.Contains(strings.ToLower(got.Body.String()), "make another one first") &&
		!strings.Contains(strings.ToLower(got.Body.String()), "own account") {
		t.Fatalf("unhelpful message: %s", got.Body.String())
	}

	// And they are all still there.
	after := do(handler, "GET", "/api/v1/users", made.Token, "")
	var left struct {
		Items []struct {
			Role string `json:"role"`
		} `json:"items"`
	}
	if err := json.Unmarshal(after.Body.Bytes(), &left); err != nil {
		t.Fatal(err)
	}
	// Counting super administrators, which is the role the pair above had and
	// the one the guard protects: an install with none has lost the ability to
	// see unowned sessions or manage runtimes, with no way back from inside.
	owners := 0
	for _, u := range left.Items {
		if u.Role == "super_admin" {
			owners++
		}
	}
	if owners != 1 {
		t.Fatalf("super administrators = %d, want the install to still have one", owners)
	}
}

/*
 * The screen is not the boundary; the routes are.
 *
 * Settings hides the People tab from a non-administrator, which is about not
 * offering controls that would be refused. It is not what stops them: an
 * operator who forges the request must still be turned away by every route
 * behind it. Asserted here so that hiding the tab is never mistaken for
 * securing the endpoints.
 */
func TestUserRoutesRefuseANonAdministrator(t *testing.T) {
	server, handler := newTestServer(t)
	admin := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/users", admin, `{"name":"op","role":"operator"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body.String())
	}
	var op struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &op); err != nil {
		t.Fatal(err)
	}

	for _, probe := range []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/v1/users", ""},
		{"POST", "/api/v1/users", `{"name":"sneaky","role":"admin"}`},
		{"DELETE", "/api/v1/users/" + op.User.ID, ""},
	} {
		got := do(handler, probe.method, probe.path, op.Token, probe.body)
		if got.Code != http.StatusForbidden {
			t.Fatalf("%s %s as operator = %d, want 403: %s",
				probe.method, probe.path, got.Code, got.Body.String())
		}
	}

	// And nothing was created by the attempt.
	list := do(handler, "GET", "/api/v1/users", admin, "")
	if strings.Contains(list.Body.String(), "sneaky") {
		t.Fatal("an operator created a user")
	}
}

/*
 * Changing a role.
 *
 * Added because the alternative was editing the database by hand, which is
 * what actually happened four times in one morning: someone signs in through
 * SSO, lands as an operator, is shared a session, and is refused the moment
 * they try to send a message.
 */
func TestRoleCanBeChanged(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/users", token, `{"name":"newcomer","role":"operator"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body.String())
	}
	var made struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	// An operator cannot send a message: the wall this feature exists to
	// remove. Asserted first so the promotion below is shown to change
	// something real rather than only a string in a table.
	before := do(handler, "POST", "/api/v1/sessions", made.Token, `{"prompt":"hi"}`)
	if before.Code != http.StatusForbidden {
		t.Fatalf("operator create session = %d, want 403", before.Code)
	}

	got := do(handler, "PATCH", "/api/v1/users/"+made.User.ID+"/role", token, `{"role":"developer"}`)
	if got.Code != http.StatusOK {
		t.Fatalf("set role = %d %s", got.Code, got.Body.String())
	}

	// The role is read per request, so the same token now carries the new
	// permission without signing in again.
	after := do(handler, "POST", "/api/v1/sessions", made.Token, `{"prompt":"hi"}`)
	if after.Code == http.StatusForbidden {
		t.Error("still refused after promotion: the change did not take effect")
	}
}

// An unknown role would be stored and then grant nothing, because Can() fails
// closed. A successful-looking request that locks someone out of everything is
// worse than a rejection.
func TestUnknownRoleIsRefused(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/users", token, `{"name":"someone","role":"operator"}`)
	var made struct {
		User struct{ ID string } `json:"user"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	got := do(handler, "PATCH", "/api/v1/users/"+made.User.ID+"/role", token, `{"role":"wizard"}`)
	if got.Code != http.StatusBadRequest {
		t.Errorf("unknown role = %d, want 400", got.Code)
	}
}

/*
 * You cannot change your own role.
 *
 * The last-admin guard does not cover this: with two administrators, either
 * may demote themselves, the count stays legal, and the person who did it can
 * no longer undo it.
 */
func TestOwnRoleCannotBeChanged(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	list := do(handler, "GET", "/api/v1/users", token, "")
	var users struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &users); err != nil {
		t.Fatal(err)
	}
	if len(users.Items) == 0 {
		t.Fatal("no users")
	}

	got := do(handler, "PATCH", "/api/v1/users/"+users.Items[0].ID+"/role", token, `{"role":"operator"}`)
	if got.Code != http.StatusBadRequest {
		t.Errorf("self role change = %d, want 400", got.Code)
	}
	if !strings.Contains(got.Body.String(), "your own role") {
		t.Errorf("message does not say why: %s", got.Body.String())
	}
}

// Demoting the last administrator empties the role exactly as deleting them
// would, and leaves an install nobody can manage.
func TestLastAdminCannotBeDemoted(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// A second super admin, so the actor is not the account being demoted.
	res := do(handler, "POST", "/api/v1/users", token, `{"name":"second","role":"super_admin"}`)
	var made struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	list := do(handler, "GET", "/api/v1/users", made.Token, "")
	var users struct {
		Items []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &users); err != nil {
		t.Fatal(err)
	}

	// With two, demoting one is allowed.
	var first string
	for _, u := range users.Items {
		if u.Role == store.RoleSuperAdmin && u.ID != made.User.ID {
			first = u.ID
		}
	}
	if first == "" {
		t.Fatal("no other super admin found")
	}
	if got := do(handler, "PATCH", "/api/v1/users/"+first+"/role", made.Token, `{"role":"developer"}`); got.Code != http.StatusOK {
		t.Fatalf("demote with two = %d %s", got.Code, got.Body.String())
	}

	// Now there is one, and it is the actor, so this is refused as a
	// self-change before the last-admin rule is even reached. Demoting via
	// another admin account is what proves the store guard.
	admin := do(handler, "POST", "/api/v1/users", made.Token, `{"name":"plain-admin","role":"admin"}`)
	var other struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(admin.Body.Bytes(), &other); err != nil {
		t.Fatal(err)
	}
	got := do(handler, "PATCH", "/api/v1/users/"+made.User.ID+"/role", other.Token, `{"role":"developer"}`)
	if got.Code != http.StatusBadRequest {
		t.Errorf("demoting the last super admin = %d, want 400", got.Code)
	}
	if !strings.Contains(got.Body.String(), "only administrator") {
		t.Errorf("message does not name the fix: %s", got.Body.String())
	}
}

// Nobody may grant a role they do not hold, or "promote someone, then sign in
// as them" becomes a two-step privilege escalation.
func TestAdminCannotGrantSuperAdmin(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	admin := do(handler, "POST", "/api/v1/users", token, `{"name":"plain-admin","role":"admin"}`)
	var actor struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(admin.Body.Bytes(), &actor); err != nil {
		t.Fatal(err)
	}

	target := do(handler, "POST", "/api/v1/users", token, `{"name":"target","role":"operator"}`)
	var victim struct {
		User struct{ ID string } `json:"user"`
	}
	if err := json.Unmarshal(target.Body.Bytes(), &victim); err != nil {
		t.Fatal(err)
	}

	got := do(handler, "PATCH", "/api/v1/users/"+victim.User.ID+"/role", actor.Token, `{"role":"super_admin"}`)
	if got.Code != http.StatusForbidden {
		t.Errorf("admin granting super_admin = %d, want 403", got.Code)
	}
}

// Managing people is admin-only, and the role route is no exception.
func TestOperatorCannotChangeRoles(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	op := do(handler, "POST", "/api/v1/users", token, `{"name":"watcher","role":"operator"}`)
	var made struct {
		User  struct{ ID string } `json:"user"`
		Token string              `json:"token"`
	}
	if err := json.Unmarshal(op.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	got := do(handler, "PATCH", "/api/v1/users/"+made.User.ID+"/role", made.Token, `{"role":"admin"}`)
	if got.Code != http.StatusForbidden {
		t.Errorf("operator changing a role = %d, want 403", got.Code)
	}
	_ = errors.New("")
}
