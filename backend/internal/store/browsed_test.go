package store

import (
	"context"
	"testing"
	"time"
)

// A thread first kept from browsing a folder, then found waiting by the
// inbox sync, must come in as new (pending), not stay hidden as done.
func TestBrowsedItemDoesNotHideNewMail(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	it := InboxItem{ID: "gmail-thread-b1", Source: "gmail", Conn: "gmail", Title: "Hello", ExternalID: "m1", SourceTime: now}
	if err := s.KeepBrowsedItems(ctx, []InboxItem{it}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.InboxItems(ctx); len(got) != 0 {
		t.Fatalf("browsed row is listed: %d", len(got))
	}
	if _, _, err := s.UpsertInboxItems(ctx, "gmail", []InboxItem{it}, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.InboxItem(ctx, it.ID)
	if err != nil || got.Status != InboxPending {
		t.Fatalf("after sync: %+v %v", got, err)
	}
}

func TestBrowsedItemSnoozedBecomesListed(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	it := InboxItem{ID: "gmail-thread-b2", Source: "gmail", Conn: "gmail", Title: "Later", ExternalID: "m1", SourceTime: time.Now().UTC()}
	if err := s.KeepBrowsedItems(ctx, []InboxItem{it}); err != nil {
		t.Fatal(err)
	}
	st := InboxSnoozed
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if _, err := s.PatchInboxItem(ctx, it.ID, InboxPatch{Status: &st, SnoozeUntil: &until}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.InboxItems(ctx)
	if len(got) != 1 || got[0].Status != InboxSnoozed {
		t.Fatalf("snoozed browsed item not listed: %d", len(got))
	}
}

func TestBrowsedItemSavedBecomesListed(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	it := InboxItem{ID: "slack-ch-C1", Source: "slack", Conn: "slack", Title: "#x", SourceTime: time.Now().UTC()}
	if err := s.KeepBrowsedItems(ctx, []InboxItem{it}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetInboxStarred(ctx, it.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.InboxItems(ctx)
	if len(got) != 1 || !got[0].Starred {
		t.Fatalf("saved browsed item not listed: %d", len(got))
	}
}

func TestBrowsedChatUnsavedLeavesDone(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	it := InboxItem{ID: "slack-ch-C2", Source: "slack", Conn: "slack", Title: "#y", SourceTime: time.Now().UTC()}
	_ = s.KeepBrowsedItems(ctx, []InboxItem{it})
	_ = s.SetInboxStarred(ctx, it.ID, true)
	_ = s.SetInboxStarred(ctx, it.ID, false)
	if got, _ := s.InboxItems(ctx); len(got) != 0 {
		t.Fatalf("unsaved browsed chat still listed: %d", len(got))
	}
}

func TestRemindIfNoReply(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	it := InboxItem{ID: "gmail-thread-r1", Source: "gmail", Conn: "gmail", Title: "Proposal", ExternalID: "m1", SourceTime: now.Add(-time.Hour), Answered: true}
	if _, _, err := s.UpsertInboxItems(ctx, "gmail", []InboxItem{it}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetReplyReminder(ctx, it.ID, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	n, err := s.WakeUnansweredInboxItems(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("woke %d %v", n, err)
	}
	got, _ := s.InboxItem(ctx, it.ID)
	if got.Status != InboxPending {
		t.Fatalf("status %s", got.Status)
	}
	// Answered before the time: the reminder is spent, nothing reopens.
	it2 := InboxItem{ID: "gmail-thread-r2", Source: "gmail", Conn: "gmail", Title: "Other", ExternalID: "m2", SourceTime: now.Add(-time.Hour), Answered: true}
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{it2}, false)
	_ = s.SetReplyReminder(ctx, it2.ID, now.Add(-time.Minute))
	it2.Answered, it2.ExternalID = false, "m3" // they replied
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{it2}, false)
	if n, _ := s.WakeUnansweredInboxItems(ctx, now); n != 0 {
		t.Fatalf("woke an answered one: %d", n)
	}
}
