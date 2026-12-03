package store

import (
	"context"
	"strings"
	"testing"
)

func waSnap(chats []WAChat, names ...string) WASnapshot {
	return WASnapshot{State: "ready", Names: names, Rows: len(names), Chats: chats}
}

// Only picked chats are kept. The names of the rest are kept (so they can be picked), their text never is.
func TestWAKeepsOnlyPickedChats(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	snap := waSnap([]WAChat{
		{Name: "Ops team", Preview: "KYC pending", Sender: "Ravi", Unread: 2},
		{Name: "Family", Preview: "dinner at 8?", Sender: "Mom", Unread: 1},
	}, "Ops team", "Family")
	changed, err := st.WAApply(ctx, snap, []string{"Ops team"})
	if err != nil || !changed {
		t.Fatalf("apply: %v %v", changed, err)
	}
	chats, _ := st.WAChats(ctx)
	if len(chats) != 1 || chats[0].Name != "Ops team" || chats[0].Preview != "KYC pending" || chats[0].Sender != "Ravi" || chats[0].Unread != 2 {
		t.Fatalf("kept: %+v", chats)
	}
	seen, _ := st.WASeenChats(ctx)
	if len(seen) != 2 || seen[0] != "Family" || seen[1] != "Ops team" {
		t.Fatalf("names seen (sorted, for the picker): %v", seen)
	}
	// Nothing about the unpicked chat's text is anywhere in the database.
	var n int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_chat WHERE name = 'Family'`).Scan(&n)
	var m int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Family'`).Scan(&m)
	if n != 0 || m != 0 {
		t.Fatalf("text of a chat that was not picked was kept (%d, %d)", n, m)
	}
}

func TestWAMessagesOnlyForAPickedOpenChatAndNotTwice(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	open := func(name string) WASnapshot {
		s := waSnap(nil, name)
		s.Open = &struct {
			Name     string      `json:"name"`
			Messages []WAMessage `json:"messages"`
		}{Name: name, Messages: []WAMessage{
			{Who: "Ravi", When: "10:15 AM", Text: "KYC pending"},
			{Who: "x", When: "10:20 AM", Text: "On it", FromMe: true},
		}}
		return s
	}
	if _, err := st.WAApply(ctx, open("Family"), []string{"Ops team"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := st.WAMessages(ctx, "Family"); len(m) != 0 {
		t.Fatalf("messages of an unpicked chat were kept: %+v", m)
	}
	changed, _ := st.WAApply(ctx, open("Ops team"), []string{"Ops team"})
	m, _ := st.WAMessages(ctx, "Ops team")
	if !changed || len(m) != 2 || m[0].Who != "Ravi" || m[1].Who != "You" || !m[1].FromMe {
		t.Fatalf("messages: %v %+v", changed, m)
	}
	// The same look again adds nothing and is not news.
	changed, _ = st.WAApply(ctx, open("Ops team"), []string{"Ops team"})
	if m, _ = st.WAMessages(ctx, "Ops team"); changed || len(m) != 2 {
		t.Fatalf("a repeat look: %v %d", changed, len(m))
	}
}

// What counts as news: a new line or more unread. Reading it on the phone (unread goes down) is not.
func TestWAChangedMeansNewsNotNoise(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	pick := []string{"Ops team"}
	one := func(preview string, unread int) WASnapshot {
		return waSnap([]WAChat{{Name: "Ops team", Preview: preview, Sender: "Ravi", Unread: unread}}, "Ops team")
	}
	if c, _ := st.WAApply(ctx, one("a", 1), pick); !c {
		t.Fatal("first sight is news")
	}
	if c, _ := st.WAApply(ctx, one("a", 1), pick); c {
		t.Fatal("the same look is not news")
	}
	if c, _ := st.WAApply(ctx, one("b", 2), pick); !c {
		t.Fatal("a new line is news")
	}
	if c, _ := st.WAApply(ctx, one("b", 0), pick); c {
		t.Fatal("reading it on the phone is not news")
	}
	if c, _ := st.WAApply(ctx, one("b", 3), pick); !c {
		t.Fatal("more unread is news")
	}
}

func TestWAUnpickedChatIsForgotten(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	s := waSnap([]WAChat{{Name: "Ops team", Preview: "x"}}, "Ops team")
	s.Open = &struct {
		Name     string      `json:"name"`
		Messages []WAMessage `json:"messages"`
	}{Name: "Ops team", Messages: []WAMessage{{Who: "R", Text: "hi", When: "1"}}}
	_, _ = st.WAApply(ctx, s, []string{"Ops team"})
	_, _ = st.WAApply(ctx, waSnap(nil, "Ops team"), []string{}) // no longer picked
	if c, _ := st.WAChats(ctx); len(c) != 0 {
		t.Fatalf("an unpicked chat was kept: %+v", c)
	}
	if m, _ := st.WAMessages(ctx, "Ops team"); len(m) != 0 {
		t.Fatalf("its messages were kept: %+v", m)
	}
}

func TestWAMessageCapAndTextCapAndClear(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	s := waSnap(nil, "Ops team")
	var msgs []WAMessage
	for i := 0; i < waMessagesMax+25; i++ {
		msgs = append(msgs, WAMessage{Who: "R", When: "t" + string(rune('A'+i%26)) + strings.Repeat("x", i), Text: "line " + strings.Repeat("y", i)})
	}
	s.Open = &struct {
		Name     string      `json:"name"`
		Messages []WAMessage `json:"messages"`
	}{Name: "Ops team", Messages: msgs}
	_, _ = st.WAApply(ctx, s, []string{"Ops team"})
	if m, _ := st.WAMessages(ctx, "Ops team"); len(m) != waMessagesMax {
		t.Fatalf("kept %d, want %d", len(m), waMessagesMax)
	}
	long := strings.Repeat("z", waTextMax+500)
	_, _ = st.WAApply(ctx, waSnap([]WAChat{{Name: "Ops team", Preview: long}}, "Ops team"), []string{"Ops team"})
	if c, _ := st.WAChats(ctx); len(c) != 1 || len([]rune(c[0].Preview)) != waTextMax {
		t.Fatalf("preview not capped")
	}
	if err := st.WAClear(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.WAChats(ctx); len(c) != 0 {
		t.Fatal("clear left chats")
	}
	if n, _ := st.WASeenChats(ctx); len(n) != 0 {
		t.Fatal("clear left names")
	}
}

// What is stored is sealed, not plain.
func TestWATextIsSealedAtRest(t *testing.T) {
	st := openTestStore(t)
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	ctx := context.Background()
	_, _ = st.WAApply(ctx, waSnap([]WAChat{{Name: "Ops team", Preview: "secret plan", Sender: "Ravi"}}, "Ops team"), []string{"Ops team"})
	var raw string
	_ = st.db.QueryRow(`SELECT preview FROM wa_chat WHERE name = 'Ops team'`).Scan(&raw)
	if raw == "" || strings.Contains(raw, "secret") {
		t.Fatalf("stored in the clear: %q", raw)
	}
	if c, _ := st.WAChats(ctx); len(c) != 1 || c[0].Preview != "secret plan" {
		t.Fatalf("read back: %+v", c)
	}
}

// The text of a chat that was not picked is never WRITTEN, not even for a moment: the guard is at the write, so it does
// not depend on a clean-up afterwards. A database trigger sees every insert, including ones a later delete would hide.
func TestWAWritesNothingForAnUnpickedChat(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE TABLE wa_audit (tbl TEXT, name TEXT)`,
		`CREATE TRIGGER wa_chat_ins AFTER INSERT ON wa_chat BEGIN INSERT INTO wa_audit VALUES ('wa_chat', NEW.name); END`,
		`CREATE TRIGGER wa_msg_ins AFTER INSERT ON wa_messages BEGIN INSERT INTO wa_audit VALUES ('wa_messages', NEW.chat); END`,
	} {
		if _, err := st.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	s := waSnap([]WAChat{{Name: "Family", Preview: "dinner at 8?", Sender: "Mom", Unread: 1}}, "Family")
	s.Open = &struct {
		Name     string      `json:"name"`
		Messages []WAMessage `json:"messages"`
	}{Name: "Family", Messages: []WAMessage{{Who: "Mom", When: "9:00", Text: "dinner at 8?"}}}
	if _, err := st.WAApply(ctx, s, []string{"Ops team"}); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_audit WHERE name = 'Family'`).Scan(&n)
	if n != 0 {
		t.Fatalf("an unpicked chat was written %d time(s) before being cleaned up", n)
	}
}
