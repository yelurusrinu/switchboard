package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

/*
 * The status filter has to cover every runtime in the list.
 *
 * jcode's sessions are filtered inside Sessions.List; Claude Code's are merged
 * into the result after that call. So for a long time the filters let them
 * straight through: "Running" listed 25 sessions of which 22 were idle Claude
 * Code shells from three weeks ago, and "Needs attention" listed the same 22
 * with no attention on any of them.
 *
 * Worth a test rather than a fix alone, because the merge happening after the
 * filter is not visible from either piece of code on its own.
 */
func TestStatusFilterAppliesToClaudeSessions(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// An idle Claude Code session: adopted, not running.
	idle := "idle-claude-session"
	server.claude().Adopt(idle, t.TempDir(), time.Now(), false)

	list := func(query string) []map[string]any {
		t.Helper()
		res := do(handler, "GET", "/api/v1/sessions"+query, token, "")
		if res.Code != http.StatusOK {
			t.Fatalf("list%s = %d %s", query, res.Code, res.Body.String())
		}
		var body struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Items
	}

	// Without a filter it is present: this is a real session and hiding it
	// would be a different bug.
	found := false
	for _, item := range list("") {
		if item["sessionId"] == idle {
			found = true
		}
	}
	if !found {
		t.Fatal("the idle Claude session is missing from an unfiltered list")
	}

	// Asking for running sessions must not return it.
	for _, item := range list("?status=RUNNING") {
		if item["sessionId"] == idle {
			t.Errorf("an IDLE session was returned by status=RUNNING (state %v)", item["state"])
		}
	}

	// Nor must "needs attention", which is a property rather than a state and
	// so takes a different branch.
	for _, item := range list("?status=ATTENTION") {
		if item["sessionId"] == idle {
			t.Errorf("a session with no attention was returned by status=ATTENTION")
		}
	}
}

// The count beside the filter has to agree with the rows under it. A total
// that includes filtered-out sessions sends someone hunting for rows that
// were never coming.
func TestStatusFilterTotalMatchesTheRows(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	server.claude().Adopt("idle-one", t.TempDir(), time.Now(), false)
	server.claude().Adopt("idle-two", t.TempDir(), time.Now(), false)

	res := do(handler, "GET", "/api/v1/sessions?status=RUNNING", token, "")
	var body struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != len(body.Items) {
		t.Errorf("total = %d but %d rows returned", body.Total, len(body.Items))
	}
}
