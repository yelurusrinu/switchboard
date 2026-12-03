package inbox

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// With "archive when done" on, done archives the Gmail thread and reopening
// puts it back in the inbox; with it off, Gmail is not touched.
func TestMirrorStatusArchivesOnlyWhenAsked(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.URL.Path+" "+strings.TrimSpace(string(b)))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "T1"})
	}))
	defer srv.Close()
	dir, _ := os.MkdirTemp("", "mirror-")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	db, _ := store.Open(filepath.Join(dir, "m.db"))
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	_ = db.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x"})
	_, _, _ = db.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "x", SourceTime: time.Now()}}, false)
	it, _ := db.InboxItem(ctx, "gmail-thread-T1")

	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "gmail", Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	s := &Service{Store: db, Secrets: sec, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	setGmailAPIOverride(srv.URL)
	t.Cleanup(func() { setGmailAPIOverride("") })

	s.MirrorStatus(ctx, it, store.InboxDone)
	if len(calls) != 0 {
		t.Fatalf("touched Gmail with the setting off: %v", calls)
	}
	_ = db.PutInboxSettings(ctx, "gmail", store.InboxSettings{ArchiveOnDone: true})
	s.MirrorStatus(ctx, it, store.InboxDone)
	s.MirrorStatus(ctx, it, store.InboxPending)
	if len(calls) != 2 || !strings.Contains(calls[0], `"removeLabelIds":["INBOX"]`) || !strings.Contains(calls[1], `"addLabelIds":["INBOX"]`) {
		t.Fatalf("calls: %v", calls)
	}
}
