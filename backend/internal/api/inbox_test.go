package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Off on a shared server: the list says so, actions refuse.
func TestInboxIsOffWithoutTheService(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	res := do(handler, "GET", "/api/v1/inbox", token, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"available":false`) {
		t.Fatalf("list: %d %s", res.Code, res.Body.String())
	}
	if res := do(handler, "POST", "/api/v1/inbox/sync", token, ""); res.Code != http.StatusPreconditionFailed {
		t.Errorf("sync on a shared server: %d", res.Code)
	}
}

// Done, snooze and "make it a task", end to end over the API.
func TestInboxActionsAndMakeTask(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-t9", Title: "Renewal quote", Sender: "Jane", ExternalID: "m1", ExternalURL: "https://mail.google.com/x", SourceTime: time.Now()}}, true)

	var list struct {
		Available bool              `json:"available"`
		Items     []store.InboxItem `json:"items"`
		Sources   []map[string]any  `json:"sources"`
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	if !list.Available || len(list.Items) != 1 || len(list.Sources) != len(inbox.Sources) {
		t.Fatalf("list: %+v", list)
	}

	if res := do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-t9", token, `{"status":"snoozed","snoozeUntil":"2000-01-01T00:00:00Z"}`); res.Code != http.StatusBadRequest {
		t.Errorf("snooze into the past: %d", res.Code)
	}
	if res := do(handler, "PATCH", "/api/v1/inbox/items/gmail-thread-t9", token, `{"status":"done"}`); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"done"`) {
		t.Errorf("done: %d %s", res.Code, res.Body.String())
	}

	res := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-t9/task", token, "")
	if res.Code != http.StatusCreated {
		t.Fatalf("to task: %d %s", res.Code, res.Body.String())
	}
	var made struct {
		Task store.Task      `json:"task"`
		Item store.InboxItem `json:"item"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &made)
	if made.Task.Title != "Reply to Jane: Renewal quote" || made.Item.TaskID != made.Task.ID || made.Task.Project != "Inbox" {
		t.Fatalf("task: %+v item: %+v", made.Task, made.Item)
	}
	// Twice is the same task, not a duplicate.
	again := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-t9/task", token, "")
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), made.Task.ID) {
		t.Errorf("second make-task: %d %s", again.Code, again.Body.String())
	}
	if res := do(handler, "POST", "/api/v1/inbox/sources/gmail/connect", token, ""); res.Code != http.StatusPreconditionFailed {
		t.Errorf("connect without an OAuth app: %d", res.Code)
	}
}

func TestInboxLeaveOutRulesHideStoredItemsAtOnce(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	if err := srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"}); err != nil {
		t.Fatal(err)
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-s", Title: "Weekly report", Sender: "Equal Support", FullContent: "--- d ---\nFrom: Equal Support <support@equal.in>\n\nx", SourceTime: time.Now()},
		{ID: "gmail-thread-c", Title: "PAN failed", Sender: "Rajvi", FullContent: "--- d ---\nFrom: Rajvi <r@hdfc.bank.in>\nTo: support@equal.in\n\ny", SourceTime: time.Now()},
	}, true)
	count := func(path string) int {
		var list struct{ Items []store.InboxItem }
		_ = json.Unmarshal(do(handler, "GET", path, token, "").Body.Bytes(), &list)
		return len(list.Items)
	}
	if res := do(handler, "POST", "/api/v1/inbox/sources/gmail/mute", token, `{"match":"from:support@equal.in"}`); res.Code != http.StatusOK {
		t.Fatalf("mute: %d %s", res.Code, res.Body.String())
	}
	// Hidden straight away, without waiting for a sync; the client copying support@ stays.
	if n := count("/api/v1/inbox"); n != 1 {
		t.Fatalf("after rule: %d items, want 1", n)
	}
	if n := count("/api/v1/inbox?all=1"); n != 2 {
		t.Fatalf("all=1: %d items, want 2", n)
	}
	// Undo: the rule comes off (case-insensitively) and the item is back.
	if res := do(handler, "DELETE", "/api/v1/inbox/sources/gmail/mute", token, `{"match":"FROM:support@equal.in"}`); res.Code != http.StatusOK || strings.Contains(res.Body.String(), "support@equal.in") {
		t.Fatalf("unmute: %d %s", res.Code, res.Body.String())
	}
	if n := count("/api/v1/inbox"); n != 2 {
		t.Fatalf("after unmute: %d items, want 2", n)
	}
}

func TestInboxActivityAndCompose(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-a", Title: "PAN failed", Sender: "Rajvi", FullContent: "--- d ---\nFrom: Rajvi <rajvi@hdfc.bank.in>\nTo: Me <me@equal.in>\n\nplease check", SourceTime: time.Now()}}, true)

	// The list says it is yours and from a client.
	var list struct{ Items []store.InboxItem }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	if len(list.Items) != 1 || !list.Items[0].Mentioned || list.Items[0].Kind != "client" {
		t.Fatalf("categories: %+v", list.Items)
	}
	// Activity is filled in from the item.
	if r := do(handler, "POST", "/api/v1/inbox/activity", token, `{"itemId":"gmail-thread-a","action":"done","secondsOpen":4}`); r.Code != http.StatusOK {
		t.Fatalf("activity: %d %s", r.Code, r.Body.String())
	}
	if r := do(handler, "POST", "/api/v1/inbox/activity", token, `{"itemId":"gmail-thread-a","action":"explode"}`); r.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", r.Code)
	}
	var acts struct{ Items []store.InboxActivity }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/activity", token, "").Body.Bytes(), &acts)
	if len(acts.Items) != 1 || acts.Items[0].SenderDomain != "hdfc.bank.in" || acts.Items[0].Category != "client" || acts.Items[0].SecondsOpen != 4 {
		t.Fatalf("recorded: %+v", acts.Items)
	}
	// Compose: a one-shot model call with the thread, never the assistant's session.
	var gotPrompt, gotResume string
	old := runAssistant
	runAssistant = func(_ context.Context, resume, prompt string) (assistantRun, error) {
		gotPrompt, gotResume = prompt, resume
		return assistantRun{Text: "Hi Rajvi,\n\nChecking now.\n\nBhargava"}, nil
	}
	defer func() { runAssistant = old }()
	res := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-a/compose", token, `{"mode":"reply","hint":"say I will check today"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Checking now") {
		t.Fatalf("compose: %d %s", res.Code, res.Body.String())
	}
	if gotResume != "" || !strings.Contains(gotPrompt, "please check") || !strings.Contains(gotPrompt, "say I will check today") {
		t.Errorf("prompt: resume=%q %s", gotResume, gotPrompt)
	}
	if r := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-a/compose", token, `{"mode":"poem"}`); r.Code != http.StatusBadRequest {
		t.Errorf("bad mode: %d", r.Code)
	}
}

func TestInboxSummaryIsKeptAndCorrectable(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-s", Title: "SSO", Sender: "Priya", ExternalID: "m1", FullContent: "From: Priya <p@acme>\n\nNeed SSO", SourceTime: time.Now()}}, true)
	calls := 0
	old := runAssistant
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		calls++
		return assistantRun{Text: "- Priya needs SSO", Model: "m"}, nil
	}
	defer func() { runAssistant = old }()
	get := func() map[string]any {
		var out struct{ Summary map[string]any }
		_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/items/gmail-thread-s/summary", token, "").Body.Bytes(), &out)
		return out.Summary
	}
	if get() != nil {
		t.Fatal("no summary yet")
	}
	do(handler, "POST", "/api/v1/inbox/items/gmail-thread-s/summary", token, "")
	res := do(handler, "POST", "/api/v1/inbox/items/gmail-thread-s/summary", token, "")
	if calls != 1 || !strings.Contains(res.Body.String(), `"cached":true`) {
		t.Fatalf("made %d times; second: %s", calls, res.Body.String())
	}
	// The person corrects it; a plain make keeps their text.
	if r := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-s/summary", token, `{"text":"- Priya (Acme) needs Okta SSO by Q4"}`); r.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", r.Code, r.Body.String())
	}
	do(handler, "POST", "/api/v1/inbox/items/gmail-thread-s/summary", token, "")
	if sm := get(); sm["text"] != "- Priya (Acme) needs Okta SSO by Q4" || sm["edited"] != true || calls != 1 {
		t.Fatalf("correction kept: %+v calls=%d", sm, calls)
	}
	// A new message makes it stale; making it again then runs the model.
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-s", Title: "SSO", Sender: "Priya", ExternalID: "m2", FullContent: "x", SourceTime: time.Now()}}, false)
	if sm := get(); sm["stale"] != true {
		t.Fatalf("stale after new message: %+v", sm)
	}
	do(handler, "POST", "/api/v1/inbox/items/gmail-thread-s/summary", token, "")
	if sm := get(); calls != 2 || sm["stale"] == true || sm["edited"] == true {
		t.Fatalf("refreshed: %+v calls=%d", sm, calls)
	}
}
