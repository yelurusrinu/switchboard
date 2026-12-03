package store

import (
	"context"
	"testing"
	"time"
)

func TestDemoInboxSeedIdempotentAndPurge(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, _, err := s.UpsertInboxItems(ctx, "gmail", []InboxItem{{ID: "g1", Title: "real", SourceTime: time.Now().UTC()}}, true); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM inbox_items`).Scan(&n)
		return n
	}
	if err := s.SeedDemoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	first := count()
	if first < 25 {
		t.Fatalf("seeded %d", first)
	}
	if err := s.SeedDemoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	if count() != first {
		t.Fatalf("reseed changed count %d -> %d", first, count())
	}
	conns, _ := s.InboxIntegrations(ctx)
	for _, c := range conns {
		if !IsDemoConn(c.Config) {
			t.Fatalf("unexpected real conn %s", c.Source)
		}
	}
	if len(conns) != len(demoConns) {
		t.Fatalf("conns %d", len(conns))
	}
	if _, err := s.PurgeDemoInbox(ctx); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatalf("after purge %d", count())
	}
}
