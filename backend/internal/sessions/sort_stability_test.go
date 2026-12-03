package sessions

import (
	"testing"
	"time"
)

/*
 * Opening a session must not move it.
 *
 * The default sort used to rank watched sessions above unwatched ones, and
 * opening a session is what attaches a watcher. So clicking a row in the
 * middle of the sidebar sent it to the top and pushed its neighbours down,
 * and the next click landed on a different session than the one aimed at.
 */
func TestWatchingASessionDoesNotReorderIt(t *testing.T) {
	at := func(s string) *time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}

	items := []Summary{
		{SessionID: "newest", CreatedAt: at("2026-09-03T10:00:00Z")},
		{SessionID: "middle", CreatedAt: at("2026-09-02T10:00:00Z")},
		{SessionID: "oldest", CreatedAt: at("2026-09-01T10:00:00Z")},
	}

	sortSessions(items, "")
	before := []string{items[0].SessionID, items[1].SessionID, items[2].SessionID}

	// Open the middle one: exactly what a click does.
	items[1].Watched = true
	sortSessions(items, "")
	after := []string{items[0].SessionID, items[1].SessionID, items[2].SessionID}

	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("order changed when a session was opened: %v then %v", before, after)
		}
	}
}

// Attention still wins, because that is about the work rather than about
// which session this Manager happens to have open.
func TestAttentionStillSortsFirst(t *testing.T) {
	at := func(s string) *time.Time {
		v, _ := time.Parse(time.RFC3339, s)
		return &v
	}

	items := []Summary{
		{SessionID: "newest", CreatedAt: at("2026-09-03T10:00:00Z")},
		{SessionID: "needs-you", CreatedAt: at("2026-09-01T10:00:00Z"), Attention: []AttentionReason{AttentionWaiting}},
	}

	sortSessions(items, "")

	if items[0].SessionID != "needs-you" {
		t.Errorf("first row is %q, want the one needing attention", items[0].SessionID)
	}
}
