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

func TestKnowledgeSearchAndQuestions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DISPATCH_KNOWLEDGE_DIR", dir)
	_ = os.WriteFile(filepath.Join(dir, "DR policy.md"), []byte("# Disaster recovery\n\nRecovery time objective (RTO): 4 hours for the verification platform.\nRecovery point objective (RPO): 15 minutes, from continuous replication.\n\n# Backups\n\nNightly snapshots kept 35 days."), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "Leave policy.txt"), []byte("Employees get 24 days of paid leave a year."), 0o600)
	knowledge = &knowledgeIndex{}
	hits := knowledge.Search("What are your RTO and RPO?", 3)
	if len(hits) == 0 || hits[0].Title != "DR policy" || !strings.Contains(hits[0].Text, "15 minutes") {
		t.Fatalf("search: %+v", hits)
	}
	if got := knowledge.Search("how many leave days", 3); len(got) == 0 || got[0].Title != "Leave policy" {
		t.Fatalf("leave: %+v", got)
	}
	for q, want := range map[string]bool{
		"What are your RTO and RPO":         true,
		"Send them our DR policy by Friday": false,
		"can you share the SOC 2 report":    true,
		"Our RTO is four hours":             false,
		"ok":                                false,
		"Is your data encrypted at rest?":   true,
		"thanks everyone see you next week": false,
	} {
		if LooksLikeQuestion(q) != want {
			t.Errorf("LooksLikeQuestion(%q) = %v", q, !want)
		}
	}
	if _, files, passages := knowledge.Stats(); files != 2 || passages < 2 {
		t.Fatalf("stats: %d %d", files, passages)
	}
}

func TestMeetingSuggestAnswersFromDocs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DISPATCH_KNOWLEDGE_DIR", dir)
	_ = os.WriteFile(filepath.Join(dir, "DR policy.md"), []byte("RTO: 4 hours. RPO: 15 minutes, for the verification platform."), 0o600)
	knowledge = &knowledgeIndex{}
	_, h := mcpTestServer(t)
	var prompt string
	old := runAssistant
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: `{"answer":"RTO is 4 hours and RPO is 15 minutes for the verification platform.","sources":[1],"confident":true}`}, nil
	}
	defer func() { runAssistant = old }()
	_, body := call(t, h, http.MethodPost, "/api/v1/meetings", `{"template":"client"}`)
	var m struct{ ID string }
	_ = json.Unmarshal([]byte(body), &m)
	call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/lines", `{"lines":[{"who":"Them","text":"Thanks for joining"},{"who":"Them","text":"What are your RTO and RPO"},{"who":"Me","text":"Let me check"}]}`)
	code, body := call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/suggest", "")
	if code != 200 {
		t.Fatalf("suggest: %d %s", code, body)
	}
	var out struct {
		Question, Answer string
		Found            bool
		Sources          []copilotSource
	}
	_ = json.Unmarshal([]byte(body), &out)
	if out.Question != "What are your RTO and RPO" || !out.Found || !strings.Contains(out.Answer, "15 minutes") || len(out.Sources) != 1 || out.Sources[0].Title != "DR policy" {
		t.Fatalf("answer: %s", body)
	}
	if !strings.Contains(prompt, "RPO: 15 minutes") || !strings.Contains(prompt, "Never invent") {
		t.Fatalf("prompt: %s", prompt)
	}
	// Not confident: no answer shown.
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		return assistantRun{Text: `{"answer":"maybe 2 hours","sources":[],"confident":false}`}, nil
	}
	_, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/suggest", `{"question":"What is the RTO for the mobile app?"}`)
	if !strings.Contains(body, `"found":false`) || strings.Contains(body, "maybe 2 hours") {
		t.Fatalf("unsure answer shown: %s", body)
	}
	// Nothing known about it: the AI is not even asked.
	prompt = ""
	_, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/suggest", `{"question":"What colour is the office carpet?"}`)
	if prompt != "" || !strings.Contains(body, `"found":false`) {
		t.Fatalf("asked without sources: %s / %s", body, prompt)
	}
}
