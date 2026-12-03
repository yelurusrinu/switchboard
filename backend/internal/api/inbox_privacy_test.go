package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// AI off for an account: its text never reaches the model, its tools say so,
// and the assistant context loses its subjects and threads.
func TestNoAIKeepsAnAccountAwayFromTheModel(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})

	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/summary", "", `{}`); res.Code != 403 || !strings.Contains(res.Body.String(), "AI is turned off") {
		t.Fatalf("summary: %d %s", res.Code, res.Body.String())
	}
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-t9/compose", "", `{"mode":"reply"}`); res.Code != 403 {
		t.Fatalf("compose: %d", res.Code)
	}
	if n, _ := srv.triageItems(ctx, triageRequest{IDs: []string{"gmail-thread-t9"}}); n != 0 {
		t.Fatalf("triaged %d", n)
	}
	res := do(h, "POST", "/api/v1/tools/inbox_read", "", `{"args":{"id":"gmail-thread-t9"}}`)
	if res.Code == 200 || !strings.Contains(res.Body.String(), "AI is turned off") {
		t.Fatalf("inbox_read: %d %s", res.Code, res.Body.String())
	}
	res = do(h, "POST", "/api/v1/tools/inbox_list", "", `{"args":{}}`)
	if strings.Contains(res.Body.String(), "Renewal quote") || !strings.Contains(res.Body.String(), "hidden") {
		t.Fatalf("inbox_list leaked: %s", res.Body.String())
	}
	raw := srv.redactNoAI(ctx, json.RawMessage(`{"page":{"open":{"id":"gmail-thread-t9","title":"Renewal quote","thread":"sign by Friday"},"items":[{"id":"gmail-thread-t9","title":"Renewal quote","from":"Jane"},{"id":"slack-dm-1","title":"keep me"}]}}`))
	if strings.Contains(string(raw), "Renewal") || strings.Contains(string(raw), "Friday") || !strings.Contains(string(raw), "Jane") || !strings.Contains(string(raw), "keep me") {
		t.Fatalf("redaction: %s", raw)
	}
}

func TestPurgeAndRetention(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	old := time.Now().AddDate(0, 0, -200)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-old", Title: "old", SourceTime: old}}, false)
	_, _ = srv.Store.DoneInboxItems(ctx, []string{"gmail-thread-old"})
	// Retention removes only old done items.
	n, err := srv.Store.PurgeInboxItems(ctx, "gmail", time.Now().AddDate(0, 0, -90))
	if err != nil || n != 1 {
		t.Fatalf("retention removed %d (%v)", n, err)
	}
	if _, err := srv.Store.InboxItem(ctx, "gmail-thread-t9"); err != nil {
		t.Fatal("retention removed a waiting item")
	}
	// Delete everything for the account.
	res := do(h, "DELETE", "/api/v1/inbox/sources/gmail/data", "", "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"deleted":1`) {
		t.Fatalf("purge: %d %s", res.Code, res.Body.String())
	}
	if _, err := srv.Store.InboxItem(ctx, "gmail-thread-t9"); err == nil {
		t.Fatal("item still there after delete-all")
	}
}
