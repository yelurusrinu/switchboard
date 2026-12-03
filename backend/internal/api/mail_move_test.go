package api

import (
	"context"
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

// Dragging an email to a Gmail label: the thread gets the label and leaves
// the inbox there, and leaves Waiting on you here; INBOX brings it back.
func TestMoveGmailToLabelAndBack(t *testing.T) {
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

	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/move", "", `{"to":"Label_7","name":"1. HDFC"}`); res.Code != 200 {
		t.Fatalf("move: %d %s", res.Code, res.Body.String())
	}
	it, _ := srv.Store.InboxItem(ctx, "gmail-thread-t9")
	if it.Status != store.InboxDone {
		t.Fatalf("after move: status %s, want done", it.Status)
	}
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/move", "", `{"to":"INBOX","from":"Label_7"}`); res.Code != 200 {
		t.Fatalf("back: %d", res.Code)
	}
	it, _ = srv.Store.InboxItem(ctx, "gmail-thread-t9")
	if it.Status != store.InboxPending {
		t.Fatalf("after back: %s", it.Status)
	}
	// Bad folders and system boxes are refused before Gmail is asked.
	for _, bad := range []string{`{"to":""}`, `{"to":"a/b"}`, `{"to":"SENT"}`} {
		if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/move", "", bad); res.Code == 200 {
			t.Fatalf("%s accepted", bad)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(calls, "\n")
	for _, want := range []string{`/threads/t9/modify {"addLabelIds":["Label_7"],"removeLabelIds":["INBOX"]}`, `"addLabelIds":["INBOX"],"removeLabelIds":["Label_7"]`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Gmail never got %s:\n%s", want, joined)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("calls: %d\n%s", len(calls), joined)
	}
}
