package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/**
 * The interview, and the brief it becomes.
 *
 * The model is stubbed in every test here. An interview endpoint that really
 * called one would be a test that costs money, takes fifteen seconds, and fails
 * when the network does — and none of what is worth testing is the model's
 * judgement. What is worth testing is everything around it: that a fenced reply
 * is still parsed, that a malformed question is dropped rather than rendered,
 * that a missing agent degrades to something usable instead of an error, and
 * that a brief never overwrites a document somebody else wrote.
 */

/**
 * stubJcode puts a fake `jcode` on the server, printing the given reply.
 *
 * It mimics the real envelope — `jcode run --json` wraps the model's answer in
 * a `text` field — because that wrapping is part of what the handler parses and
 * a stub that skipped it would test a protocol the binary does not speak.
 */
func stubJcode(t *testing.T, srv *Server, modelText string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "jcode-stub")

	envelope, err := json.Marshal(map[string]any{"text": modelText})
	if err != nil {
		t.Fatal(err)
	}

	script := "#!/bin/sh\ncat <<'ENVELOPE_EOF'\n" + string(envelope) + "\nENVELOPE_EOF\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.JcodeBinary = path
}

func postJSON(t *testing.T, handler http.Handler, token, target, body string) (*http.Response, map[string]any) {
	t.Helper()
	res := do(handler, "POST", target, token, body)
	var decoded map[string]any
	if res.Body.Len() > 0 {
		_ = json.Unmarshal(res.Body.Bytes(), &decoded)
	}
	return res.Result(), decoded
}

func TestInterviewAsksWhatTheAgentWrote(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, `{"name":"estate-crm","questions":[{"id":"kind","label":"What kind of system?","options":["Web app","Mobile app","API only"]}]}`)

	res, body := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"a CRM for an estate agency"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if body["name"] != "estate-crm" {
		t.Errorf("name = %v, want the agent's suggestion", body["name"])
	}

	questions, _ := body["questions"].([]any)
	if len(questions) != 1 {
		t.Fatalf("questions = %d, want 1", len(questions))
	}
	first := questions[0].(map[string]any)
	if first["label"] != "What kind of system?" {
		t.Errorf("label = %v", first["label"])
	}
}

/**
 * Models fence their JSON even when told not to.
 *
 * haiku did exactly this in testing: a correct object wrapped in ```json. A
 * parser that only accepted a bare object would have turned the better answer
 * into no answer at all.
 */
func TestInterviewSurvivesAFencedReply(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, "Here you go:\n```json\n{\"name\":\"note-app\",\"questions\":[]}\n```\n")

	_, body := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"a note taking app"}`)
	if body["name"] != "note-app" {
		t.Errorf("name = %v, want the name from inside the fence", body["name"])
	}
}

/**
 * A question with one option is not a question.
 *
 * Dropped rather than rendered: the wizard draws these as a row of chips, and
 * a row with nothing to choose between is a step that cannot be answered and
 * cannot be understood either.
 */
func TestInterviewDropsUnanswerableQuestions(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, `{"name":"x","questions":[
	  {"id":"good","label":"Real question?","options":["One","Two"]},
	  {"id":"lonely","label":"Only one choice?","options":["Yes"]},
	  {"id":"","label":"No id?","options":["A","B"]},
	  {"id":"nameless","label":"","options":["A","B"]}
	]}`)

	_, body := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"something"}`)
	questions, _ := body["questions"].([]any)
	if len(questions) != 1 {
		t.Fatalf("questions = %d, want only the answerable one", len(questions))
	}
	if questions[0].(map[string]any)["id"] != "good" {
		t.Errorf("kept the wrong question: %v", questions[0])
	}
}

/**
 * A name with a separator in it would fail at the next step.
 *
 * /folders refuses anything that is not a bare name, so a model answering
 * "projects/crm" would produce an error about folder names rather than about
 * its own output. Cleaned here, where the cause is known.
 */
func TestInterviewCleansTheNameItIsGiven(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, `{"name":"Projects/My Great CRM!","questions":[]}`)

	_, body := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"a crm"}`)
	name, _ := body["name"].(string)
	if strings.ContainsAny(name, "/ !") || name != "projects-my-great-crm" {
		t.Errorf("name = %q, want a safe kebab-case name", name)
	}
}

/**
 * No agent is not an error.
 *
 * The wizard is skippable by design, so a Manager with no jcode installed must
 * degrade to "start without the questions" rather than to a dead end. The name
 * still comes back, because the next step needs one.
 */
func TestInterviewDegradesWhenThereIsNoAgent(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	srv.JcodeBinary = filepath.Join(t.TempDir(), "does-not-exist")

	res, body := postJSON(t, handler, token, "/api/v1/interview",
		`{"idea":"Build a dashboard for warehouse stock"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want a usable answer rather than an error", res.StatusCode)
	}
	questions, _ := body["questions"].([]any)
	if len(questions) != 0 {
		t.Errorf("questions = %v, want none", questions)
	}
	// Derived without a model: the meaningful words, hyphenated.
	if body["name"] != "dashboard-warehouse-stock" {
		t.Errorf("name = %v, want a slug from the idea", body["name"])
	}
}

/** An agent that answers with prose gets the same treatment as no agent. */
func TestInterviewDegradesWhenTheReplyIsNotJSON(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, "I would be happy to help you build that!")

	res, body := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"a booking system"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if body["name"] != "booking-system" {
		t.Errorf("name = %v, want the fallback slug", body["name"])
	}
}

func TestInterviewNeedsAnIdea(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stubJcode(t, srv, `{"name":"x","questions":[]}`)

	res, _ := postJSON(t, handler, token, "/api/v1/interview", `{"idea":"   "}`)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}

func TestBriefWritesTheAnswersIntoTheFolder(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)
	if err := os.MkdirAll(filepath.Join(root, "crm"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, _ := postJSON(t, handler, token, "/api/v1/projects/brief", `{
	  "path": "crm",
	  "idea": "A CRM for an estate agency",
	  "answers": [{"label":"Expected scale?","answer":"Under 10 agents"}]
	}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}

	written, err := os.ReadFile(filepath.Join(root, "crm", "AGENTS.md"))
	if err != nil {
		t.Fatalf("no AGENTS.md: %v", err)
	}
	text := string(written)
	if !strings.Contains(text, "A CRM for an estate agency") {
		t.Errorf("the idea is missing:\n%s", text)
	}
	if !strings.Contains(text, "Expected scale?") || !strings.Contains(text, "Under 10 agents") {
		t.Errorf("the answers are missing:\n%s", text)
	}
}

/**
 * A cloned repository may already have an AGENTS.md its authors wrote.
 *
 * Replacing that with four wizard answers destroys the better document of the
 * two, so the write is exclusive and the endpoint reports what it did rather
 * than claiming success either way.
 */
func TestBriefNeverOverwritesAnExistingOne(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)
	dir := filepath.Join(root, "cloned")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := "# Their own careful instructions\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	res, body := postJSON(t, handler, token, "/api/v1/projects/brief",
		`{"path":"cloned","idea":"something else","answers":[]}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if body["written"] != false {
		t.Errorf("written = %v, want false", body["written"])
	}

	after, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Errorf("the existing brief was modified:\n%s", after)
	}
}

/** The same workspace boundary as every other path-taking endpoint. */
func TestBriefRefusesAFolderOutsideTheWorkspace(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	browseIn(t, srv, token)

	res, _ := postJSON(t, handler, token, "/api/v1/projects/brief",
		`{"path":"../../etc","idea":"x","answers":[]}`)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}

/**
 * The project name derived here must match the session service's.
 *
 * Two packages compute it and the listing compares one against the other, so a
 * change to either silently unscopes "resume in this project".
 */
func TestProjectNameIsTheLastSegment(t *testing.T) {
	cases := map[string]string{
		"/ws/alice/estate-crm":  "estate-crm",
		"/ws/alice/estate-crm/": "estate-crm",
		"/tmp":                  "tmp",
		"":                      "",
	}
	for dir, want := range cases {
		if got := projectNameOf(dir); got != want {
			t.Errorf("projectNameOf(%q) = %q, want %q", dir, got, want)
		}
	}
}
