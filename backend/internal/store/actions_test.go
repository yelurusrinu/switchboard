package store

import (
	"context"
	"strings"
	"testing"
)

// Actions and what was observed hold names, addresses and message text: they
// are sealed at rest like the rest of the Inbox, and read back intact.
func TestCustomActionsSealedAtRest(t *testing.T) {
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	s := openTestStore(t)
	ctx := context.Background()
	a, err := s.SaveInboxCustomAction(ctx, InboxCustomAction{Name: "Document pendency", AddTo: []string{"simon@equal.in"}, AddCc: []string{"dhoorjati@equal.in"}, Text: "Ask Simon to check", Generate: true, Keywords: []string{"Pendency"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveInboxAction(ctx, InboxActionObservation{ItemID: "x", Mode: "reply", AddTo: []string{"simon@equal.in"}, Text: "secret words"}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT spec FROM inbox_actions`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var spec string
		_ = rows.Scan(&spec)
		if !strings.HasPrefix(spec, "enc1:") || strings.Contains(spec, "simon") {
			t.Fatalf("not sealed: %.60s", spec)
		}
		n++
	}
	if n != 2 {
		t.Fatalf("rows: %d", n)
	}
	got, err := s.InboxCustomAction(ctx, a.ID)
	if err != nil || got.Name != "Document pendency" || got.AddTo[0] != "simon@equal.in" || got.Keywords[0] != "pendency" {
		t.Fatalf("read back: %+v %v", got, err)
	}
}

// Words for matching skip boilerplate and short words.
func TestMessageWords(t *testing.T) {
	w := MessageWords("Dear Swapnali, Kindly check the DOCUMENT pendency status. Regards, Support https://x.com")
	joined := strings.Join(w, " ")
	for _, want := range []string{"document", "pendency", "status", "swapnali", "support"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in %v", want, w)
		}
	}
	for _, not := range []string{"dear", "kindly", "regards", "https", "the"} {
		for _, x := range w {
			if x == not {
				t.Fatalf("kept %s", not)
			}
		}
	}
}
