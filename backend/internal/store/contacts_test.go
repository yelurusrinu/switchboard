package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestContactsLearnedFromMailAndRanked(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now()
	items := []InboxItem{
		{ID: "a", FullContent: "--- 1 ---\nFrom: \"Priya Raman\" <Priya@Acme.example>\nTo: me@equal.in\nCc: Dan <dan@acme.example>, notifications@github.com\n\nhi", SourceTime: now.Add(-48 * time.Hour)},
		{ID: "b", FullContent: "--- 1 ---\nFrom: Me <me@equal.in>\nTo: priya@acme.example, Prakash <prakash@vendor.in>\n\nok", SourceTime: now},
		{ID: "c", FullContent: "From: broken <<<\nTo: valid@x.io, garbage\n", SourceTime: now},
	}
	if err := st.LearnContacts(ctx, "mail", items, []string{"Me@Equal.in"}); err != nil {
		t.Fatal(err)
	}
	// Learning the same mail again does not inflate counts.
	_ = st.LearnContacts(ctx, "mail", items, []string{"me@equal.in"})
	if n := st.ContactCount(ctx); n != 4 {
		t.Fatalf("known %d, want 4 (priya, dan, prakash, valid; not me, not notifications@)", n)
	}
	got, _ := st.SearchContacts(ctx, "pr", 5)
	if len(got) != 2 || got[0].Email != "priya@acme.example" || got[0].Name != "Priya Raman" || got[0].SentTo != 1 || got[0].Seen != 2 {
		t.Fatalf("pr: %+v", got)
	}
	if got, _ := st.SearchContacts(ctx, "raman", 5); len(got) != 1 || got[0].Email != "priya@acme.example" {
		t.Fatalf("by surname: %+v", got)
	}
	if got, _ := st.SearchContacts(ctx, "acme", 5); len(got) != 2 {
		t.Fatalf("by domain: %+v", got)
	}
	// A list seen often but never written to ranks below a person you write to.
	var many []InboxItem
	for i := 0; i < 120; i++ {
		many = append(many, InboxItem{ID: "l" + string(rune('a'+i%26)) + string(rune('a'+i/26)), FullContent: "From: x@y.io\nTo: me@equal.in\nCc: sandbox-alerts@equal.in\n", SourceTime: now})
	}
	for i := 0; i < 5; i++ {
		many = append(many, InboxItem{ID: "s" + string(rune('a'+i)), FullContent: "From: me@equal.in\nTo: \"Sana K\" <sana@equal.in>\n", SourceTime: now})
	}
	_ = st.LearnContacts(ctx, "mail", many, []string{"me@equal.in"})
	if got, _ := st.SearchContacts(ctx, "sa", 2); len(got) != 2 || got[0].Email != "sana@equal.in" {
		t.Fatalf("written-to first: %+v", got)
	}
	if got, _ := st.SearchContacts(ctx, "  ", 5); len(got) != 0 {
		t.Fatal("empty query")
	}
	if got, _ := st.SearchContacts(ctx, "%", 5); len(got) != 0 {
		t.Fatal("wildcard must be literal")
	}
}
