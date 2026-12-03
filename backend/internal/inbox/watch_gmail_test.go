package inbox

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Gmail's history id moves on every change (muted mail too): a change syncs
// Gmail at most once per gmailSyncGap, not on every check.
func TestWatchSpacesGmailSyncs(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Skip("store not available: ", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_ = st.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Status: "connected"})
	var n atomic.Int32
	var syncs atomic.Int32
	s := &Service{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), watchTick: 20 * time.Millisecond}
	s.markerHook = func(context.Context, store.InboxIntegration) (marker, time.Duration) {
		return func(context.Context) (string, error) { return string(rune('a' + n.Add(1)%20)), nil }, time.Millisecond
	}
	s.syncHook = func(string) { syncs.Add(1) }
	s.Watch(ctx)
	if syncs.Load() != 1 {
		t.Fatalf("Gmail synced %d times in 1.5 s of constant changes, want 1", syncs.Load())
	}
}
