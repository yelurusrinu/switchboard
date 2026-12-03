package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAssistantKeepsOnlyAllowedActions(t *testing.T) {
	allowed := []assistantAction{{Type: "inbox.done"}}
	got := parseAssistantReply("```json\n{\"reply\":\"Done 2\",\"actions\":[{\"type\":\"inbox.done\",\"params\":{\"ids\":[\"a\",\"b\"]}},{\"type\":\"shell.run\"}]}\n```", allowed)
	if got.Reply != "Done 2" || len(got.Actions) != 1 || got.Actions[0].Type != "inbox.done" {
		t.Fatalf("parsed: %+v", got)
	}
	plain := parseAssistantReply("I can't do that.", allowed)
	if plain.Reply != "I can't do that." || len(plain.Actions) != 0 {
		t.Fatalf("plain text: %+v", plain)
	}
}

func TestAssistantEndpoint(t *testing.T) {
	var prompt string
	var resumed []string
	runAssistant = func(_ context.Context, resume, p string) (assistantRun, error) {
		prompt = p
		resumed = append(resumed, resume)
		return assistantRun{Text: `{"reply":"Marking 1 done.","actions":[{"type":"inbox.done","params":{"ids":["gmail-thread-a"]},"label":"Mark done"}]}`, Model: "test-model", SessionID: "session_owl_1_abc"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	_ = resumed
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	body := `{"question":"mark all from hdfc.bgv@equal.in done","page":"Inbox","context":{"items":[{"id":"gmail-thread-a","from":"hdfc.bgv@equal.in"}]},"actions":[{"type":"inbox.done","description":"Mark items done","params":{"ids":"list of item ids"}}]}`
	res := do(handler, "POST", "/api/v1/assistant", token, body)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var out assistantReply
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if out.Reply != "Marking 1 done." || len(out.Actions) != 1 || out.Model != "test-model" {
		t.Fatalf("reply: %+v", out)
	}
	for _, want := range []string{"hdfc.bgv@equal.in", "inbox.done: Mark items done", "## User\nmark all from"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	// One conversation: the second question resumes the first's session.
	do(handler, "POST", "/api/v1/assistant", token, body)
	if len(resumed) != 2 || resumed[0] != "" || resumed[1] != "session_owl_1_abc" {
		t.Fatalf("resumed: %q", resumed)
	}
	// Start fresh forgets the session (memories live in jcode, untouched).
	do(handler, "POST", "/api/v1/assistant/reset", token, "")
	do(handler, "POST", "/api/v1/assistant", token, body)
	if resumed[2] != "" {
		t.Fatalf("after reset should start new: %q", resumed)
	}
}

func TestAssistantSessionIsHiddenAndValidated(t *testing.T) {
	if !IsAssistantSession(AssistantDir()) || !IsAssistantSession("/Users/x/.jcode/scratch/work-manager-assistant") || IsAssistantSession("/Users/x/project") || IsAssistantSession("") {
		t.Fatal("IsAssistantSession")
	}
	for _, bad := range []string{"", "../x", "session_a/b", "session_a.json", "session_a b"} {
		if validSessionID(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The model once called a tool that does not exist, and jcode ended the run
// with "Tool '...' is not allowed". The question is asked again, fresh.
func TestAssistantRetriesOnceWhenTheModelCallsAToolItDoesNotHave(t *testing.T) {
	var resumes []string
	runAssistant = func(_ context.Context, resume, _ string) (assistantRun, error) {
		resumes = append(resumes, resume)
		if len(resumes) == 1 {
			return assistantRun{}, errors.New("jcode: Error: Tool 'inbox_search_placeholder' is not allowed")
		}
		return assistantRun{Text: `{"reply":"Found 4 emails.","actions":[]}`, SessionID: "session_owl_1_abc"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	res := do(handler, "POST", "/api/v1/assistant", token, `{"question":"pull all the emails on interoperability","page":"Home","context":{},"actions":[]}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Found 4 emails.") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(resumes) != 2 || resumes[1] != "" {
		t.Fatalf("expected one fresh retry, got %q", resumes)
	}
}

// If it happens twice the person is told plainly, not shown jcode's error.
func TestAssistantSaysPlainlyWhenTheToolSlipHappensTwice(t *testing.T) {
	calls := 0
	runAssistant = func(context.Context, string, string) (assistantRun, error) {
		calls++
		return assistantRun{}, errors.New("jcode: Error: Tool 'inbox_search_placeholder' is not allowed")
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	res := do(handler, "POST", "/api/v1/assistant", token, `{"question":"hello","page":"Home","context":{},"actions":[]}`)
	if res.Code != http.StatusBadGateway || strings.Contains(res.Body.String(), "inbox_search_placeholder") || !strings.Contains(res.Body.String(), "Try asking again") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if calls != 2 {
		t.Fatalf("asked %d times, want 2 (one retry only)", calls)
	}
	// The broken conversation is forgotten, so the next question starts clean.
	if v, _, _ := srv.Store.Preference(context.Background(), assistantSessionKey); strings.Trim(v, `"`) != "" {
		t.Errorf("the failed session was kept: %q", v)
	}
}

// The prompt says outright that action types are not tools (the model once
// tried to call "tool.mail_send" and ended the run).
func TestAssistantPromptSaysActionTypesAreNotTools(t *testing.T) {
	p := buildAssistantPrompt(assistantRequest{Question: "send Priya an email", Page: "Home"})
	for _, want := range []string{"are NOT tools you can call", "never invent one"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}

func TestThePetLivesInTheDispatchHomeAndItsOldFolderIsCopiedNotMoved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	t.Setenv("HOME", home)
	petFolderMoved = sync.Map{}
	old := filepath.Join(home, ".jcode", "assistant", "files")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "kept.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".jcode", "assistant", ".mcp.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := AssistantDir()
	if dir != filepath.Join(home, ".dispatch", "pet") {
		t.Fatalf("AssistantDir = %s", dir)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "files", "kept.txt")); err != nil || string(b) != "hi" {
		t.Fatalf("the attachment did not come along: %v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(old, "kept.txt")); err != nil {
		t.Fatalf("the old folder was emptied: %v", err)
	}
	// Both are the pet's, so its sessions stay out of the session list wherever they were recorded.
	if !IsAssistantSession(dir) || !IsAssistantSession(filepath.Join(home, ".jcode", "assistant")) {
		t.Fatal("the pet's session is not recognised")
	}
	// New work in the new place survives another start.
	if err := os.WriteFile(filepath.Join(dir, "files", "kept.txt"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	petFolderMoved = sync.Map{}
	_ = AssistantDir()
	if b, _ := os.ReadFile(filepath.Join(dir, "files", "kept.txt")); string(b) != "edited" {
		t.Fatal("a restart overwrote the pet's newer file")
	}
}
