package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func seen(t *testing.T, st *Store, chat string, c WAChat) bool {
	t.Helper()
	c.Name = chat
	changed, err := st.WAApply(context.Background(), waSnap([]WAChat{c}, chat), []string{chat})
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func bodies(t *testing.T, st *Store, chat string) []string {
	t.Helper()
	ms, err := st.WAMessages(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Who+": "+m.Text)
	}
	return out
}

// The point of the history: each new latest line seen in the list is a message of the thread, so the thread GROWS as
// messages arrive instead of being only the last one.
func TestWAEachNewLineJoinsTheThread(t *testing.T) {
	st := openTestStore(t)
	seen(t, st, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", Unread: 1, ShownAt: "10:15 AM"})
	seen(t, st, "Ops team", WAChat{Preview: "Can you check?", Sender: "Ravi", Unread: 2, ShownAt: "10:16 AM"})
	seen(t, st, "Ops team", WAChat{Preview: "On it", FromMe: true, ShownAt: "10:20 AM"})
	got := bodies(t, st, "Ops team")
	want := []string{"Ravi: KYC file is pending", "Ravi: Can you check?", "You: On it"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("thread = %v, want %v", got, want)
	}
}

// The unread badge moving, or the same line read again, is not a new message.
func TestWAAReadingTheSameLineAgainAddsNothing(t *testing.T) {
	st := openTestStore(t)
	seen(t, st, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", Unread: 1, ShownAt: "10:15 AM"})
	for i := 0; i < 3; i++ {
		seen(t, st, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", Unread: 1 + i, ShownAt: "10:15 AM"})
	}
	seen(t, st, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", Unread: 0, ShownAt: "10:15 AM"})
	if got := bodies(t, st, "Ops team"); len(got) != 1 {
		t.Fatalf("one line read many times must stay one message: %v", got)
	}
}

// The same words twice, said twice, are two messages when WhatsApp shows a different time for each.
func TestWASameWordsAtAnotherTimeAreAnotherMessage(t *testing.T) {
	st := openTestStore(t)
	seen(t, st, "Ops team", WAChat{Preview: "ok", Sender: "Ravi", ShownAt: "10:15 AM"})
	seen(t, st, "Ops team", WAChat{Preview: "Please send the file", Sender: "Ravi", ShownAt: "10:30 AM"})
	seen(t, st, "Ops team", WAChat{Preview: "ok", Sender: "Ravi", ShownAt: "11:02 AM"})
	if got := bodies(t, st, "Ops team"); len(got) != 3 {
		t.Fatalf("want 3 messages, got %v", got)
	}
}

// A line that was on screen while the chat was open is the same message when it is later seen in the list: the open copy
// (with its real time) is kept and the list copy is not added or is removed.
func TestWAOpenAndListCopiesOfOneMessageAreOne(t *testing.T) {
	loc := time.Local
	waNow = func() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, loc) }
	defer func() { waNow = time.Now }()
	ctx := context.Background()
	// The open chat prints a full date; the list prints only the clock for today. Today is 20 Nov (unambiguous: day > 12).
	open := func() WASnapshot {
		s := waSnap(nil, "Ops team")
		s.Open = &struct {
			Name     string      `json:"name"`
			Messages []WAMessage `json:"messages"`
		}{Name: "Ops team", Messages: []WAMessage{{Who: "Ravi", When: "10:15 AM, 20/11/2026", Text: "KYC file is pending"}}}
		return s
	}
	// List first, then the open chat shows the same words with their real time.
	st := openTestStore(t)
	seen(t, st, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", ShownAt: "10:15 AM"})
	if _, err := st.WAApply(ctx, open(), []string{"Ops team"}); err != nil {
		t.Fatal(err)
	}
	if got := bodies(t, st, "Ops team"); len(got) != 1 {
		t.Fatalf("list copy then open copy: want 1, got %v", got)
	}
	ms, _ := st.WAMessages(ctx, "Ops team")
	if ms[0].Src != "open" || !ms[0].HasTime {
		t.Fatalf("the open copy (real time) should be the one kept: %+v", ms[0])
	}
	// Open first, then the list shows it as the latest line.
	st2 := openTestStore(t)
	if _, err := st2.WAApply(ctx, open(), []string{"Ops team"}); err != nil {
		t.Fatal(err)
	}
	seen(t, st2, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", ShownAt: "10:15 AM"})
	if got := bodies(t, st2, "Ops team"); len(got) != 1 {
		t.Fatalf("open copy then list copy: want 1, got %v", got)
	}
	// The same words said again later the same day are another message, and the open copy does not swallow them.
	seen(t, st2, "Ops team", WAChat{Preview: "KYC file is pending", Sender: "Ravi", ShownAt: "11:40 AM"})
	if got := bodies(t, st2, "Ops team"); len(got) != 2 {
		t.Fatalf("same words at 11:40 are a new message: %v", got)
	}
}

// "typing..." and a draft are not messages.
func TestWATypingIsNotAMessage(t *testing.T) {
	st := openTestStore(t)
	seen(t, st, "Ops team", WAChat{Preview: "hello", Sender: "Ravi", ShownAt: "10:15 AM"})
	seen(t, st, "Ops team", WAChat{Preview: "Ravi is typing…", Sender: "", ShownAt: "10:16 AM"})
	if got := bodies(t, st, "Ops team"); len(got) != 1 {
		t.Fatalf("typing must not be kept: %v", got)
	}
}

// A line read with the old reader's leftovers (icon names, the time in front) is the same line as the clean reading: it
// must not be a "new message" that brings a done chat back.
func TestWAAnOldReadingOfALineIsNotNews(t *testing.T) {
	st := openTestStore(t)
	changed := seen(t, st, "Ops team", WAChat{Preview: "Yesterday wds-ic-read Sure ma'am", ShownAt: "Yesterday", FromMe: true})
	if !changed {
		t.Fatal("first sight is a change")
	}
	if changed := seen(t, st, "Ops team", WAChat{Preview: "Sure ma'am", ShownAt: "Yesterday", FromMe: true}); changed {
		t.Fatal("the same line read cleanly is not news")
	}
	got := bodies(t, st, "Ops team")
	if len(got) != 1 || got[0] != "You: Sure ma'am" {
		t.Fatalf("icon names and the time must not be in the kept line: %v", got)
	}
}

func TestWAResolveTimes(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+1800)
	ref := time.Date(2026, 11, 10, 12, 0, 0, 0, loc) // a Tuesday
	cases := []struct {
		in      string
		want    string
		hasTime bool
		ok      bool
	}{
		{"10:15 AM", "2026-11-10 10:15", true, true},
		{"12:05 AM", "2026-11-10 00:05", true, true},
		{"12:05 PM", "2026-11-10 12:05", true, true},
		{"7:24 pm", "2026-11-10 19:24", true, true},
		{"18:30", "2026-11-10 18:30", true, true},
		{"Yesterday", "2026-11-09 00:00", false, true},
		{"Monday", "2026-11-09 00:00", false, true},
		{"Tuesday", "2026-11-03 00:00", false, true}, // a week ago, not today
		{"Saturday", "2026-11-07 00:00", false, true},
		{"11/5/2026", "2026-11-05 00:00", false, true},
		{"10:15 AM, 11/5/2026", "2026-11-05 10:15", true, true},
		{"5/11/2026", "2026-11-05 00:00", false, true}, // day first: only a day-first reading is a date in the past
		{"13/5/2026", "2026-05-13 00:00", false, true},
		{"Typing…", "", false, false},
		{"", "", false, false},
	}
	for _, c := range cases {
		got, has, ok := waResolve(c.in, ref)
		if ok != c.ok || (ok && (got.Format("2006-01-02 15:04") != c.want || has != c.hasTime)) {
			t.Errorf("%q = %v %v %v, want %s %v %v", c.in, got.Format("2006-01-02 15:04"), has, ok, c.want, c.hasTime, c.ok)
		}
	}
}

func TestWACleanLine(t *testing.T) {
	for in, want := range map[string]string{
		"Yesterday wds-ic-read You: Sure ma'am":                             "Sure ma'am",
		"wds-ic-delivered Thanks":                                           "Thanks",
		"RITM7916841 - can you please check this. @ Siddu HDFC ic-push-pin": "RITM7916841 - can you please check this. @ Siddu HDFC",
		"status-quo is fine":                                                "status-quo is fine",
		"the ic-card was lost":                                              "the ic-card was lost",
		"Sure ma'am":                                                        "Sure ma'am",
		"":                                                                  "",
	} {
		if got := waCleanLine(in, "Yesterday"); got != want {
			t.Errorf("waCleanLine(%q) = %q, want %q", in, got, want)
		}
	}
}
