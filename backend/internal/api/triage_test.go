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
	"unicode/utf8"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestInboxTriageReadsOnceAndLearnsFromDecisions(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-a", Title: "PAN failed", Sender: "Rajvi", ExternalID: "m1", FullContent: "please check RH1", SourceTime: time.Now()},
		{ID: "gmail-thread-b", Title: "Weekly digest", Sender: "News", ExternalID: "n1", FullContent: "news", SourceTime: time.Now()},
	}, true)
	calls := 0
	var prompts []string
	old := runAssistant
	runAssistant = func(_ context.Context, resume, p string) (assistantRun, error) {
		calls++
		prompts = append(prompts, p)
		if resume != "" {
			t.Error("triage must not use the assistant's conversation")
		}
		return assistantRun{Model: "m", Text: "Here you go:\n```json\n" + `[
			{"id":"gmail-thread-a","ask":"Rajvi (HDFC): PAN check failed for RH1; asks us to look","urgency":"high","forMe":true,"suggestion":"handover","sessionId":"session_issue_1","reason":"PAN failures go to Issue Debug"},
			{"id":"gmail-thread-b","ask":"A newsletter","urgency":"LOW","forMe":false,"suggestion":"done","sessionId":"session_issue_1","reason":"FYI"},
			{"id":"gmail-thread-zzz","ask":"not asked for","suggestion":"done"}
		]` + "\n```"}, nil
	}
	defer func() { runAssistant = old }()
	body := `{"ids":["gmail-thread-a","gmail-thread-b"],"agents":[{"id":"session_issue_1","label":"Issue Debug","project":"hdfc"}],"habits":["hdfc.bank.in client: usually handover"]}`
	res := do(handler, "POST", "/api/v1/inbox/triage", token, body)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"triaged":2`) {
		t.Fatalf("triage: %d %s", res.Code, res.Body.String())
	}
	if !strings.Contains(prompts[0], "Issue Debug") || !strings.Contains(prompts[0], "usually handover") || !strings.Contains(prompts[0], "please check RH1") {
		t.Errorf("prompt lacks agents, habits or the thread:\n%s", prompts[0])
	}
	var list struct{ Items []store.InboxItem }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	got := map[string]*store.InboxTriage{}
	for _, it := range list.Items {
		got[it.ID] = it.Triage
	}
	a, b := got["gmail-thread-a"], got["gmail-thread-b"]
	if a == nil || a.Suggestion != "handover" || a.SessionID != "session_issue_1" || a.Urgency != "high" || !a.ForMe {
		t.Fatalf("a: %+v", a)
	}
	// Only handover names an agent; urgency is normalised.
	if b == nil || b.Suggestion != "done" || b.SessionID != "" || b.Urgency != "low" || b.ForMe {
		t.Fatalf("b: %+v", b)
	}
	// Asked again: kept reads are not paid for twice.
	do(handler, "POST", "/api/v1/inbox/triage", token, body)
	if calls != 1 {
		t.Errorf("model called %d times, want 1", calls)
	}
	// A decision is kept and goes into the next prompt.
	if r := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-b/triage", token, `{"decision":"dismissed"}`); r.Code != http.StatusOK {
		t.Fatalf("decide: %d", r.Code)
	}
	// A new message on a: stale, read again, with the decision in the prompt.
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-a", Title: "PAN failed", Sender: "Rajvi", ExternalID: "m2", FullContent: "still failing", SourceTime: time.Now()},
		{ID: "gmail-thread-b", Title: "Weekly digest", Sender: "News", ExternalID: "n1", FullContent: "news", SourceTime: time.Now()},
	}, true)
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	for _, it := range list.Items {
		if it.ID == "gmail-thread-a" && (it.Triage == nil || !it.Triage.Stale) {
			t.Errorf("a should be stale after a new message: %+v", it.Triage)
		}
	}
	do(handler, "POST", "/api/v1/inbox/triage", token, body)
	if calls != 2 || !strings.Contains(prompts[1], `dismissed "done" for: A newsletter`) || strings.Contains(prompts[1], "=== id: gmail-thread-b") {
		t.Errorf("second pass: calls=%d, prompt:\n%s", calls, prompts[len(prompts)-1])
	}
	// Bad decision.
	if r := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-b/triage", token, `{"decision":"maybe"}`); r.Code != http.StatusBadRequest {
		t.Errorf("bad decision: %d", r.Code)
	}
}

func TestParseTriageToleratesJunk(t *testing.T) {
	if got := parseTriage("no json here"); got != nil {
		t.Errorf("got %v", got)
	}
	if got := parseTriage(`[{"id":"x","ask":""}]`); len(got) != 0 {
		t.Errorf("empty ask kept: %v", got)
	}
}

func TestInboxDoneCompletesItsTask(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-a", Title: "Sign", Sender: "Jane", ExternalID: "m1", SourceTime: time.Now()},
		{ID: "gmail-thread-b", Title: "Quote", Sender: "Ann", ExternalID: "m2", SourceTime: time.Now()},
	}, true)
	taskOf := func(id string) string {
		var out struct{ Task store.Task }
		_ = json.Unmarshal(do(handler, "POST", "/api/v1/inbox/items/"+id+"/task", token, `{}`).Body.Bytes(), &out)
		return out.Task.ID
	}
	ta, tb := taskOf("gmail-thread-a"), taskOf("gmail-thread-b")
	status := func(id string) string {
		tk, _ := srv.Store.Task(ctx, id)
		return tk.Status
	}
	if r := do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-a", token, `{"status":"done"}`); r.Code != http.StatusOK {
		t.Fatalf("done: %d", r.Code)
	}
	if status(ta) != store.TaskDone {
		t.Fatalf("task after done: %s", status(ta))
	}
	// Back to the inbox: the task it completed reopens.
	do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-a", token, `{"status":"pending"}`)
	if status(ta) != store.TaskOpen {
		t.Fatalf("task after reopen: %s", status(ta))
	}
	// Bulk done too; a task you closed yourself is not reopened.
	do(handler, "POST", "/api/v1/inbox/done", token, `{"ids":["gmail-thread-b"]}`)
	if status(tb) != store.TaskDone {
		t.Fatalf("bulk: %s", status(tb))
	}
	_, _ = srv.Store.SetTaskUserState(ctx, ta, store.TaskUserClosed, "someone")
	do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-a", token, `{"status":"done"}`)
	do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-a", token, `{"status":"pending"}`)
	if status(ta) != store.TaskUserClosed {
		t.Fatalf("your close was undone: %s", status(ta))
	}
}

func TestInboxTriageCorrectionIsKeptAndTaught(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.JcodeBinary = "/usr/bin/false" // no real memory written
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-a", Title: "Ageing tickets", Sender: "Perseus <p@hdfc.bank.in>", ExternalID: "m1", FullContent: "9 tickets", SourceTime: time.Now()},
		{ID: "gmail-thread-b", Title: "Other", Sender: "X", ExternalID: "n1", FullContent: "x", SourceTime: time.Now()},
	}, true)
	_ = srv.Store.PutInboxTriage(ctx, store.InboxTriage{ItemID: "gmail-thread-a", Covers: "m1", Ask: "HDFC lists 9 tickets", Urgency: "high", ForMe: true, Suggestion: "task", Reason: "call today"})
	// Bad input is refused.
	if r := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-a/triage", token, `{"ask":"x","urgency":"soon","suggestion":"task","forMe":true}`); r.Code != http.StatusBadRequest {
		t.Fatalf("bad urgency: %d", r.Code)
	}
	if r := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-b/triage", token, `{"ask":"x","urgency":"low","suggestion":"done","forMe":true}`); r.Code != http.StatusNotFound {
		t.Fatalf("no read to correct: %d", r.Code)
	}
	res := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-a/triage", token, `{"ask":"HDFC: only RH21415 is ours","urgency":"normal","forMe":true,"suggestion":"reply","note":"only the Equal items matter"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "suggest reply (not task)") || !strings.Contains(res.Body.String(), "urgency normal (not high)") {
		t.Fatalf("correct: %d %s", res.Code, res.Body.String())
	}
	var list struct{ Items []store.InboxItem }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	for _, it := range list.Items {
		if it.ID == "gmail-thread-a" && (it.Triage == nil || it.Triage.Decision != "corrected" || it.Triage.Suggestion != "reply" || it.Triage.Correction != "only the Equal items matter") {
			t.Fatalf("kept: %+v", it.Triage)
		}
	}
	// The next read of other mail gets the correction as an example.
	var prompt string
	old := runAssistant
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: "[]"}, nil
	}
	defer func() { runAssistant = old }()
	do(handler, "POST", "/api/v1/inbox/triage", token, `{"ids":["gmail-thread-b"],"agents":[],"habits":[]}`)
	if !strings.Contains(prompt, `corrected to "reply" (normal) for: HDFC: only RH21415 is ours; their note: only the Equal items matter`) {
		t.Fatalf("prompt lacks the correction:\n%s", prompt)
	}
}

// A long thread is cut to its last 5000 bytes for the prompt. A cut through a
// multi-byte character (an emoji, a non-breaking space) made the whole prompt
// invalid UTF-8, and jcode panicked on it before starting: "Triage paused"
// for every item after that one.
func TestTriagePromptStaysValidUTF8(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()
	for pad := 0; pad < 4; pad++ {
		body := strings.Repeat("x", pad) + strings.Repeat("\u00a0é😀", 2000)
		p := srv.triagePrompt(ctx, []*store.InboxItem{{ID: "gmail-thread-u", Title: "t\u00a0" + strings.Repeat("ü", 200), FullContent: body}}, triageRequest{
			Agents: []triageAgent{{ID: "session_x", Label: strings.Repeat("ß", 100)}},
		}, nil)
		if !utf8.ValidString(p) {
			t.Fatalf("pad %d: prompt is not valid UTF-8", pad)
		}
	}
	if s := truncateString(strings.Repeat("😀", 50), 81); !utf8.ValidString(s) {
		t.Fatalf("truncateString split a character: %q", s)
	}
}

// Cancel on Generate closes the request; the model run is stopped with it
// (its context ends), not left writing in the background.
func TestComposeStopsWhenTheRequestIsCancelled(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-c", Title: "Hi", Sender: "A", ExternalID: "m1", FullContent: "hello", SourceTime: time.Now()}}, true)
	stopped := make(chan struct{})
	old := runAssistant
	runAssistant = func(c context.Context, _, _ string) (assistantRun, error) {
		<-c.Done()
		close(stopped)
		return assistantRun{}, c.Err()
	}
	defer func() { runAssistant = old }()
	reqCtx, cancel := context.WithCancel(ctx)
	req := httptest.NewRequest("POST", "/api/v1/inbox/items/gmail-thread-c/compose", strings.NewReader(`{"mode":"reply"}`)).WithContext(reqCtx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	done := make(chan struct{})
	go func() { handler.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("the model run was not stopped when the request was cancelled")
	}
	<-done
}

// The assistant's page context is cut at 60000 bytes. Cut inside a character
// (Stripe receipts are full of U+034F), jcode crashed and the user saw the
// prompt's tail as the error. Now the cut is whole characters, and a crash
// reads as one short line without the prompt.
func TestAssistantPromptCutAndCrashMessage(t *testing.T) {
	raw := `{"s":"` + strings.Repeat("a", 60000-7) + strings.Repeat("\u034f", 50) + `"}`
	p := buildAssistantPrompt(assistantRequest{Question: "hi", Context: json.RawMessage(raw)})
	if !utf8.ValidString(p) {
		t.Fatal("assistant prompt is not valid UTF-8")
	}
	crash := "thread 'main' (1) panicked at /rustc/x/library/std/src/env.rs:878:51:\ncalled `Result::unwrap()` on an `Err` value: \"" + strings.Repeat("secret prompt ", 2000) + "\"\nnote: run with `RUST_BACKTRACE=1`"
	msg := jcodeFailure(crash)
	if strings.Contains(msg, "secret prompt") || len(msg) > 300 || !strings.Contains(msg, "could not read the request text") {
		t.Fatalf("crash message: %q", msg)
	}
	if m := jcodeFailure("error: not logged in\n"); m != "error: not logged in" {
		t.Fatalf("plain error: %q", m)
	}
}
