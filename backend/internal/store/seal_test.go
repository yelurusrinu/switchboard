package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestContentIsSealedAtRest(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = SetContentKey(nil) })

	// Written before sealing: plain on disk.
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{{ID: "gmail-thread-old", Title: "Old secret subject", Summary: "old preview", FullContent: "old body text", SourceTime: time.Now()}}, true)

	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{
		{ID: "gmail-thread-old", Title: "Old secret subject", Summary: "old preview", FullContent: "old body text", SourceTime: time.Now()},
		{ID: "gmail-thread-new", Title: "Salary revision", Summary: "please review", FullContent: "the numbers are 42", SourceTime: time.Now()},
	}, true)
	_ = s.PutInboxSummary(ctx, InboxSummary{ItemID: "gmail-thread-new", Text: "They want the numbers", Covers: "x"})
	_ = s.AddInboxActivity(ctx, InboxActivity{ItemID: "gmail-thread-new", Source: "gmail", Action: "done", Subject: "Salary revision"})

	n, err := s.SealExisting(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		// The upsert above already resealed the old row's fields.
		t.Logf("sealed %d leftover values", n)
	}

	// On disk: nothing readable.
	var raw string
	rows, _ := s.db.QueryContext(ctx, `SELECT title || summary || full_content FROM inbox_items UNION ALL SELECT text FROM inbox_summaries UNION ALL SELECT subject FROM inbox_activity`)
	for rows.Next() {
		var v sql.NullString
		_ = rows.Scan(&v)
		raw += v.String + "\n"
	}
	rows.Close()
	for _, secret := range []string{"Salary", "numbers", "Old secret", "old body", "They want"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("%q readable on disk:\n%s", secret, raw)
		}
	}
	// Through the store: all readable.
	it, _ := s.InboxItem(ctx, "gmail-thread-new")
	if it.Title != "Salary revision" || it.FullContent != "the numbers are 42" {
		t.Fatalf("read back: %+v", it)
	}
	sm, _ := s.InboxSummaryFor(ctx, "gmail-thread-new")
	if sm == nil || sm.Text != "They want the numbers" {
		t.Fatalf("summary: %+v", sm)
	}
	acts, _ := s.InboxActivitySince(ctx, time.Now().Add(-time.Hour), 10)
	if len(acts) == 0 || acts[0].Subject != "Salary revision" {
		t.Fatalf("activity: %+v", acts)
	}
	// A wrong key reads empty, never ciphertext.
	other, _ := NewContentKey()
	_ = SetContentKey(other)
	it, _ = s.InboxItem(ctx, "gmail-thread-new")
	if it.Title != "" || strings.HasPrefix(it.FullContent, sealPrefix) {
		t.Fatalf("wrong key leaked: %+v", it)
	}
}

// Rows from before encryption are sealed in place by the migration.
func TestSealExistingMigratesPlainRows(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = SetContentKey(nil) })
	_, _, _ = s.UpsertInboxItems(ctx, "gmail", []InboxItem{{ID: "gmail-thread-a", Title: "Plain title", Summary: "Plain preview", FullContent: "Plain body", SourceTime: time.Now()}}, true)
	_ = s.PutInboxTriage(ctx, InboxTriage{ItemID: "gmail-thread-a", Ask: "Sign the contract", Reason: "deadline Friday", Urgency: "high", Suggestion: "reply"})
	key, _ := NewContentKey()
	_ = SetContentKey(key)
	n, err := s.SealExisting(ctx)
	if err != nil || n != 5 {
		t.Fatalf("sealed %d, err %v", n, err)
	}
	var title, ask string
	_ = s.db.QueryRowContext(ctx, `SELECT title FROM inbox_items WHERE id = 'gmail-thread-a'`).Scan(&title)
	_ = s.db.QueryRowContext(ctx, `SELECT ask FROM inbox_triage WHERE item_id = 'gmail-thread-a'`).Scan(&ask)
	if !strings.HasPrefix(title, sealPrefix) || !strings.HasPrefix(ask, sealPrefix) {
		t.Fatalf("not sealed: %q %q", title, ask)
	}
	tr, _ := s.InboxTriageAll(ctx)
	if tr["gmail-thread-a"].Ask != "Sign the contract" {
		t.Fatalf("triage read: %+v", tr["gmail-thread-a"])
	}
	if n2, _ := s.SealExisting(ctx); n2 != 0 {
		t.Fatalf("second run sealed %d", n2)
	}
}
