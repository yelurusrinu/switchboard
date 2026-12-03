package store

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestPetBriefingIsClaimedOnceAPersonPerDay(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	ok1, _ := s.StartPetBriefing(ctx, "u", "2026-10-23", "morning")
	ok2, _ := s.StartPetBriefing(ctx, "u", "2026-10-23", "morning")
	other, _ := s.StartPetBriefing(ctx, "v", "2026-10-23", "morning")
	next, _ := s.StartPetBriefing(ctx, "u", "2026-10-24", "morning")
	if !ok1 || ok2 || !other || !next {
		t.Fatalf("claims: %v %v %v %v", ok1, ok2, other, next)
	}
	// Two windows at once: exactly one wins.
	var wins int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := s.StartPetBriefing(ctx, "race", "2026-10-25", "morning"); ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d claimed the same day at once", wins)
	}
}

func TestPetBriefingTextIsSealedAndANoShowIsFreed(t *testing.T) {
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	s := openTestStore(t)
	ctx := context.Background()
	_, _ = s.StartPetBriefing(ctx, "u", "2026-10-23", "morning")
	// Claimed but not written yet: not shown, and freed again when the write fails.
	if b, _ := s.LatestUnseenPetBriefing(ctx, "u"); b != nil {
		t.Fatalf("an empty claim was shown: %+v", b)
	}
	s.AbandonPetBriefing(ctx, "u", "2026-10-23")
	if ok, _ := s.StartPetBriefing(ctx, "u", "2026-10-23", "morning"); !ok {
		t.Fatal("a failed write kept the day from being tried again")
	}
	_ = s.FinishPetBriefing(ctx, "u", "2026-10-23", "Good morning, B. Meeting with Priya at 10.", `{"meetings":1}`)
	var raw string
	_ = s.db.QueryRow(`SELECT text FROM pet_briefing WHERE owner='u'`).Scan(&raw)
	if !strings.HasPrefix(raw, "enc1:") || strings.Contains(raw, "Priya") {
		t.Fatalf("stored in the clear: %q", raw)
	}
	// A day that has text is never freed, even by a later abandon.
	s.AbandonPetBriefing(ctx, "u", "2026-10-23")
	if b, _ := s.PetBriefingFor(ctx, "u", "2026-10-23"); b == nil || !strings.Contains(b.Text, "Priya") {
		t.Fatal("a finished briefing was removed")
	}
}

func TestPetBriefingSeenAndPerPerson(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	for _, who := range []string{"u", "v"} {
		_, _ = s.StartPetBriefing(ctx, who, "2026-10-23", "morning")
		_ = s.FinishPetBriefing(ctx, who, "2026-10-23", "hello "+who, "")
	}
	b, _ := s.LatestUnseenPetBriefing(ctx, "u")
	if b == nil || b.Text != "hello u" || b.Seen {
		t.Fatalf("%+v", b)
	}
	_ = s.MarkPetBriefingSeen(ctx, "u", "2026-10-23")
	if b, _ := s.LatestUnseenPetBriefing(ctx, "u"); b != nil {
		t.Fatalf("still unseen: %+v", b)
	}
	if b, _ := s.LatestUnseenPetBriefing(ctx, "v"); b == nil || b.Text != "hello v" {
		t.Fatalf("another person's seen mark changed mine: %+v", b)
	}
	_ = s.ReopenPetBriefing(ctx, "u", "2026-10-23")
	if b, _ := s.LatestUnseenPetBriefing(ctx, "u"); b == nil {
		t.Fatal("a remade briefing should show again")
	}
}

func TestPetBriefingMigrationIsRecorded(t *testing.T) {
	s := openTestStore(t)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = 38`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("migration 38 not recorded: %d %v", n, err)
	}
}
