package store

import (
	"context"
	"strings"
	"testing"
)

func TestPetSentKeepsNewestFirstPerOwnerAndSealed(t *testing.T) {
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	s := openTestStore(t)
	ctx := context.Background()
	for _, txt := range []string{"first", "second"} {
		if err := s.AddPetSent(ctx, "u1", "sess_a", txt); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.AddPetSent(ctx, "u2", "sess_b", "someone else's")
	got, err := s.PetSentList(ctx, "u1", 10)
	if err != nil || len(got) != 2 || got[0].Text != "second" || got[1].Text != "first" || got[0].SessionID != "sess_a" {
		t.Fatalf("%+v %v", got, err)
	}
	var raw string
	_ = s.db.QueryRow(`SELECT text FROM pet_sent WHERE owner = 'u2'`).Scan(&raw)
	if !strings.HasPrefix(raw, "enc1:") || strings.Contains(raw, "someone") {
		t.Fatalf("stored in the clear: %q", raw)
	}
	for i := 0; i < petSentKeep+5; i++ {
		_ = s.AddPetSent(ctx, "u3", "s", "x")
	}
	if all, _ := s.PetSentList(ctx, "u3", 1000); len(all) != petSentKeep {
		t.Fatalf("kept %d", len(all))
	}
}
