package inbox

import (
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func at(h, m int) string {
	return time.Date(2026, 11, 10, h, m, 0, 0, time.Local).UTC().Format(time.RFC3339)
}

// The thread reads like Slack's: "[10 Nov 10:12] Who: text", oldest first, one block per message, whatever order they
// were stored in, and the "what Dispatch saw" line last.
func TestWAThreadIsOneBlockPerMessageOldestFirst(t *testing.T) {
	msgs := []store.WAMessage{
		{Who: "You", Text: "On it", At: at(10, 20), HasTime: true},
		{Who: "Ravi", Text: "KYC file is pending", At: at(10, 15), HasTime: true},
		{Who: "Ravi", Text: "Can you check?", At: at(10, 16), HasTime: true},
	}
	got := WAThread(store.WAChat{Name: "Ops team"}, msgs)
	want := "[10 Nov 10:15] Ravi: KYC file is pending\n\n[10 Nov 10:16] Ravi: Can you check?\n\n[10 Nov 10:20] You: On it\n\n(This is what Dispatch saw"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("thread:\n%s", got)
	}
}

// A line with only a day ("Yesterday") shows the real date, not the word that is wrong tomorrow.
func TestWAThreadShowsADateNotYesterday(t *testing.T) {
	msgs := []store.WAMessage{{Who: "Mamtha", Text: "This was visible in RH", At: time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local).UTC().Format(time.RFC3339), HasTime: false}}
	got := WAThread(store.WAChat{}, msgs)
	if !strings.HasPrefix(got, "[9 Nov] Mamtha: This was visible in RH") || strings.Contains(got, "Yesterday") {
		t.Fatalf("got %q", got)
	}
}

// Before the first line is kept the item still shows the chat's latest line, cleaned.
func TestWAThreadFallsBackToTheLatestLine(t *testing.T) {
	got := WAThread(store.WAChat{Name: "HDFC war room", Preview: "7:24 AM Simon Equal: Sure @ Nat Equal", ShownAt: "7:24 AM", Sender: "Simon Equal"}, nil)
	if !strings.Contains(got, "Simon Equal:") || strings.Contains(got, "wds-ic") {
		t.Fatalf("got %q", got)
	}
}

// The thread parses back into messages in the Inbox the same way Slack's does: the format is "[when] who: body".
func TestWAThreadFormatMatchesWhatTheInboxParses(t *testing.T) {
	msgs := []store.WAMessage{{Who: "Ravi", Text: "line one\nline two: with a colon", At: at(10, 15), HasTime: true}}
	got := WAThread(store.WAChat{}, msgs)
	first := strings.SplitN(got, "\n\n(This is what", 2)[0]
	if first != "[10 Nov 10:15] Ravi: line one\nline two: with a colon" {
		t.Fatalf("got %q", first)
	}
}
