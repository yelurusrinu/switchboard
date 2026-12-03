package insights

import (
	"testing"
	"time"
)

// The last message's timestamp is the answer, not the first.
func TestLastTurnAtReadsTheFinalMessage(t *testing.T) {
	dir := t.TempDir()
	writeSession(t, dir, "session_a_1_b",
		`{"role":"user","timestamp":"2026-08-29T23:12:18.650374Z"},`+
			`{"role":"assistant","timestamp":"2026-08-29T23:12:26.506975Z"}`)

	at, ok := Root{Dir: dir}.LastTurnAt("session_a_1_b")
	if !ok {
		t.Fatal("LastTurnAt reported no answer for a well-formed transcript")
	}
	want := time.Date(2026, 8, 29, 23, 12, 26, 506975000, time.UTC)
	if !at.Equal(want) {
		t.Errorf("LastTurnAt = %s, want %s", at, want)
	}
}

// "No answer" and "never" are different, and the caller must be able to tell:
// an unreadable file has to leave existing behaviour alone rather than being
// read as evidence a session is idle.
func TestLastTurnAtSaysNothingForAnUnusableFile(t *testing.T) {
	dir := t.TempDir()
	writeSession(t, dir, "session_b_1_b", "")

	if _, ok := (Root{Dir: dir}).LastTurnAt("session_b_1_b"); ok {
		t.Error("a transcript with no messages claimed to know the last turn")
	}
	if _, ok := (Root{Dir: dir}).LastTurnAt("session_missing_1_b"); ok {
		t.Error("a missing transcript claimed to know the last turn")
	}
	if _, ok := (Root{Dir: dir}).LastTurnAt("../../etc/passwd"); ok {
		t.Error("an unsafe id was not rejected")
	}
}

// Timestamps in a transcript are not in chronological order.
//
// Measured on an 11 MB session here: the final `"timestamp"` in byte order was
// 19:30:34 while the newest message was 23:45:11, because message content
// carries timestamps of its own. Reading the last match reported a session that
// was generating right then as four hours idle, which would have suppressed the
// running state for exactly the sessions it exists to show.
func TestLastTurnAtTakesTheNewestNotTheLast(t *testing.T) {
	dir := t.TempDir()
	writeSession(t, dir, "session_c_1_b",
		`{"role":"assistant","timestamp":"2026-08-29T23:45:11.791128Z",`+
			`"content":[{"type":"tool_result","timestamp":"2026-08-29T19:30:34.671881Z"}]}`)

	at, ok := Root{Dir: dir}.LastTurnAt("session_c_1_b")
	if !ok {
		t.Fatal("no answer for a well-formed transcript")
	}
	want := time.Date(2026, 8, 29, 23, 45, 11, 791128000, time.UTC)
	if !at.Equal(want) {
		t.Errorf("LastTurnAt = %s, want %s (the newest timestamp, not the last in the file)", at, want)
	}
}
