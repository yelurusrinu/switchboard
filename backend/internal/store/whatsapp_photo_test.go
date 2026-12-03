package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// A tiny JPEG-looking payload: the store only checks the data address, its size, and gives the bytes back unchanged.
var waJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 300)...)

func waPhotoURL(b []byte) string { return waImagePrefix + base64.StdEncoding.EncodeToString(b) }

func waOpenSnap(name string, msgs ...WAMessage) WASnapshot {
	s := waSnap(nil, name)
	s.Open = &struct {
		Name     string      `json:"name"`
		Messages []WAMessage `json:"messages"`
	}{Name: name, Messages: msgs}
	return s
}

func TestWAPhotoKeptServedAndSealed(t *testing.T) {
	st := openTestStore(t)
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	ctx := context.Background()
	snap := waOpenSnap("Ops", WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Text: "see this", Photo: true, Image: waPhotoURL(waJPEG)})
	if _, err := st.WAApply(ctx, snap, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	if len(msgs) != 1 || !msgs[0].Photo || msgs[0].Key == "" || msgs[0].Text != "see this" {
		t.Fatalf("the photo message: %+v", msgs)
	}
	if msgs[0].Image != "" {
		t.Fatal("a thread must not carry the picture's bytes")
	}
	got, err := st.WAPhoto(ctx, "Ops", msgs[0].Key)
	if err != nil || !bytes.Equal(got, waJPEG) {
		t.Fatalf("the preview came back different: %v", err)
	}
	// Not another chat's key.
	if _, err := st.WAPhoto(ctx, "Family", msgs[0].Key); err == nil {
		t.Fatal("a photo was served for the wrong chat")
	}
	// Sealed at rest like the words (a plain data: address must not be in the file when sealing is on).
	var raw string
	_ = st.db.QueryRow(`SELECT image FROM wa_messages WHERE chat = 'Ops'`).Scan(&raw)
	if raw == "" || strings.HasPrefix(raw, "data:") || strings.Contains(raw, "base64,/9j") {
		t.Fatalf("the preview is stored in the clear: %.40q", raw)
	}
}

func TestWAPhotoWithNoWordsIsKeptAndTwoInOneMinuteAreTwo(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	a, b := append([]byte{0xFF, 0xD8, 1}, waJPEG...), append([]byte{0xFF, 0xD8, 2}, waJPEG...)
	snap := waOpenSnap("Ops",
		WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Photo: true, Image: waPhotoURL(a)},
		WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Photo: true, Image: waPhotoURL(b)},
	)
	for i := 0; i < 2; i++ { // the same look twice adds nothing
		if _, err := st.WAApply(ctx, snap, []string{"Ops"}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	if len(msgs) != 2 {
		t.Fatalf("two photos in the same minute: %d kept", len(msgs))
	}
	g1, _ := st.WAPhoto(ctx, "Ops", msgs[0].Key)
	g2, _ := st.WAPhoto(ctx, "Ops", msgs[1].Key)
	if bytes.Equal(g1, g2) || !bytes.Equal(g1, a) || !bytes.Equal(g2, b) {
		t.Fatal("the two photos were mixed up")
	}
}

func TestWAPhotoPreviewArrivesLaterAndIsOnlyFilledOnce(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	first := waOpenSnap("Ops", WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Text: "look", Photo: true}) // still being drawn
	if _, err := st.WAApply(ctx, first, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	if len(msgs) != 1 || !msgs[0].Photo || msgs[0].Key != "" {
		t.Fatalf("a photo with no preview yet: %+v", msgs)
	}
	later := waOpenSnap("Ops", WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Text: "look", Photo: true, Image: waPhotoURL(waJPEG)})
	changed, err := st.WAApply(ctx, later, []string{"Ops"})
	if err != nil || !changed {
		t.Fatalf("filling the preview in is a change a person sees: %v %v", changed, err)
	}
	msgs, _ = st.WAMessages(ctx, "Ops")
	if len(msgs) != 1 || msgs[0].Key == "" {
		t.Fatalf("after the preview came: %+v", msgs)
	}
	other := append([]byte{0xFF, 0xD8, 9}, waJPEG...)
	if _, err := st.WAApply(ctx, waOpenSnap("Ops", WAMessage{Who: "Ravi", When: "10:15 AM, 11/19/2026", Text: "look", Photo: true, Image: waPhotoURL(other)}), []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.WAPhoto(ctx, "Ops", msgs[0].Key)
	if !bytes.Equal(got, waJPEG) {
		t.Fatal("a later look replaced the preview that was already kept")
	}
}

func TestWAPhotoRefusesWhatIsNotAJPEGOrIsTooBigAndNothingForUnpickedChats(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	big := waPhotoURL(bytes.Repeat([]byte{1}, waImageMax)) // larger than the cap once encoded
	snap := waOpenSnap("Ops",
		WAMessage{Who: "A", When: "1:00 PM, 11/19/2026", Text: "html", Photo: true, Image: "data:text/html;base64,PHNjcmlwdD4="},
		WAMessage{Who: "B", When: "1:01 PM, 11/19/2026", Text: "svg", Photo: true, Image: "data:image/svg+xml;base64,PHN2Zz4="},
		WAMessage{Who: "C", When: "1:02 PM, 11/19/2026", Text: "big", Photo: true, Image: big},
	)
	if _, err := st.WAApply(ctx, snap, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	if len(msgs) != 3 {
		t.Fatalf("the words are kept whatever the picture was: %d", len(msgs))
	}
	for _, m := range msgs {
		if m.Key != "" {
			t.Fatalf("%q kept a preview that is not a small JPEG", m.Text)
		}
	}
	// A chat that was not picked keeps nothing, not even a photo.
	if _, err := st.WAApply(ctx, waOpenSnap("Family", WAMessage{Who: "M", When: "1:00 PM, 11/19/2026", Photo: true, Image: waPhotoURL(waJPEG)}), []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Family'`).Scan(&n)
	if n != 0 {
		t.Fatal("a photo of an unpicked chat was kept")
	}
}

func TestWAPhotoOnlyTheNewestPreviewsAreKeptAndClearForgetsThem(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	var msgs []WAMessage
	for i := 0; i < waImagesKept+5; i++ {
		msgs = append(msgs, WAMessage{Who: "R", When: "9:" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + " AM, 11/19/2026", Photo: true, Text: "p", Image: waPhotoURL(append([]byte{0xFF, 0xD8, byte(i)}, waJPEG...))})
	}
	if _, err := st.WAApply(ctx, waOpenSnap("Ops", msgs...), []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	var held int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Ops' AND image <> ''`).Scan(&held)
	var all int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Ops' AND photo = 1`).Scan(&all)
	if held != waImagesKept || all != waImagesKept+5 {
		t.Fatalf("previews held %d (want %d), photo messages %d (want %d)", held, waImagesKept, all, waImagesKept+5)
	}
	if err := st.WAClear(ctx); err != nil {
		t.Fatal(err)
	}
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages`).Scan(&held)
	if held != 0 {
		t.Fatal("disconnecting left photos behind")
	}
}

// WhatsApp's "Loading..." bubble (a photo being drawn) is never kept, and one kept by an earlier version is not shown.
func TestWALoadingPlaceholderIsNotAMessage(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	snap := waOpenSnap("Ops",
		WAMessage{Who: "R", When: "1:00 PM, 11/19/2026", Text: "before"},
		WAMessage{Who: "R", When: "1:01 PM, 11/19/2026", Text: "Loading..."},
		WAMessage{Who: "R", When: "1:02 PM, 11/19/2026", Text: "Loading\u2026"},
		WAMessage{Who: "R", When: "1:03 PM, 11/19/2026", Text: "Loading the file now"},
	)
	if _, err := st.WAApply(ctx, snap, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	var stored int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Ops'`).Scan(&stored)
	if stored != 2 {
		t.Fatalf("a placeholder was written to the database: %d rows", stored)
	}
	// An older version stored one.
	if _, err := st.db.Exec(`INSERT INTO wa_messages (chat, mkey, who, shown_at, body, from_me, seen_at, src) VALUES ('Ops', 'old', 'R', '1:04 PM', 'Loading...', 0, 'x', 'open')`); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	var got []string
	for _, m := range msgs {
		got = append(got, m.Text)
	}
	if len(got) != 2 || got[0] != "before" || got[1] != "Loading the file now" {
		t.Fatalf("messages: %q", got)
	}
}

// The latest line seen in the chat list ("Yesterday", a day only) and the same message read from the open chat (with its time)
// are one message. At 10:33 PM in India the UTC date is already the next day, which used to make them two.
func TestWAListCopyAndOpenCopyAcrossMidnightUTCAreOne(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("IST", 5*3600+1800)
	defer func() { time.Local = old }()
	waNow = func() time.Time { return time.Date(2026, 11, 20, 0, 22, 0, 0, time.Local) }
	defer func() { waNow = time.Now }()
	st := openTestStore(t)
	ctx := context.Background()
	list := waSnap([]WAChat{{Name: "Ops", Preview: "competing against servicenow", Sender: "Nat", ShownAt: "Yesterday"}}, "Ops")
	if _, err := st.WAApply(ctx, list, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	open := waOpenSnap("Ops", WAMessage{Who: "Nat", When: "10:33 PM, 11/19/2026", Text: "competing against servicenow"})
	// A pair an older version left behind: the open copy is already stored, and the list copy is still there beside it.
	if _, err := st.WAApply(ctx, open, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO wa_messages (chat, mkey, who, shown_at, body, from_me, seen_at, msg_at, has_time, src) VALUES ('Ops', 'leftover', 'Nat', 'Yesterday', 'competing against servicenow', 0, 'x', '2026-11-18T18:30:00Z', 0, 'list')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // and a second look changes nothing, and cleans up a pair an older version left
		if _, err := st.WAApply(ctx, open, []string{"Ops"}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	if len(msgs) != 1 || msgs[0].Src != "open" {
		t.Fatalf("the same message is kept %d times: %+v", len(msgs), msgs)
	}
}

// A reply was once stored as the replier saying the message they quoted. The fixed reader sends the quote with the reply, and the
// wrong row goes: only that row, and only for that sender and minute.
func TestWAReplyRemovesTheRowThatTookItsQuoteForSomethingSaid(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	when := "9:16 AM, 11/20/2026"
	old := waOpenSnap("Ops",
		WAMessage{Who: "Nat", When: when, Text: "https://neo.work/"}, // the misread reply
		WAMessage{Who: "Nat", When: when, Text: "a different thing Nat said in that minute"},
		WAMessage{Who: "Ravi", When: when, Text: "https://neo.work/"},                 // someone else really said it
		WAMessage{Who: "Nat", When: "7:11 AM, 11/20/2026", Text: "https://neo.work/"}, // Nat really sent it earlier, at another time
	)
	if _, err := st.WAApply(ctx, old, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	fixed := waOpenSnap("Ops", WAMessage{Who: "Nat", When: when, Text: "Sure, will check", Quote: "https://neo.work/"})
	if _, err := st.WAApply(ctx, fixed, []string{"Ops"}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := st.WAMessages(ctx, "Ops")
	var got []string
	for _, m := range msgs {
		got = append(got, m.Who+": "+m.Text)
	}
	want := map[string]bool{"Nat: a different thing Nat said in that minute": true, "Ravi: https://neo.work/": true, "Nat: Sure, will check": true, "Nat: https://neo.work/": true}
	if len(got) != 4 {
		t.Fatalf("messages: %q", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("unexpected %q in %q", g, got)
		}
	}
	// The quote itself is never kept.
	var n int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM wa_messages WHERE chat = 'Ops' AND body = 'https://neo.work/' AND who = 'Nat'`).Scan(&n)
	if n != 1 {
		t.Fatalf("Nat should have exactly one https://neo.work/ (the one at 7:11 AM), has %d", n)
	}
}
