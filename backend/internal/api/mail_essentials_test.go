package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A held send runs after the window unless undone; undo after it went is refused.
func TestOutboxUndoAndSend(t *testing.T) {
	srv, h := mcpTestServer(t)
	old := undoWindow
	undoWindow = 150 * time.Millisecond
	t.Cleanup(func() { undoWindow = old })

	var mu sync.Mutex
	sent := 0
	send := func(context.Context) error { mu.Lock(); sent++; mu.Unlock(); return nil }

	a := srv.queueSend("a", send)
	if res := do(h, "DELETE", "/api/v1/outbox/"+a.ID, "", ""); res.Code != 200 {
		t.Fatalf("undo: %d %s", res.Code, res.Body.String())
	}
	b := srv.queueSend("b", send)
	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	if sent != 1 {
		t.Fatalf("sent %d, want 1 (only the one not undone)", sent)
	}
	mu.Unlock()
	if res := do(h, "DELETE", "/api/v1/outbox/"+b.ID, "", ""); res.Code != http.StatusConflict {
		t.Fatalf("late undo: %d", res.Code)
	}
	res := do(h, "GET", "/api/v1/outbox/"+b.ID, "", "")
	if !strings.Contains(res.Body.String(), `"status":"sent"`) {
		t.Fatalf("status: %s", res.Body.String())
	}
}

func TestComposeNewChecksBeforeHolding(t *testing.T) {
	_, h := mcpTestServer(t)
	if res := do(h, "POST", "/api/v1/inbox/compose", "", `{"from":"gmail","to":[],"subject":"x","text":"y"}`); res.Code != 400 {
		t.Fatalf("no recipient: %d", res.Code)
	}
	if res := do(h, "POST", "/api/v1/inbox/compose", "", `{"from":"gmail","to":["a@b.co"],"subject":"","text":""}`); res.Code != 400 {
		t.Fatalf("empty: %d", res.Code)
	}
	res := do(h, "POST", "/api/v1/inbox/compose", "", `{"from":"gmail","to":["a@b.co"],"subject":"Hi","text":"Hello"}`)
	if res.Code != http.StatusAccepted || !strings.Contains(res.Body.String(), `"outbox":"out_`) {
		t.Fatalf("held: %d %s", res.Code, res.Body.String())
	}
	var r struct{ Outbox string }
	_ = json.Unmarshal(res.Body.Bytes(), &r)
	// Undo it so nothing tries to send from this test.
	_ = do(h, "DELETE", "/api/v1/outbox/"+r.Outbox, "", "")
}

func TestSearchFindsAnyStatus(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-done1", Title: "Quarterly invoice", Sender: "Billing", SourceTime: time.Now()}}, false)
	_, _ = srv.Store.DoneInboxItems(ctx, []string{"gmail-thread-done1"})
	_ = srv.Store.SetInboxGone(ctx, "gmail-thread-done1", true)
	res := do(h, "GET", "/api/v1/inbox/search?q=invoice", "", "")
	if !strings.Contains(res.Body.String(), "gmail-thread-done1") || !strings.Contains(res.Body.String(), `"total":1`) {
		t.Fatalf("search: %s", res.Body.String())
	}
	res = do(h, "GET", "/api/v1/inbox/search?q=from:jane+is:waiting", "", "")
	if !strings.Contains(res.Body.String(), "gmail-thread-t9") || strings.Contains(res.Body.String(), "done1") {
		t.Fatalf("filters: %s", res.Body.String())
	}
}

// Archive, star and trash change Gmail and the list; unarchive brings it back.
func TestSourceActionsOnGmail(t *testing.T) {
	srv, h := mcpTestServer(t)
	var mu sync.Mutex
	var calls []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.URL.Path+" "+string(b))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"id":"t9"}`))
	}))
	defer fake.Close()
	inbox.SetGmailBaseForTest(fake.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	ctx := context.Background()

	for _, a := range []string{"star", "archive"} {
		if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/source", "", `{"action":"`+a+`"}`); res.Code != 200 {
			t.Fatalf("%s: %d %s", a, res.Code, res.Body.String())
		}
	}
	it, _ := srv.Store.InboxItem(ctx, "gmail-thread-t9")
	if !it.Starred || it.Status != store.InboxDone {
		t.Fatalf("after star+archive: starred=%v status=%s", it.Starred, it.Status)
	}
	list := do(h, "GET", "/api/v1/inbox", "", "")
	if strings.Contains(list.Body.String(), "gmail-thread-t9") {
		t.Fatal("archived item still listed")
	}
	_ = do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/source", "", `{"action":"unarchive"}`)
	it, _ = srv.Store.InboxItem(ctx, "gmail-thread-t9")
	if it.Status != store.InboxPending || !strings.Contains(do(h, "GET", "/api/v1/inbox", "", "").Body.String(), "gmail-thread-t9") {
		t.Fatal("unarchive did not bring it back")
	}
	_ = do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/source", "", `{"action":"trash"}`)
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(calls, "\n")
	for _, want := range []string{`"addLabelIds":["STARRED"]`, `"removeLabelIds":["INBOX"]`, `"addLabelIds":["INBOX"]`, "/threads/t9/trash"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Gmail never got %s:\n%s", want, joined)
		}
	}
}

// A chat or ticket reply asked to be held waits for Undo, as an email does. Undone, nothing goes out.
func TestChatRepliesAreHeldForUndo(t *testing.T) {
	_, h := mcpTestServer(t)
	for _, id := range []string{"slack-dm-D1", "teams-chat-1", "github-pr-1", "freshdesk-12"} {
		res := do(h, "POST", "/api/v1/inbox/items/"+id+"/reply", "", `{"text":"on it","undo":true}`)
		if res.Code != http.StatusAccepted || !strings.Contains(res.Body.String(), `"outbox":"out_`) {
			t.Fatalf("%s: want held (202), got %d %s", id, res.Code, res.Body.String())
		}
		var r struct{ Outbox string }
		_ = json.Unmarshal(res.Body.Bytes(), &r)
		if u := do(h, "DELETE", "/api/v1/outbox/"+r.Outbox, "", ""); u.Code != 200 {
			t.Fatalf("%s: undo: %d %s", id, u.Code, u.Body.String())
		}
	}
}
