package store

import (
	"context"
	"testing"
	"time"
)

// equal-focus's upsert rules: a re-sync keeps what a person decided, new
// activity (a different external id) reopens a done item, and an item the
// source no longer lists leaves the inbox after a complete sync.
func TestInboxUpsertKeepsDecisionsAndReopensOnNewActivity(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour)
	item := InboxItem{ID: "gmail-thread-1", Title: "Invoice", ExternalID: "m1", SourceTime: at}
	if added, _, err := st.UpsertInboxItems(ctx, "gmail", []InboxItem{item}, true); err != nil || added != 1 {
		t.Fatalf("insert: %d %v", added, err)
	}
	done := InboxDone
	if _, err := st.PatchInboxItem(ctx, item.ID, InboxPatch{Status: &done}); err != nil {
		t.Fatal(err)
	}

	// Same activity: stays done.
	_, reopened, _ := st.UpsertInboxItems(ctx, "gmail", []InboxItem{item}, true)
	got, _ := st.InboxItem(ctx, item.ID)
	if reopened != 0 || got.Status != InboxDone {
		t.Fatalf("same activity reopened it: %+v", got)
	}

	// New reply: back to pending and unread.
	item.ExternalID = "m2"
	_, reopened, _ = st.UpsertInboxItems(ctx, "gmail", []InboxItem{item}, true)
	got, _ = st.InboxItem(ctx, item.ID)
	if reopened != 1 || got.Status != InboxPending || got.Read {
		t.Fatalf("new activity should reopen: %+v", got)
	}

	// Answered elsewhere, source stops listing it: gone after a complete sync only.
	_, _, _ = st.UpsertInboxItems(ctx, "gmail", nil, false)
	if list, _ := st.InboxItems(ctx); len(list) != 1 {
		t.Fatalf("a partial sync must not drop items: %d", len(list))
	}
	_, _, _ = st.UpsertInboxItems(ctx, "gmail", nil, true)
	if list, _ := st.InboxItems(ctx); len(list) != 0 {
		t.Fatalf("a complete sync should drop it: %d", len(list))
	}
}

func TestInboxSnoozeWakes(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	_, _, _ = st.UpsertInboxItems(ctx, "slack", []InboxItem{{ID: "slack-dm-D1", Title: "hi", ExternalID: "1.0", SourceTime: time.Now()}}, true)
	snoozed, until := InboxSnoozed, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	if _, err := st.PatchInboxItem(ctx, "slack-dm-D1", InboxPatch{Status: &snoozed, SnoozeUntil: &until}); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.WakeSnoozedInboxItems(ctx, time.Now()); n != 0 {
		t.Fatalf("woke early: %d", n)
	}
	if n, _ := st.WakeSnoozedInboxItems(ctx, time.Now().Add(2*time.Hour)); n != 1 {
		t.Fatalf("did not wake: %d", n)
	}
	got, _ := st.InboxItem(ctx, "slack-dm-D1")
	if got.Status != InboxPending || got.SnoozeUntil != "" {
		t.Fatalf("after wake: %+v", got)
	}
}

// You replied in Gmail: a partial sync (absence proves nothing) still closes
// the item, a new thread you already answered is kept as done and awaiting
// their reply (never waiting on you), and their next message reopens it.
func TestInboxAnsweredClosesEvenOnPartialSync(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	now := time.Now()
	_, _, _ = st.UpsertInboxItems(ctx, "gmail", []InboxItem{{ID: "g1", Title: "Q", ExternalID: "m1", SourceTime: now}}, false)
	_, _, _ = st.UpsertInboxItems(ctx, "gmail", []InboxItem{
		{ID: "g1", Title: "Q", ExternalID: "m2", SourceTime: now, Answered: true},
		{ID: "g2", Title: "Already answered", ExternalID: "x", SourceTime: now, Answered: true},
	}, false)
	got, _ := st.InboxItem(ctx, "g1")
	if got.Status != InboxDone || got.AwaitingSince == nil {
		t.Fatalf("answered: %s awaiting %v", got.Status, got.AwaitingSince)
	}
	if g2, err := st.InboxItem(ctx, "g2"); err != nil || g2.Status != InboxDone || g2.AwaitingSince == nil {
		t.Errorf("a thread you already answered is kept as awaiting, done: %+v %v", g2, err)
	}
	_, reopened, _ := st.UpsertInboxItems(ctx, "gmail", []InboxItem{{ID: "g1", Title: "Q", ExternalID: "m3", SourceTime: now}}, false)
	got, _ = st.InboxItem(ctx, "g1")
	if reopened != 1 || got.Status != InboxPending || got.AwaitingSince != nil {
		t.Fatalf("their reply after yours: %d %s %v", reopened, got.Status, got.AwaitingSince)
	}
}
