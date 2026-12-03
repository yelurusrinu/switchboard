package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Group endpoints, tested through the real router. Route patterns matter as much
// as handlers here: "/groups/reorder" and "/groups/{id}" overlap, and a wrong
// precedence would send a reorder into the patch handler.

/**
 * adminToken is the instance owner, not an ordinary administrator.
 *
 * Super admin, because that is what the first account on a real install
 * becomes and because these tests exercise handlers rather than the privacy
 * boundary: a session constructed directly in a test has no recorded owner, so
 * an ordinary account is answered 404 by `requireSessionAccess` before the
 * handler under test ever runs.
 *
 * The boundary itself is tested in privacy_test.go, with accounts that are
 * deliberately not this one.
 */
func adminToken(t *testing.T, server *Server) string {
	t.Helper()
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func decodeGroup(t *testing.T, body []byte) store.Group {
	t.Helper()
	var group store.Group
	if err := json.Unmarshal(body, &group); err != nil {
		t.Fatalf("decode group: %v (%s)", err, body)
	}
	return group
}

func TestGroupCRUDThroughTheAPI(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/groups", token, `{"name":"Work"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", res.Code, res.Body.String())
	}
	work := decodeGroup(t, res.Body.Bytes())
	if work.Name != "Work" || work.ParentID != nil {
		t.Fatalf("created group = %+v", work)
	}

	// A sub-group, which is the second half of what the user asked for.
	res = do(handler, "POST", "/api/v1/groups", token, `{"name":"Backend","parentId":"`+work.ID+`"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create child = %d: %s", res.Code, res.Body.String())
	}
	backend := decodeGroup(t, res.Body.Bytes())
	if backend.ParentID == nil || *backend.ParentID != work.ID {
		t.Fatalf("child parent = %v", backend.ParentID)
	}

	res = do(handler, "GET", "/api/v1/groups", token, "")
	var tree struct {
		Items []store.Group `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Items) != 1 {
		t.Fatalf("root groups = %d, want 1", len(tree.Items))
	}
	if len(tree.Items[0].Children) != 1 {
		t.Fatalf("Work children = %d, want 1", len(tree.Items[0].Children))
	}

	res = do(handler, "PATCH", "/api/v1/groups/"+work.ID, token, `{"name":"Work stuff","collapsed":true}`)
	if res.Code != http.StatusOK {
		t.Fatalf("patch = %d: %s", res.Code, res.Body.String())
	}
	patched := decodeGroup(t, res.Body.Bytes())
	if patched.Name != "Work stuff" || !patched.Collapsed {
		t.Errorf("patched = %+v", patched)
	}

	res = do(handler, "DELETE", "/api/v1/groups/"+work.ID, token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", res.Code, res.Body.String())
	}
	// The response must be explicit that no jcode session was deleted.
	if !contains(res.Body.String(), "No jcode session was deleted") {
		t.Errorf("delete response should reassure about sessions: %s", res.Body.String())
	}
}

func TestReorderRouteIsNotCapturedByTheIDRoute(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	first := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"A"}`).Body.Bytes())
	second := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"B"}`).Body.Bytes())

	// If "/groups/{id}" won this pattern, "reorder" would be treated as an id.
	res := do(handler, "POST", "/api/v1/groups/reorder", token,
		`{"orderedIds":["`+second.ID+`","`+first.ID+`"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("reorder = %d: %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", "/api/v1/groups", token, "")
	var tree struct {
		Items []store.Group `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Items) != 2 || tree.Items[0].ID != second.ID {
		t.Errorf("order after reorder = %v", []string{tree.Items[0].ID, tree.Items[1].ID})
	}
}

func TestMoveGroupThroughTheAPI(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	work := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"Work"}`).Body.Bytes())
	personal := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"Personal"}`).Body.Bytes())

	// Drag Personal into Work.
	res := do(handler, "POST", "/api/v1/groups/"+personal.ID+"/move", token, `{"parentId":"`+work.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("move = %d: %s", res.Code, res.Body.String())
	}
	moved := decodeGroup(t, res.Body.Bytes())
	if moved.ParentID == nil || *moved.ParentID != work.ID {
		t.Fatalf("parent after move = %v", moved.ParentID)
	}

	// Drag back to the top level: null parent must be expressible.
	res = do(handler, "POST", "/api/v1/groups/"+personal.ID+"/move", token, `{"parentId":null}`)
	if res.Code != http.StatusOK {
		t.Fatalf("move to root = %d: %s", res.Code, res.Body.String())
	}
	if decodeGroup(t, res.Body.Bytes()).ParentID != nil {
		t.Error("the group did not return to the root")
	}
}

func TestMoveIntoOwnDescendantIsRefusedWithAUsefulMessage(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	parent := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"Parent"}`).Body.Bytes())
	child := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token,
		`{"name":"Child","parentId":"`+parent.ID+`"}`).Body.Bytes())

	res := do(handler, "POST", "/api/v1/groups/"+parent.ID+"/move", token, `{"parentId":"`+child.ID+`"}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("cycle move = %d, want 400: %s", res.Code, res.Body.String())
	}
	var body errorResponse
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	// The user just dragged something; the message has to say why it snapped back.
	if !contains(body.Error.Message, "inside itself") {
		t.Errorf("message = %q", body.Error.Message)
	}
	if body.Error.Code != "OPERATION_REJECTED" {
		t.Errorf("code = %q", body.Error.Code)
	}
}

func TestAssignSessionToGroupThroughTheAPI(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	group := decodeGroup(t, do(handler, "POST", "/api/v1/groups", token, `{"name":"Work"}`).Body.Bytes())

	// Dropping a session onto a group.
	res := do(handler, "POST", "/api/v1/sessions/session_abc/group", token, `{"groupId":"`+group.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("assign = %d: %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", "/api/v1/groups", token, "")
	var tree struct {
		Items []store.Group `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Items[0].SessionIDs) != 1 || tree.Items[0].SessionIDs[0] != "session_abc" {
		t.Fatalf("group sessions = %v", tree.Items[0].SessionIDs)
	}

	// Dragging it out again.
	res = do(handler, "POST", "/api/v1/sessions/session_abc/group", token, `{"groupId":""}`)
	if res.Code != http.StatusOK {
		t.Fatalf("ungroup = %d: %s", res.Code, res.Body.String())
	}
	// A fresh struct: unmarshalling into the previous one appends to the existing
	// slice instead of replacing it, which reads as a stale result.
	var afterUngroup struct {
		Items []store.Group `json:"items"`
	}
	res = do(handler, "GET", "/api/v1/groups", token, "")
	if err := json.Unmarshal(res.Body.Bytes(), &afterUngroup); err != nil {
		t.Fatal(err)
	}
	if len(afterUngroup.Items[0].SessionIDs) != 0 {
		t.Errorf("session still grouped: %v", afterUngroup.Items[0].SessionIDs)
	}
}

func TestAssignToUnknownGroupIs404(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/sessions/session_abc/group", token, `{"groupId":"grp_nope"}`)
	if res.Code != http.StatusNotFound {
		t.Errorf("assign to unknown group = %d, want 404: %s", res.Code, res.Body.String())
	}
}

func TestGroupEndpointsRequirePermission(t *testing.T) {
	server, handler := newTestServer(t)

	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}

	// A viewer may see the arrangement but must not rearrange it.
	if res := do(handler, "GET", "/api/v1/groups", viewerToken, ""); res.Code != http.StatusOK {
		t.Errorf("viewer listing groups = %d, want 200", res.Code)
	}
	for _, attempt := range []struct {
		method, path, body string
	}{
		{"POST", "/api/v1/groups", `{"name":"nope"}`},
		{"PATCH", "/api/v1/groups/grp_x", `{"name":"nope"}`},
		{"DELETE", "/api/v1/groups/grp_x", ""},
		{"POST", "/api/v1/groups/grp_x/move", `{"parentId":null}`},
		{"POST", "/api/v1/sessions/s1/group", `{"groupId":"grp_x"}`},
	} {
		res := do(handler, attempt.method, attempt.path, viewerToken, attempt.body)
		if res.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403", attempt.method, attempt.path, res.Code)
		}
	}
}

func TestGroupEndpointsRejectBadInput(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	cases := []struct {
		name, method, path, body string
		want                     int
	}{
		{"empty name", "POST", "/api/v1/groups", `{"name":"  "}`, http.StatusBadRequest},
		{"malformed json", "POST", "/api/v1/groups", `{"name":`, http.StatusBadRequest},
		{"unknown field", "POST", "/api/v1/groups", `{"name":"x","surprise":1}`, http.StatusBadRequest},
		{"unknown parent", "POST", "/api/v1/groups", `{"name":"x","parentId":"grp_nope"}`, http.StatusNotFound},
		{"patch unknown group", "PATCH", "/api/v1/groups/grp_nope", `{"name":"x"}`, http.StatusNotFound},
		{"delete unknown group", "DELETE", "/api/v1/groups/grp_nope", "", http.StatusNotFound},
		{"empty reorder", "POST", "/api/v1/groups/reorder", `{"orderedIds":[]}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		res := do(handler, tc.method, tc.path, token, tc.body)
		if res.Code != tc.want {
			t.Errorf("%s = %d, want %d: %s", tc.name, res.Code, tc.want, res.Body.String())
		}
	}
}

func TestEmptyStringParentMeansRoot(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// A UI that sends "" for "no parent" must not get a 404 for a group whose id
	// is the empty string.
	res := do(handler, "POST", "/api/v1/groups", token, `{"name":"Root","parentId":""}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create with empty parent = %d: %s", res.Code, res.Body.String())
	}
	if decodeGroup(t, res.Body.Bytes()).ParentID != nil {
		t.Error("an empty parentId should mean the root")
	}
}

func contains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}
