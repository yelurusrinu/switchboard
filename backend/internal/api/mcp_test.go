package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A desktop server with an Inbox and one item, as the tools see it.
func mcpTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	handler := srv.Routes(nil)
	_, _, _ = srv.Store.UpsertInboxItems(context.Background(), "gmail", []store.InboxItem{
		{ID: "gmail-thread-t9", Title: "Renewal quote", Sender: "Jane", Summary: "Can you sign by Friday?", ExternalID: "m1", SourceTime: time.Now()},
	}, true)
	return srv, handler
}

func rpc(t *testing.T, h http.Handler, token, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func resultText(out map[string]any) (string, bool) {
	res, _ := out["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return "", false
	}
	first, _ := content[0].(map[string]any)
	isErr, _ := res["isError"].(bool)
	return first["text"].(string), isErr
}

func TestMCPProtocolAndRiskLevels(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()

	// No token: refused.
	if code, _ := rpc(t, h, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}
	// From another machine: refused even with a token.
	_, readTok, _ := srv.Store.AddMCPClient(ctx, "reader", "read", false)
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.RemoteAddr = "10.0.0.5:4000"
	req.Header.Set("Authorization", "Bearer "+readTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("remote: %d", rec.Code)
	}

	code, out := rpc(t, h, readTok, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if code != 200 || out["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize: %d %v", code, out)
	}
	// A notification gets no body.
	if code, _ := rpc(t, h, readTok, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Fatalf("notification: %d", code)
	}

	// A read-only client sees only read tools.
	_, out = rpc(t, h, readTok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := out["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, x := range tools {
		names[x.(map[string]any)["name"].(string)] = true
	}
	if !names["inbox_list"] || names["inbox_done"] || names["inbox_reply"] {
		t.Fatalf("read client tools: %v", names)
	}

	// Reading works and returns the item, without its body.
	_, out = rpc(t, h, readTok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"inbox_list","arguments":{}}}`)
	if text, isErr := resultText(out); isErr || text != "1 item(s)" {
		t.Fatalf("inbox_list: %q %v", text, out)
	}
	// Calling above its level is refused, and nothing changes.
	_, out = rpc(t, h, readTok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"inbox_done","arguments":{"ids":["gmail-thread-t9"]}}}`)
	if text, isErr := resultText(out); !isErr || !strings.Contains(text, "may not use") {
		t.Fatalf("denied: %q", text)
	}
	if it, _ := srv.Store.InboxItem(ctx, "gmail-thread-t9"); it.Status != store.InboxPending {
		t.Fatalf("a denied call changed the item: %s", it.Status)
	}

	// A change client can mark done, through the same route as the button.
	_, changeTok, _ := srv.Store.AddMCPClient(ctx, "changer", "change", false)
	_, out = rpc(t, h, changeTok, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"inbox_done","arguments":{"ids":"gmail-thread-t9"}}}`)
	if text, isErr := resultText(out); isErr || text != "Marked 1 done" {
		t.Fatalf("inbox_done: %q", text)
	}
	if it, _ := srv.Store.InboxItem(ctx, "gmail-thread-t9"); it.Status != store.InboxDone {
		t.Fatalf("not done: %s", it.Status)
	}
	// Bad input is a tool error, not a crash.
	_, out = rpc(t, h, changeTok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"inbox_snooze","arguments":{"ids":["gmail-thread-t9"],"until":"yesterday"}}}`)
	if _, isErr := resultText(out); !isErr {
		t.Fatal("bad time accepted")
	}

	// A revoked token stops working.
	cl, _ := srv.Store.MCPClientByToken(ctx, changeTok)
	_ = srv.Store.RevokeMCPClient(ctx, cl.ID)
	if code, _ := rpc(t, h, changeTok, `{"jsonrpc":"2.0","id":7,"method":"ping"}`); code != http.StatusUnauthorized {
		t.Fatalf("revoked: %d", code)
	}

	// The activity log names the tool, never the arguments.
	log, _ := srv.Store.MCPActivityLog(ctx, 20)
	if len(log) == 0 {
		t.Fatal("no activity recorded")
	}
	raw, _ := json.Marshal(log)
	if strings.Contains(string(raw), "gmail-thread-t9") || strings.Contains(string(raw), "yesterday") {
		t.Fatalf("activity holds arguments: %s", raw)
	}
}

// A send from an outside client is held until the person decides, and its
// text is dropped once decided.
func TestMCPSendIsHeldForApproval(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_, tok, _ := srv.Store.AddMCPClient(ctx, "agent", "send", false)

	done := make(chan map[string]any, 1)
	go func() {
		_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tasks_add","arguments":{"title":"x"}}}`)
		_ = out
		// session_send needs a session; use slack_message, which fails at
		// send time (no Slack connected) only after approval.
		_, out = rpc(t, h, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"slack_message","arguments":{"to":"priya@acme.com","text":"Secret plan"}}}`)
		done <- out
	}()

	var pending store.MCPApproval
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list, _ := srv.Store.MCPApprovals(ctx, 10)
		if len(list) > 0 && list[0].Status == "pending" {
			pending = list[0]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pending.ID == "" || pending.Tool != "slack_message" || !strings.Contains(pending.Summary, "priya@acme.com") {
		t.Fatalf("not held: %+v", pending)
	}
	// Nothing was sent while waiting; decline it.
	res := do(h, "POST", "/api/v1/mcp/approvals/"+pending.ID, "", `{"decision":"decline"}`)
	if res.Code != 200 {
		t.Fatalf("decline: %d %s", res.Code, res.Body.String())
	}
	out := <-done
	if text, isErr := resultText(out); !isErr || !strings.Contains(text, "declined") {
		t.Fatalf("client told: %q", text)
	}
	// Deciding twice is refused; the message text is gone from the store.
	if res := do(h, "POST", "/api/v1/mcp/approvals/"+pending.ID, "", `{"decision":"approve"}`); res.Code != http.StatusConflict {
		t.Fatalf("second decision: %d", res.Code)
	}
	a, _ := srv.Store.MCPApproval(ctx, pending.ID)
	if a.Args != "" {
		t.Fatalf("arguments kept after decision: %q", a.Args)
	}
}

// The in-app assistant runs tools through /api/v1/tools; its card is the yes.
func TestAssistantRunsToolsThroughTheRegistry(t *testing.T) {
	srv, h := mcpTestServer(t)
	res := do(h, "GET", "/api/v1/tools", "", "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"inbox_reply"`) || !strings.Contains(res.Body.String(), `"risk":"send"`) {
		t.Fatalf("tools: %d %s", res.Code, res.Body.String())
	}
	res = do(h, "POST", "/api/v1/tools/inbox_snooze", "", `{"args":{"ids":["gmail-thread-t9"],"until":"`+time.Now().Add(2*time.Hour).UTC().Format(time.RFC3339)+`"}}`)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "Snoozed 1") {
		t.Fatalf("snooze: %d %s", res.Code, res.Body.String())
	}
	if it, _ := srv.Store.InboxItem(context.Background(), "gmail-thread-t9"); it.Status != store.InboxSnoozed {
		t.Fatalf("not snoozed: %s", it.Status)
	}
	// A send the assistant runs is recorded as an approval, decided at once.
	res = do(h, "POST", "/api/v1/tools/slack_message", "", `{"args":{"to":"x@y.z","text":"hi"}}`)
	list, _ := srv.Store.MCPApprovals(context.Background(), 5)
	if len(list) != 1 || list[0].Status == "pending" {
		t.Fatalf("assistant send not recorded as decided: %+v (%d %s)", list, res.Code, res.Body.String())
	}
	// Turning the assistant down to read-only stops changes.
	c, _ := srv.Store.MCPClientByName(context.Background(), assistantClientName)
	_ = srv.Store.SetMCPClientRisk(context.Background(), c.ID, "read")
	if res := do(h, "POST", "/api/v1/tools/inbox_done", "", `{"args":{"ids":["gmail-thread-t9"]}}`); res.Code != http.StatusForbidden {
		t.Fatalf("read-only assistant changed something: %d", res.Code)
	}
}
