package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Docs belong to a session and follow who may see it. Alice owns the session; Bob is a stranger until it is shared.
func docJSON(t *testing.T, body string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), into); err != nil {
		t.Fatalf("bad json %q: %v", body, err)
	}
}

func TestDocsFollowSessionAccess(t *testing.T) {
	srv, h := newTestServer(t)
	alice, bob, at, bt := twoPeople(t, srv)
	sid := aliceSession(t, srv, alice)

	res := do(h, "POST", "/api/v1/sessions/"+sid+"/docs", at, `{"title":"Plan","content":"# hi"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	var d struct{ ID, Title string }
	docJSON(t, res.Body.String(), &d)

	// Bob cannot list, read, edit, version, restore, share or delete it: every one is a 404 (not a 403).
	for _, c := range []struct{ m, p, b string }{
		{"GET", "/api/v1/sessions/" + sid + "/docs", ""},
		{"POST", "/api/v1/sessions/" + sid + "/docs", `{"title":"x","content":"y"}`},
		{"GET", "/api/v1/docs/" + d.ID, ""},
		{"PUT", "/api/v1/docs/" + d.ID, `{"content":"hijack"}`},
		{"GET", "/api/v1/docs/" + d.ID + "/versions", ""},
		{"POST", "/api/v1/docs/" + d.ID + "/versions/1/restore", "{}"},
		{"POST", "/api/v1/docs/" + d.ID + "/share", `{"on":true}`},
		{"DELETE", "/api/v1/docs/" + d.ID, ""},
	} {
		if r := do(h, c.m, c.p, bt, c.b); r.Code != http.StatusNotFound {
			t.Errorf("stranger %s %s = %d, want 404", c.m, c.p, r.Code)
		}
	}
	// And it is not in his list of everything.
	var all struct{ Items []struct{ ID string } }
	docJSON(t, do(h, "GET", "/api/v1/docs", bt, "").Body.String(), &all)
	if len(all.Items) != 0 {
		t.Fatalf("a stranger's list shows %d docs", len(all.Items))
	}
	// Nothing was changed by his attempts.
	var cur struct{ Content string }
	docJSON(t, do(h, "GET", "/api/v1/docs/"+d.ID, at, "").Body.String(), &cur)
	if cur.Content != "# hi" {
		t.Fatalf("a stranger changed the doc: %q", cur.Content)
	}

	// Share the SESSION with Bob: he reads and edits the doc, but cannot share or delete it, and never sees the link.
	if r := do(h, "POST", "/api/v1/sessions/"+sid+"/shares", at, `{"subjectKind":"user","subjectId":"`+bob.ID+`"}`); r.Code >= 300 {
		t.Fatalf("share session = %d %s", r.Code, r.Body)
	}
	if r := do(h, "GET", "/api/v1/docs/"+d.ID, bt, ""); r.Code != http.StatusOK {
		t.Fatalf("a person the session is shared with cannot read: %d", r.Code)
	}
	if r := do(h, "PUT", "/api/v1/docs/"+d.ID, bt, `{"content":"bob's edit"}`); r.Code != http.StatusOK {
		t.Fatalf("shared person cannot edit: %d %s", r.Code, r.Body)
	}
	if r := do(h, "POST", "/api/v1/docs/"+d.ID+"/share", bt, `{"on":true}`); r.Code != http.StatusNotFound {
		t.Fatalf("a shared person made a link: %d", r.Code)
	}
	if r := do(h, "DELETE", "/api/v1/docs/"+d.ID, bt, ""); r.Code != http.StatusNotFound {
		t.Fatalf("a shared person deleted the doc: %d", r.Code)
	}
	// Alice turns the link on; Bob's reads must not show it.
	if r := do(h, "POST", "/api/v1/docs/"+d.ID+"/share", at, `{"on":true}`); r.Code != http.StatusOK {
		t.Fatalf("owner share = %d", r.Code)
	}
	var bobView struct {
		Shared     bool
		ShareToken string
	}
	docJSON(t, do(h, "GET", "/api/v1/docs/"+d.ID, bt, "").Body.String(), &bobView)
	if !bobView.Shared || bobView.ShareToken != "" {
		t.Fatalf("shared person sees %+v (shared yes, link no)", bobView)
	}
	var list struct{ Items []struct{ ShareToken string } }
	docJSON(t, do(h, "GET", "/api/v1/sessions/"+sid+"/docs", bt, "").Body.String(), &list)
	if len(list.Items) != 1 || list.Items[0].ShareToken != "" {
		t.Fatalf("a list leaks the link: %+v", list.Items)
	}
	// His edit is a version by a person, kept.
	var vs struct{ Items []struct{ Version int } }
	docJSON(t, do(h, "GET", "/api/v1/docs/"+d.ID+"/versions", at, "").Body.String(), &vs)
	if len(vs.Items) != 2 {
		t.Fatalf("%d versions after one edit", len(vs.Items))
	}
}

func TestDocShareLinkOpensForAnySignedInPersonUntilSwitchedOff(t *testing.T) {
	srv, h := newTestServer(t)
	alice, _, at, bt := twoPeople(t, srv)
	sid := aliceSession(t, srv, alice)
	var d struct{ ID string }
	docJSON(t, do(h, "POST", "/api/v1/sessions/"+sid+"/docs", at, `{"title":"Shared","content":"body"}`).Body.String(), &d)

	var on struct{ ShareToken string }
	docJSON(t, do(h, "POST", "/api/v1/docs/"+d.ID+"/share", at, `{"on":true}`).Body.String(), &on)
	if len(on.ShareToken) < 32 {
		t.Fatalf("token %q", on.ShareToken)
	}
	link := "/api/v1/shared-docs/" + on.ShareToken
	// Bob has no access to the session, but the link opens, read only, with no owner and no token in it.
	res := do(h, "GET", link, bt, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "body") {
		t.Fatalf("link = %d %s", res.Code, res.Body)
	}
	if strings.Contains(res.Body.String(), on.ShareToken) || strings.Contains(res.Body.String(), alice.ID) {
		t.Fatalf("the link's own page leaks the token or the owner: %s", res.Body)
	}
	// Not signed in: refused.
	if r := do(h, "GET", link, "", ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("link without sign-in = %d", r.Code)
	}
	// The link gives no way to change anything.
	if r := do(h, "PUT", "/api/v1/docs/"+on.ShareToken, bt, `{"content":"x"}`); r.Code != http.StatusNotFound {
		t.Fatalf("a token worked as a doc id: %d", r.Code)
	}
	// Off: the same link now 404s.
	do(h, "POST", "/api/v1/docs/"+d.ID+"/share", at, `{"on":false}`)
	if r := do(h, "GET", link, bt, ""); r.Code != http.StatusNotFound {
		t.Fatalf("a switched-off link still opens: %d", r.Code)
	}
}

func TestDocValidationAndRestore(t *testing.T) {
	srv, h := newTestServer(t)
	alice, _, at, _ := twoPeople(t, srv)
	sid := aliceSession(t, srv, alice)
	if r := do(h, "POST", "/api/v1/sessions/"+sid+"/docs", at, `{"title":"","content":"x"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("empty title = %d", r.Code)
	}
	big := `{"title":"x","content":"` + strings.Repeat("a", 210*1024) + `"}`
	if r := do(h, "POST", "/api/v1/sessions/"+sid+"/docs", at, big); r.Code != http.StatusBadRequest {
		t.Fatalf("oversize = %d", r.Code)
	}
	var d struct{ ID string }
	docJSON(t, do(h, "POST", "/api/v1/sessions/"+sid+"/docs", at, `{"title":"T","content":"one"}`).Body.String(), &d)
	do(h, "PUT", "/api/v1/docs/"+d.ID, at, `{"content":"two"}`)
	if r := do(h, "POST", "/api/v1/docs/"+d.ID+"/versions/abc/restore", at, "{}"); r.Code != http.StatusBadRequest {
		t.Fatalf("bad version = %d", r.Code)
	}
	if r := do(h, "POST", "/api/v1/docs/"+d.ID+"/versions/9/restore", at, "{}"); r.Code != http.StatusNotFound {
		t.Fatalf("missing version = %d", r.Code)
	}
	var got struct {
		Version int
		Content string
	}
	docJSON(t, do(h, "POST", "/api/v1/docs/"+d.ID+"/versions/1/restore", at, "{}").Body.String(), &got)
	if got.Version != 3 || got.Content != "one" {
		t.Fatalf("restore: %+v", got)
	}
	if r := do(h, "DELETE", "/api/v1/docs/"+d.ID, at, ""); r.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", r.Code)
	}
	if r := do(h, "GET", "/api/v1/docs/"+d.ID, at, ""); r.Code != http.StatusNotFound {
		t.Fatalf("deleted doc = %d", r.Code)
	}
}

// An agent (a read-only MCP client) can write a doc, change its own doc, read it back and list docs, and nothing
// else that changes things: the OwnWork exception must not open the inbox.
func TestAgentCanWriteDocsButNothingElse(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_, tok, _ := srv.Store.AddMCPClient(ctx, "agents", "read", false)
	call := func(name, args string) (string, bool) {
		_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
		return resultText(out)
	}
	// Listed to a read-only client: the doc tools yes, the other change tools no.
	_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	names := map[string]bool{}
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		names[x.(map[string]any)["name"].(string)] = true
	}
	if !names["doc_save"] || !names["doc_list"] || !names["doc_read"] || names["inbox_done"] || names["inbox_reply"] {
		t.Fatalf("tools offered to a read-only agent: %v", names)
	}
	if text, isErr := call("inbox_done", `{"ids":["gmail-thread-t9"]}`); !isErr || !strings.Contains(text, "may not use") {
		t.Fatalf("a read-only agent changed the inbox: %q", text)
	}

	text, isErr := call("doc_save", `{"title":"Runbook","content":"# steps","session_id":"session_x"}`)
	if isErr || !strings.Contains(text, "Saved") {
		t.Fatalf("doc_save: %q %v", text, isErr)
	}
	list, _ := srv.Store.Docs(ctx, "session_x", "")
	if len(list) != 1 || list[0].By != "agent" || list[0].SessionID != "session_x" {
		t.Fatalf("stored: %+v", list)
	}
	id := list[0].ID
	// Same doc again with new text: a new version, still one doc.
	call("doc_save", `{"title":"Runbook","content":"# steps v2","doc_id":"`+id+`","note":"added step"}`)
	if l, _ := srv.Store.Docs(ctx, "", ""); len(l) != 1 || l[0].Version != 2 {
		t.Fatalf("an update made a second doc or no version: %+v", l)
	}
	if text, _ := call("doc_read", `{"doc_id":"`+id+`"}`); text != "# steps v2" {
		t.Fatalf("doc_read: %q", text)
	}
	if text, _ := call("doc_list", `{}`); text != "1 doc(s)" {
		t.Fatalf("doc_list: %q", text)
	}
	// A hostile session id cannot become a path or a different session.
	call("doc_save", `{"title":"x","content":"y","session_id":"../../etc"}`)
	for _, d := range func() []store.Doc { l, _ := srv.Store.Docs(ctx, "", "x"); return l }() {
		if strings.Contains(d.SessionID, "..") {
			t.Fatalf("unsafe session id kept: %q", d.SessionID)
		}
	}
	if text, isErr := call("doc_save", `{"title":"","content":"y"}`); !isErr {
		t.Fatalf("an empty title was accepted: %q", text)
	}
}

// A client allowed only up to nothing still gets nothing, and the exception is only for Change tools marked
// OwnWork, never Send.
func TestOwnWorkExceptionIsNarrow(t *testing.T) {
	read := mcp.Client{MaxRisk: mcp.Read}
	if mcp.Allowed(read, &mcp.Tool{Risk: mcp.Change}) {
		t.Fatal("a read client may use a plain change tool")
	}
	if !mcp.Allowed(read, &mcp.Tool{Risk: mcp.Change, OwnWork: true}) {
		t.Fatal("a read client may not write its own doc")
	}
	if mcp.Allowed(read, &mcp.Tool{Risk: mcp.Send, OwnWork: true}) {
		t.Fatal("OwnWork opened a send tool")
	}
	if mcp.Allowed(mcp.Client{MaxRisk: "off"}, &mcp.Tool{Risk: mcp.Change, OwnWork: true}) {
		t.Fatal("a switched-off client got a tool")
	}
}

// A client with an unknown or empty ceiling is allowed nothing at all: not even a read tool, not even OwnWork.
func TestUnknownCeilingAllowsNothing(t *testing.T) {
	for _, ceiling := range []mcp.Risk{"off", "", "admin"} {
		c := mcp.Client{MaxRisk: ceiling}
		for _, tool := range []*mcp.Tool{{Risk: mcp.Read}, {Risk: mcp.Change, OwnWork: true}, {Risk: mcp.Change}} {
			if mcp.Allowed(c, tool) {
				t.Errorf("ceiling %q allowed a %s tool (ownwork=%v)", ceiling, tool.Risk, tool.OwnWork)
			}
		}
	}
}

// Filing a doc: the owner can put it in a session they can see, and nowhere else.
func TestDocCanBeFiledUnderASessionYouCanSee(t *testing.T) {
	srv, h := newTestServer(t)
	alice, bob, at, bt := twoPeople(t, srv)
	sid := aliceSession(t, srv, alice)
	ctx := context.Background()
	// An agent's doc with no session: unfiled, owned by Alice.
	loose, err := srv.Store.SaveDoc(ctx, store.Doc{Title: "Loose", Content: "x", Owner: alice.ID, By: store.DocByAgent}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Bob is not the owner and cannot see it.
	if r := do(h, "PUT", "/api/v1/docs/"+loose.ID+"/session", bt, `{"sessionId":"`+sid+`"}`); r.Code != http.StatusNotFound {
		t.Fatalf("a stranger filed someone else's doc: %d", r.Code)
	}
	// Alice cannot file it into a session she cannot see (Bob's).
	bobSess := "session_bob"
	srv.claude().Adopt(bobSess, "/tmp", time.Now(), false)
	_ = srv.Store.SetSessionOwner(ctx, "local", bobSess, bob.ID, "")
	if r := do(h, "PUT", "/api/v1/docs/"+loose.ID+"/session", at, `{"sessionId":"`+bobSess+`"}`); r.Code != http.StatusNotFound {
		t.Fatalf("filed into a session she cannot see: %d", r.Code)
	}
	if got, _ := srv.Store.Doc(ctx, loose.ID); got.SessionID != "" {
		t.Fatalf("a refused move still moved it: %q", got.SessionID)
	}
	// Into her own session: works, and it now shows in that session's list.
	if r := do(h, "PUT", "/api/v1/docs/"+loose.ID+"/session", at, `{"sessionId":"`+sid+`"}`); r.Code != http.StatusOK {
		t.Fatalf("owner filing = %d %s", r.Code, r.Body)
	}
	var list struct{ Items []struct{ ID string } }
	docJSON(t, do(h, "GET", "/api/v1/sessions/"+sid+"/docs", at, "").Body.String(), &list)
	if len(list.Items) != 1 || list.Items[0].ID != loose.ID {
		t.Fatalf("not in the session's list: %+v", list.Items)
	}
	// And back out to unfiled.
	do(h, "PUT", "/api/v1/docs/"+loose.ID+"/session", at, `{"sessionId":""}`)
	if got, _ := srv.Store.Doc(ctx, loose.ID); got.SessionID != "" {
		t.Fatal("could not unfile")
	}
	if r := do(h, "PUT", "/api/v1/docs/nope/session", at, `{"sessionId":""}`); r.Code != http.StatusNotFound {
		t.Fatalf("unknown doc = %d", r.Code)
	}
}

// Somebody the session is shared with can read and edit its docs but cannot move them: filing is the owner's.
func TestSharedPersonCannotFileADoc(t *testing.T) {
	srv, h := newTestServer(t)
	alice, bob, at, bt := twoPeople(t, srv)
	sid := aliceSession(t, srv, alice)
	ctx := context.Background()
	d, _ := srv.Store.SaveDoc(ctx, store.Doc{SessionID: sid, Title: "Plan", Content: "x", Owner: alice.ID}, "")
	if r := do(h, "POST", "/api/v1/sessions/"+sid+"/shares", at, `{"subjectKind":"user","subjectId":"`+bob.ID+`"}`); r.Code >= 300 {
		t.Fatalf("share = %d", r.Code)
	}
	// Bob has his own session he could try to pull it into.
	bobSess := "session_bob2"
	srv.claude().Adopt(bobSess, "/tmp", time.Now(), false)
	_ = srv.Store.SetSessionOwner(ctx, "local", bobSess, bob.ID, "")
	if r := do(h, "GET", "/api/v1/docs/"+d.ID, bt, ""); r.Code != http.StatusOK {
		t.Fatalf("setup: shared person cannot read: %d", r.Code)
	}
	if r := do(h, "PUT", "/api/v1/docs/"+d.ID+"/session", bt, `{"sessionId":"`+bobSess+`"}`); r.Code != http.StatusNotFound {
		t.Fatalf("a shared person moved the doc: %d", r.Code)
	}
	if got, _ := srv.Store.Doc(ctx, d.ID); got.SessionID != sid {
		t.Fatalf("doc moved to %q", got.SessionID)
	}
}

// Every MCP client (jcode included) is told about docs when it connects, and that a missing session id is fine.
func TestInitializeTellsAgentsAboutDocs(t *testing.T) {
	srv, h := mcpTestServer(t)
	_, tok, _ := srv.Store.AddMCPClient(context.Background(), "agents", "read", false)
	_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	text, _ := out["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{"doc_save", "doc_id", "leave session_id out", "Ordinary answers stay in the chat"} {
		if !strings.Contains(text, want) {
			t.Fatalf("instructions lack %q: %s", want, text)
		}
	}
	if !strings.Contains(text, "approval_status") {
		t.Fatal("the earlier guidance on approvals was lost")
	}
}
