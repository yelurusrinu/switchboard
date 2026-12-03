package claudecode

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

/**
 * Against the real CLI: the package is a claim about how Claude Code behaves,
 * and only the CLI can confirm it.
 *
 * Off by default. This spends real API credit and takes tens of seconds, so
 * having it run on every `go test ./...` would quietly bill anyone who touched
 * this repository. Run it deliberately:
 *
 *   CLAUDE_LIVE_TEST=1 go test ./internal/claudecode -run TestLive
 */
func TestLiveSendAndResume(t *testing.T) {
	if os.Getenv("CLAUDE_LIVE_TEST") == "" {
		t.Skip("set CLAUDE_LIVE_TEST=1 to run against the real CLI (spends API credit)")
	}
	if !Available() {
		t.Skip("claude is not installed")
	}
	dir, err := os.MkdirTemp("", "cc-live")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	session := NewSession(uuid.NewString(), dir)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	var streamed []string
	turn, err := session.Send(ctx, "Reply with exactly: alpha", func(e Event) {
		streamed = append(streamed, e.Kind)
	})
	if err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if !strings.Contains(turn.Reply, "alpha") {
		t.Errorf("reply = %q, want it to contain alpha", turn.Reply)
	}
	if turn.Cost <= 0 {
		t.Errorf("cost = %v, want the result frame's cost", turn.Cost)
	}
	t.Logf("turn 1: reply=%q cost=%v events=%v", turn.Reply, turn.Cost, streamed)

	// Resume: the second turn must see the first, which is the whole point of
	// owning the session id.
	second, err := session.Send(ctx, "What word did you just say? Reply with only that word.", nil)
	if err != nil {
		t.Fatalf("second turn: %v", err)
	}
	if !strings.Contains(strings.ToLower(second.Reply), "alpha") {
		t.Errorf("resumed reply = %q, want it to recall alpha", second.Reply)
	}
	t.Logf("turn 2: reply=%q", second.Reply)

	// The transcript must be readable from disk, which is how the Manager shows
	// history for a session it did not run itself.
	messages, err := Transcript(dir, session.ID)
	if err != nil {
		t.Fatalf("transcript: %v", err)
	}
	if len(messages) < 2 {
		t.Errorf("transcript has %d messages, want at least the two turns", len(messages))
	}
	for _, m := range messages {
		t.Logf("  %s: %.60s", m.Role, m.Text)
	}
}

// The transcript path must survive a symlinked working directory.
//
// On macOS /tmp is a link to /private/tmp, and the CLI slugs the resolved path.
// Deriving from the unresolved one read as an empty conversation for a session
// that was sitting on disk, which is how this was found.
func TestTranscriptPathResolvesSymlinks(t *testing.T) {
	got, err := TranscriptPath("/tmp/example", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if want := "-private-tmp-example"; !strings.Contains(got, want) {
		t.Errorf("path = %q, want it to contain the resolved slug %q", got, want)
	}
}

/**
 * The chosen model reaches the subprocess.
 *
 * The unit tests prove the value is remembered; only the CLI can prove it is
 * acted on. Asking the model to name itself is the one question whose answer
 * differs per model, so it is the only honest check that `--model` was passed
 * rather than silently dropped.
 *
 * Off by default with the rest of the live suite: this spends real credit.
 */
func TestLiveModelSelectionTakesEffect(t *testing.T) {
	if os.Getenv("CLAUDE_LIVE_TEST") == "" {
		t.Skip("set CLAUDE_LIVE_TEST=1 to run against the real CLI (spends API credit)")
	}
	if !Available() {
		t.Skip("claude is not installed")
	}
	dir, err := os.MkdirTemp("", "cc-model")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	session := NewSession(uuid.NewString(), dir)
	if err := session.SetModel("haiku"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	turn, err := session.Send(ctx, "Which model are you? Answer with the model family only.", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	answer := strings.ToLower(turn.Reply)
	if !strings.Contains(answer, "haiku") {
		t.Errorf("asked haiku to name itself and it said %q; --model may not have been passed", turn.Reply)
	}
}

/**
 * The house style reaches the model.
 *
 * The unit tests prove the flag is assembled; only the CLI can prove the model
 * was actually told. Asking for a status line and looking for an emoji is the
 * cheapest question whose answer differs with and without the instruction.
 *
 * Off by default with the rest of the live suite: this spends real credit.
 */
func TestLiveHouseStyleReachesTheModel(t *testing.T) {
	if os.Getenv("CLAUDE_LIVE_TEST") == "" {
		t.Skip("set CLAUDE_LIVE_TEST=1 to run against the real CLI (spends API credit)")
	}
	if !Available() {
		t.Skip("claude is not installed")
	}
	dir, err := os.MkdirTemp("", "cc-style")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)

	SetHouseStyle(ExpressiveStyle)
	t.Cleanup(func() { SetHouseStyle("") })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	session := NewSession(uuid.NewString(), dir)
	turn, err := session.Send(ctx, "In one short line, tell me the check passed.", nil)
	if err != nil {
		t.Fatalf("send: %v", err)
	}

	if !strings.ContainsFunc(turn.Reply, func(r rune) bool { return r > 0x2100 }) {
		t.Errorf("asked for a status line under the expressive style and got no emoji: %q", turn.Reply)
	}
}
