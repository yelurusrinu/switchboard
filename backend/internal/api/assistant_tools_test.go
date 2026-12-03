package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// The pet looks things up anywhere (read tools, its own read-only client)
// and can propose any change or send from any page ("tool.<name>"), which
// only the person's approval runs.
func TestPetKnowsEverythingButOnlyReads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv, handler := newTestServer(t)
	srv.LocalTrust = true
	handler = srv.Routes(nil)
	sec := inbox.NewMemorySecrets()
	if err := srv.EnableAssistantMCP(context.Background(), sec, "127.0.0.1:7788"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { assistantMCP.on, assistantMCP.allow = false, nil })

	// Its own client, read-only.
	c, err := srv.Store.MCPClientByName(context.Background(), petClientName)
	if err != nil || c.MaxRisk != "read" {
		t.Fatalf("client: %+v %v", c, err)
	}
	// The folder's .mcp.json, private, pointing at this app's /mcp.
	cfgPath := filepath.Join(AssistantDir(), ".mcp.json")
	st, err := os.Stat(cfgPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config: %v %v", st, err)
	}
	raw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "http://127.0.0.1:7788/mcp") || !strings.Contains(string(raw), "dmcp_") {
		t.Fatalf("config body: %s", raw)
	}

	// The run: memory and only READ tools.
	args := strings.Join(assistantToolArgs(context.Background()), " ")
	for _, want := range []string{"mcp__dispatch__inbox_search", "mcp__dispatch__sessions_list", "--mcp-tools eager"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q", want)
		}
	}
	for _, never := range []string{"slack_message", "inbox_reply", "session_send", "inbox_done"} {
		if strings.Contains(args, "mcp__dispatch__"+never) {
			t.Errorf("a non-read tool is callable: %s", never)
		}
	}

	// A question from the Sessions page: the prompt has the tools note and
	// the send tools as actions; a slack_message proposal comes back.
	var prompt string
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: `{"reply":"Here is a draft.","actions":[{"type":"tool.slack_message","params":{"to":"priya@acme.com","text":"On it"},"label":"Slack Priya"},{"type":"tool.rm_rf","params":{}}]}`}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	token := adminToken(t, srv)
	body := `{"question":"send Priya a slack saying on it","page":"Home and the session list","context":{},"actions":[{"type":"session.open","description":"Open a session","params":{"id":"session id"}}]}`
	res := do(handler, "POST", "/api/v1/assistant", token, body)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	for _, want := range []string{"READ tools (mcp__dispatch__*)", "- tool.slack_message:", "- tool.inbox_done:", "- session.open: Open a session"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(prompt, "- tool.inbox_search:") {
		t.Error("read tools should be called, not proposed")
	}
	var out assistantReply
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	// Known tool kept; an invented one dropped.
	if len(out.Actions) != 1 || out.Actions[0].Type != "tool.slack_message" {
		t.Fatalf("actions: %+v", out.Actions)
	}
}

// Turned off (the pet's client revoked in AI access): no tools, no note.
func TestPetWithoutToolsWhenRevoked(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	srv.Routes(nil)
	sec := inbox.NewMemorySecrets()
	_ = srv.EnableAssistantMCP(context.Background(), sec, "127.0.0.1:7788")
	c, _ := srv.Store.MCPClientByName(context.Background(), petClientName)
	if err := srv.Store.RevokeMCPClient(context.Background(), c.ID); err != nil {
		t.Fatal(err)
	}
	_ = srv.EnableAssistantMCP(context.Background(), sec, "127.0.0.1:7788")
	t.Cleanup(func() { assistantMCP.on, assistantMCP.allow = false, nil })
	if assistantHasReadTools() || strings.Contains(strings.Join(assistantToolArgs(context.Background()), " "), "mcp__") {
		t.Fatal("tools still on after revoking")
	}
	if strings.Contains(buildAssistantPrompt(assistantRequest{Question: "x"}), "READ tools") {
		t.Fatal("prompt still says it has tools")
	}
}
