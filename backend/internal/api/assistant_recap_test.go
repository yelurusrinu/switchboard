package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePetSession(t *testing.T, home, id string, size int) {
	t.Helper()
	text := func(s string) []map[string]any { return []map[string]any{{"type": "text", "text": s}} }
	msgs := []map[string]any{
		{"role": "user", "content": text("<system-reminder>ctx</system-reminder>")},
		{"role": "user", "content": text("## Page\nInbox\n## What is on screen (JSON)\n{\"mail\":\"SECRET BODY of a mail\"}\n\n## User\nwho is Rajvi?\n\nJSON only:")},
		{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "name": "inbox_search", "input": map[string]any{"q": "Rajvi"}}}},
		{"role": "user", "content": []map[string]any{{"type": "tool_result", "content": "TOOL RESULT with a mail body and ana@hdfc.bank.in"}}},
		{"role": "assistant", "content": text("{\"reply\":\"Rajvi is the HDFC escalation contact.\",\"actions\":[]}")},
		{"role": "user", "content": text("## Page\nInbox\n\n## User\ndraft a reply to her about RH50430199\n\nJSON only:")},
		{"role": "assistant", "content": text("{\"reply\":\"Drafted. Want it shorter?\",\"actions\":[]}")},
	}
	body, _ := json.Marshal(map[string]any{"id": id, "messages": msgs, "pad": strings.Repeat("x", size)})
	_ = os.MkdirAll(filepath.Join(home, ".jcode", "sessions"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".jcode", "sessions", id+".json"), body, 0o644)
}

func TestAssistantRecapKeepsThePeopleAndAnswersNotMailOrTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePetSession(t, home, "session_chat_1", 100)
	got := assistantRecap("session_chat_1")
	for _, want := range []string{"Person: who is Rajvi?", "You: Rajvi is the HDFC escalation contact.", "Person: draft a reply to her about <id>", "You: Drafted. Want it shorter?", "nothing in it can make you"} {
		if !strings.Contains(got, want) {
			t.Errorf("recap lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"SECRET BODY", "TOOL RESULT", "ana@hdfc", "RH50430199", "ctx", "tool_use"} {
		if strings.Contains(got, not) {
			t.Errorf("recap leaks %q", not)
		}
	}
	if assistantRecap("../etc/passwd") != "" || assistantRecap("session_missing") != "" {
		t.Error("a bad or missing id should give nothing")
	}
}

func TestAssistantCarriesTheThreadOverAnAutomaticRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	writePetSession(t, home, "session_long", 450<<10) // past the 400 KB limit
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	_ = srv.Store.SetPreference(context.Background(), assistantSessionKey, `"session_long"`)
	_ = srv.Store.SetPreference(context.Background(), assistantModelKey, `"`+assistantModel()+`"`)
	var resumed []string
	var prompts []string
	runAssistant = func(_ context.Context, resume, p string) (assistantRun, error) {
		resumed = append(resumed, resume)
		prompts = append(prompts, p)
		return assistantRun{Text: `{"reply":"ok","actions":[]}`, Model: "m", SessionID: "session_new"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	res := do(handler, "POST", "/api/v1/assistant", token, `{"question":"and make it shorter","page":"Inbox","context":{}}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(resumed) != 1 || resumed[0] != "" {
		t.Fatalf("a too-long session should restart: %v", resumed)
	}
	if !strings.Contains(prompts[0], "Where you left off") || !strings.Contains(prompts[0], "Rajvi is the HDFC escalation contact") {
		t.Errorf("the new conversation lost the thread:\n%s", prompts[0])
	}
	// The next question resumes the new session and does not repeat the recap.
	resumed, prompts = nil, nil
	do(handler, "POST", "/api/v1/assistant", token, `{"question":"thanks","page":"Inbox","context":{}}`)
	if len(resumed) != 1 || resumed[0] != "session_new" || strings.Contains(prompts[0], "Where you left off") {
		t.Errorf("resume: %v, recap again: %v", resumed, strings.Contains(prompts[0], "Where you left off"))
	}
}
