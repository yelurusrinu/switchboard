package inbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A change in a source's marker syncs that source, and only that one; the
// first check only learns the starting point; errors back off.
func TestWatchSyncsOnlyWhatChanged(t *testing.T) {
	dir, _ := os.MkdirTemp("", "watch-")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	db, err := store.Open(filepath.Join(dir, "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, src := range []string{"gmail", "slack", "outlook"} {
		_ = db.PutInboxIntegration(ctx, store.InboxIntegration{Source: src, Account: src + "@x"})
	}
	var mu sync.Mutex
	marks := map[string]string{"gmail": "1", "slack": "a", "outlook": "x"}
	calls := map[string]int{}
	synced := map[string]int{}
	s := &Service{Store: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), watchTick: 10 * time.Millisecond}
	s.markerHook = func(_ context.Context, c store.InboxIntegration) (marker, time.Duration) {
		return func(context.Context) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			calls[c.Source]++
			if c.Source == "outlook" {
				return "", errors.New("offline")
			}
			return marks[c.Source], nil
		}, 10 * time.Millisecond
	}
	s.syncHook = func(src string) { mu.Lock(); synced[src]++; mu.Unlock() }
	go s.Watch(ctx)

	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	if len(synced) != 0 {
		t.Fatalf("synced with nothing new: %v", synced)
	}
	marks["gmail"] = "2" // new mail
	mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if synced["gmail"] != 1 || synced["slack"] != 0 || synced["outlook"] != 0 {
		t.Fatalf("synced: %v", synced)
	}
	// The failing source backs off: far fewer checks than the healthy ones.
	if calls["outlook"] >= calls["slack"] {
		t.Fatalf("no back-off: outlook %d checks, slack %d", calls["outlook"], calls["slack"])
	}
}

func TestGmailExcludes(t *testing.T) {
	got := gmailExcludes([]string{"from:hdfc.bgv@equal.in", "support@equal.in", "subject:\"weekly report\"", "in:#general", "Alice Smith"})
	if len(got) != 2 || got[0] != "hdfc.bgv@equal.in" || got[1] != "support@equal.in" {
		t.Fatalf("excludes: %v", got)
	}
}

func TestParseUnsubscribe(t *testing.T) {
	u := parseUnsubscribe("<mailto:leave@list.example?subject=bye>, <https://list.example/u/123>", "List-Unsubscribe=One-Click")
	if u == nil || u.URL != "https://list.example/u/123" || u.Mailto != "leave@list.example?subject=bye" || !u.OneClick {
		t.Fatalf("%+v", u)
	}
	if parseUnsubscribe("<http://insecure.example/u>, <javascript:alert(1)>", "") != nil {
		t.Fatal("kept an unsafe link")
	}
	if u := parseUnsubscribe("<https://x.example/u>", ""); u == nil || u.OneClick {
		t.Fatalf("plain link: %+v", u)
	}
}
