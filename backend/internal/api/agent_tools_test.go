package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// An agent's own ceiling is read. Leaving a DRAFT in the person's mailbox reaches no one, so a read-only agent may do
// it (it used to be refused unless jcode had its own Gmail sign-in), but anything that sends stays out of reach.
func TestReadOnlyAgentCanLeaveDraftsButNotSend(t *testing.T) {
	srv, h := mcpTestServer(t)
	_, tok, _ := srv.Store.AddMCPClient(context.Background(), "agents", "read", false)
	_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	names := map[string]bool{}
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		names[x.(map[string]any)["name"].(string)] = true
	}
	for _, must := range []string{"inbox_reply_draft", "mail_draft", "routines_list"} {
		if !names[must] {
			t.Errorf("a read-only agent is not offered %s: %v", must, names)
		}
	}
	for _, never := range []string{"inbox_reply", "mail_send", "inbox_forward", "slack_message", "session_send", "routine_save", "inbox_done"} {
		if names[never] {
			t.Errorf("a read-only agent is offered %s", never)
		}
	}
}

// The pet (and a person at Change) can make a routine through the same route the form uses, so it is checked the same.
func TestRoutineSaveToolMakesARoutineLikeTheForm(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_, tok, _ := srv.Store.AddMCPClient(ctx, "pet", "change", false)
	call := func(name, args string) (string, bool) {
		_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
		return resultText(out)
	}
	if text, isErr := call("routine_save", `{"match":"from:bank@hdfc.bank.in","action":"done"}`); isErr || !strings.Contains(text, "Saved") {
		t.Fatalf("a filter-only routine: %q %v", text, isErr)
	}
	rs, _ := srv.Store.Routines(ctx)
	if len(rs) != 1 || rs[0].Match != "from:bank@hdfc.bank.in" || rs[0].Action != store.RoutineDone || !rs[0].Enabled {
		t.Fatalf("stored: %+v", rs)
	}
	if text, isErr := call("routine_save", `{"description":"a statement arrives","action":"snooze","snooze_hours":48}`); isErr {
		t.Fatalf("snooze: %q", text)
	}
	if text, isErr := call("routine_save", `{"description":"invoices","action":"agent"}`); !isErr || !strings.Contains(strings.ToLower(text), "agent") {
		t.Fatalf("an agent routine with no agent was accepted: %q", text)
	}
	if text, isErr := call("routine_save", `{"action":"done"}`); !isErr {
		t.Fatalf("a routine for nothing was accepted: %q", text)
	}
	if text, isErr := call("routine_save", `{"match":"from:","action":"done"}`); !isErr {
		t.Fatalf("an unreadable filter was accepted: %q", text)
	}
	// Changing it keeps one routine.
	id := rs[0].ID
	call("routine_save", `{"id":"`+id+`","match":"from:bank@hdfc.bank.in","action":"ignore"}`)
	if l, _ := srv.Store.Routines(ctx); len(l) != 2 {
		t.Fatalf("a change made a new routine: %d", len(l))
	}
	if text, _ := call("routines_list", `{}`); !strings.Contains(text, "2 routine") {
		t.Fatalf("routines_list: %q", text)
	}
}

func TestRoutineSaveIsOfferedToThePetAsAnAction(t *testing.T) {
	srv, _ := mcpTestServer(t)
	found := false
	for _, a := range srv.toolActions() {
		if a.Type == "tool.routine_save" {
			found = true
		}
	}
	if !found {
		t.Fatal("the pet cannot propose a routine")
	}
	if !strings.Contains(assistantSystem, "tool.routine_save") {
		t.Fatal("the pet is not told it can")
	}
	if tool, ok := srv.tools.Get("routine_save"); !ok || tool.Risk != mcp.Change || tool.OwnWork {
		t.Fatal("routine_save must be a plain Change tool: a routine acts on later mail")
	}
}

// Dispatch is added to jcode's own MCP servers on any Mac, beside what is there, and never over a choice the person made.
func TestDispatchIsRegisteredWithJcodeWithoutDisturbingTheRest(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".jcode", "mcp.json")
	if err := addJcodeMCPServer(p, "/Applications/Dispatch.app/Contents/MacOS/equal-work-manager"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), `"--agent"`) || strings.Contains(string(raw), "dmcp_") {
		t.Fatalf("entry wrong or holds a secret: %s", raw)
	}
	// Existing servers and an existing dispatch entry stay.
	custom := `{"servers":{"other":{"command":"x"},"dispatch":{"command":"mine"}}}`
	_ = os.WriteFile(p, []byte(custom), 0o600)
	if err := addJcodeMCPServer(p, "/new/path"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(p); string(after) != custom {
		t.Fatalf("the person's entry was changed: %s", after)
	}
	// Another server is kept when dispatch is added.
	_ = os.WriteFile(p, []byte(`{"servers":{"other":{"command":"x"}}}`), 0o600)
	_ = addJcodeMCPServer(p, "/new/path")
	if after, _ := os.ReadFile(p); !strings.Contains(string(after), `"other"`) || !strings.Contains(string(after), "/new/path") {
		t.Fatalf("%s", after)
	}
	// A file that is not JSON is left alone.
	_ = os.WriteFile(p, []byte(`not json`), 0o600)
	if err := addJcodeMCPServer(p, "/x"); err == nil {
		t.Fatal("a broken file was overwritten")
	}
	if after, _ := os.ReadFile(p); string(after) != "not json" {
		t.Fatalf("%s", after)
	}
}
