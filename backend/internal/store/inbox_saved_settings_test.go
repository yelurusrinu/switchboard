package store

import (
	"context"
	"testing"
	"time"
)

// Disconnecting and connecting the same account again keeps its leave-out
// rules and other settings; a different account starts fresh.
func TestInboxSettingsSurviveReconnect(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.PutInboxIntegration(ctx, InboxIntegration{Source: "gmail", Account: "Me@Example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutInboxSettings(ctx, "gmail", InboxSettings{Muted: []string{"noreply@x.com"}, Labels: []string{"INBOX", "L1"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInboxIntegration(ctx, "gmail"); err != nil {
		t.Fatal(err)
	}
	if got := s.InboxSettingsFor(ctx, "gmail"); len(got.Muted) != 0 {
		t.Fatalf("disconnected source still has settings: %+v", got)
	}

	// Same account, now as a second connection id.
	if err := s.PutInboxIntegration(ctx, InboxIntegration{Source: "gmail~2", Account: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	got := s.InboxSettingsFor(ctx, "gmail~2")
	if len(got.Muted) != 1 || got.Muted[0] != "noreply@x.com" || len(got.Labels) != 2 {
		t.Fatalf("settings not restored: %+v", got)
	}

	// A sync-time re-put must not clobber edits made after reconnecting.
	_ = s.PutInboxSettings(ctx, "gmail~2", InboxSettings{Muted: []string{"a", "b"}})
	_ = s.PutInboxIntegration(ctx, InboxIntegration{Source: "gmail~2", Account: "me@example.com"})
	if got := s.InboxSettingsFor(ctx, "gmail~2"); len(got.Muted) != 2 {
		t.Fatalf("live settings overwritten: %+v", got)
	}

	// Someone else gets nothing of it.
	_ = s.PutInboxIntegration(ctx, InboxIntegration{Source: "gmail~3", Account: "other@example.com"})
	if got := s.InboxSettingsFor(ctx, "gmail~3"); len(got.Muted) != 0 {
		t.Fatalf("other account inherited settings: %+v", got)
	}
}

// A wider read finding old mail does not flood Waiting: it is kept as done.
func TestCatchUpItemsAreKeptAsDone(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	_ = s.PutInboxIntegration(ctx, InboxIntegration{Source: "gmail", Account: "me@x"})
	_ = s.RecordInboxSync(ctx, "gmail", 1, nil) // a sync happened now
	now := time.Now()
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{
		{ID: "gmail-thread-old", Title: "From last week", SourceTime: now.AddDate(0, 0, -6)},
		{ID: "gmail-thread-new", Title: "Just now", SourceTime: now},
	}, false)
	old, _ := s.InboxItem(ctx, "gmail-thread-old")
	fresh, _ := s.InboxItem(ctx, "gmail-thread-new")
	if old.Status != InboxDone || fresh.Status != InboxPending {
		t.Fatalf("old %s, new %s", old.Status, fresh.Status)
	}
}
