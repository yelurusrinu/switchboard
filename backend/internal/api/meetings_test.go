package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMeetingLifecycle(t *testing.T) {
	srv, h := mcpTestServer(t)
	_ = srv
	var prompt string
	old := runAssistant
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Model: "test", Text: "Here you go:\n```json\n" + `{"title":"Infosec review with Acme","notes":"## RTO\n- 4 hours","summary":"Acme asked about recovery targets.","decisions":["Share the DR policy"],"questions":[],"actions":[{"text":"Send the DR policy to Acme","owner":"Me","due":"2026-10-10"},{"text":"Confirm RPO in writing","owner":"Asha","due":"soon"}]}` + "\n```"}, nil
	}
	defer func() { runAssistant = old }()

	// Start: a meeting and its Inbox item.
	code, body := call(t, h, http.MethodPost, "/api/v1/meetings", `{"template":"client","attendees":["Asha"],"device":"web"}`)
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	var m struct {
		ID, ItemID, State, Title string
	}
	_ = json.Unmarshal([]byte(body), &m)
	if m.State != "live" || !strings.HasPrefix(m.ItemID, "meeting-") || !strings.HasPrefix(m.Title, "Meeting · ") {
		t.Fatalf("started: %+v", m)
	}
	// Lines in, notes typed.
	if code, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/lines", `{"lines":[{"who":"Them","text":"What are your RTO and RPO?","at":12},{"who":"Me","text":"RTO is four hours.","at":20,"flag":"bogus"},{"who":"Me","text":"  "}],"seconds":25}`); code != 200 || !strings.Contains(body, `"lines":2`) {
		t.Fatalf("lines: %d %s", code, body)
	}
	call(t, h, http.MethodPatch, "/api/v1/meetings/"+m.ID, `{"notes":"- ask about DR"}`)

	// It is in the Inbox, done (nothing waiting on you), and searchable.
	_, inb := call(t, h, http.MethodGet, "/api/v1/inbox", "")
	if !strings.Contains(inb, m.ItemID) || !strings.Contains(inb, "RTO is four hours") {
		t.Fatalf("not in the inbox: %s", inb)
	}

	// Write it up: ends it, renames it, parses the fenced JSON.
	code, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/summarise", "")
	if code != 200 {
		t.Fatalf("summarise: %d %s", code, body)
	}
	if !strings.Contains(prompt, "Them: What are your RTO and RPO?") || !strings.Contains(prompt, "- ask about DR") || !strings.Contains(prompt, "A client call") {
		t.Fatalf("prompt missing parts: %s", prompt)
	}
	var full struct {
		State, Title string
		Result       struct {
			Summary string
			Actions []struct {
				Text, Owner, Due, TaskID string
				Mine                     bool
			}
		}
	}
	_ = json.Unmarshal([]byte(body), &full)
	if full.State != "ended" || full.Title != "Infosec review with Acme" || len(full.Result.Actions) != 2 ||
		!full.Result.Actions[0].Mine || full.Result.Actions[0].Due != "2026-10-10" || full.Result.Actions[1].Due != "" || full.Result.Actions[1].Mine {
		t.Fatalf("result: %s", body)
	}
	// Ended: no more lines.
	if code, _ = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/lines", `{"lines":[{"text":"late"}]}`); code != http.StatusConflict {
		t.Fatalf("lines after end: %d", code)
	}

	// Action items become tasks, once.
	code, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/tasks", "")
	if code != 200 || !strings.Contains(body, `"made":2`) {
		t.Fatalf("tasks: %d %s", code, body)
	}
	if _, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/tasks", ""); !strings.Contains(body, `"made":0`) {
		t.Fatalf("tasks twice: %s", body)
	}
	_, tasks := call(t, h, http.MethodGet, "/api/v1/tasks?status=open", "")
	if !strings.Contains(tasks, "Send the DR policy to Acme") || !strings.Contains(tasks, "Asha: Confirm RPO in writing") {
		t.Fatalf("tasks missing: %s", tasks)
	}
	// A second write-up keeps the task links.
	_, body = call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/summarise", "")
	if strings.Count(body, `"taskId":"`) != 2 {
		t.Fatalf("task links lost: %s", body)
	}

	// Delete takes the Inbox item too.
	call(t, h, http.MethodDelete, "/api/v1/meetings/"+m.ID, "")
	if _, inb = call(t, h, http.MethodGet, "/api/v1/inbox", ""); strings.Contains(inb, m.ItemID) {
		t.Fatal("inbox item left behind")
	}
}

func TestMeetingValidation(t *testing.T) {
	_, h := mcpTestServer(t)
	if code, _ := call(t, h, http.MethodPost, "/api/v1/meetings", `{"template":"nope"}`); code != http.StatusBadRequest {
		t.Fatalf("bad template: %d", code)
	}
	_, body := call(t, h, http.MethodPost, "/api/v1/meetings", `{"kind":"note"}`)
	var m struct{ ID, Template, Title string }
	_ = json.Unmarshal([]byte(body), &m)
	if m.Template != "note" || !strings.HasPrefix(m.Title, "Voice note") {
		t.Fatalf("note: %s", body)
	}
	// Nothing said or written: nothing to write up.
	if code, _ := call(t, h, http.MethodPost, "/api/v1/meetings/"+m.ID+"/summarise", ""); code != http.StatusBadRequest {
		t.Fatalf("empty summarise: %d", code)
	}
	if code, _ := call(t, h, http.MethodGet, "/api/v1/meetings/missing", ""); code != http.StatusNotFound {
		t.Fatalf("missing: %d", code)
	}
}

func TestMeetingTools(t *testing.T) {
	srv, h := mcpTestServer(t)
	old := runAssistant
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		return assistantRun{Text: `{"summary":"Short.","actions":[{"text":"Do it","owner":"Me"}]}`}, nil
	}
	defer func() { runAssistant = old }()
	_, tok, _ := srv.Store.AddMCPClient(context.Background(), "agent", "change", false)
	callTool := func(name, args string) string {
		_, out := rpc(t, h, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
		text, isErr := resultText(out)
		if isErr {
			t.Fatalf("%s: %s", name, text)
		}
		res, _ := json.Marshal(out["result"])
		return text + " " + string(res)
	}
	started := callTool("meeting_start", `{"kind":"note"}`)
	var id string
	if i := strings.Index(started, `"id":"`); i >= 0 {
		id = started[i+6 : i+6+36]
	}
	if id == "" {
		t.Fatalf("no id: %s", started)
	}
	callTool("meeting_note", `{"id":"`+id+`","text":"Remember to send the DR policy","who":"Me","notes":"- DR"}`)
	if got := callTool("meeting_stop", `{"id":"`+id+`"}`); !strings.Contains(got, "Short.") {
		t.Fatalf("stop: %s", got)
	}
	if got := callTool("meeting_tasks", `{"id":"`+id+`"}`); !strings.Contains(got, "Made 1 task") {
		t.Fatalf("tasks: %s", got)
	}
	if got := callTool("meeting_list", `{}`); !strings.Contains(got, "1 meeting") {
		t.Fatalf("list: %s", got)
	}
	if got := callTool("meeting_read", `{"id":"`+id+`"}`); !strings.Contains(got, "Remember to send the DR policy") {
		t.Fatalf("read: %s", got)
	}
}

// One recording at a time: a second start while one is live is refused
// (409, naming it). One left behind (nothing sent for minutes: the window
// closed, the Mac slept) is ended so it does not block the next.
func TestMeetingOneAtATime(t *testing.T) {
	_, h := mcpTestServer(t)
	code, body := call(t, h, http.MethodPost, "/api/v1/meetings", `{"title":"Weekly sync"}`)
	if code != http.StatusCreated {
		t.Fatalf("first: %d %s", code, body)
	}
	var first struct{ ID string }
	_ = json.Unmarshal([]byte(body), &first)
	if code, body = call(t, h, http.MethodPost, "/api/v1/meetings", `{"kind":"note"}`); code != http.StatusConflict || !strings.Contains(body, "Weekly sync") {
		t.Fatalf("second while live: %d %s", code, body)
	}
	// Stopped: the next one starts.
	call(t, h, http.MethodPatch, "/api/v1/meetings/"+first.ID, `{"state":"ended"}`)
	code, body = call(t, h, http.MethodPost, "/api/v1/meetings", `{"title":"Next"}`)
	if code != http.StatusCreated {
		t.Fatalf("after stop: %d %s", code, body)
	}
	var next struct{ ID string }
	_ = json.Unmarshal([]byte(body), &next)
	// Left behind: nothing sent for longer than the limit. It no longer
	// blocks, and is ended.
	old := staleRecording
	staleRecording = 50 * time.Millisecond
	defer func() { staleRecording = old }()
	time.Sleep(120 * time.Millisecond)
	if code, body = call(t, h, http.MethodPost, "/api/v1/meetings", `{"title":"Fresh"}`); code != http.StatusCreated {
		t.Fatalf("after a stale one: %d %s", code, body)
	}
	if _, body = call(t, h, http.MethodGet, "/api/v1/meetings/"+next.ID, ""); !strings.Contains(body, `"state":"ended"`) {
		t.Fatalf("stale one not ended: %s", body)
	}
}
