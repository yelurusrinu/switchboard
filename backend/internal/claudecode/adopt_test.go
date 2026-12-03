package claudecode

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A logger that says nothing: these tests assert on behaviour, not output.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

/**
 * Adopting a session that the CLI never actually created.
 *
 * The Manager records a session row when it mints the id, which happens before
 * the first turn runs. So a session whose first turn failed leaves a recorded
 * id with no conversation behind it. Adopting that as resumable sent
 * `--resume <id>` for a conversation the CLI had never heard of, and it
 * answered "No conversation found with session ID" every single time: the
 * session opened in the UI, showed an empty transcript, accepted a message and
 * then silently failed the turn, for good. Observed on a real session before
 * this was fixed.
 *
 * The transcript on disk is the only honest evidence, so it decides.
 */
func TestAdoptOnlyResumesAConversationThatExists(t *testing.T) {
	manager := NewManager(quietLogger())
	dir := t.TempDir()

	manager.Adopt("never-ran", dir, time.Now(), false)
	session, ok := manager.Get("never-ran")
	if !ok {
		t.Fatal("the session should still be adopted: it is the Manager's own")
	}
	if session.started {
		t.Error("a session with no conversation must not be marked resumable; " +
			"the next turn has to claim the id with --session-id")
	}

	manager.Adopt("has-run", dir, time.Now(), true)
	resumed, _ := manager.Get("has-run")
	if !resumed.started {
		t.Error("a conversation that is on disk must resume, not try to claim its id again")
	}
}

// HasTranscript is what the adoption decision reads, so it has to answer for a
// file that is absent as confidently as for one that is present.
func TestHasTranscriptFollowsTheFile(t *testing.T) {
	dir := t.TempDir()

	if HasTranscript(dir, "nothing-here") {
		t.Error("no file on disk means no conversation to resume")
	}

	path, err := TranscriptPath(dir, "written")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })

	if !HasTranscript(dir, "written") {
		t.Errorf("a transcript at %s should be found", path)
	}
}

/**
 * Choosing a model.
 *
 * The CLI takes `--model` per invocation and a session is a sequence of
 * invocations, so there is no process to tell about a change: the choice has to
 * be remembered and passed next time. Nothing stored it at all before, which is
 * why picking a model in a Claude Code session appeared to do nothing.
 */
func TestSetModelIsRememberedForLaterTurns(t *testing.T) {
	session := NewSession("s1", t.TempDir())

	if session.Model() != "" {
		t.Errorf("a new session should defer to the CLI's default, got %q", session.Model())
	}

	if err := session.SetModel("  opus  "); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	// Trimmed, because a stray space would reach the command line verbatim and
	// the CLI would reject a model it otherwise knows.
	if session.Model() != "opus" {
		t.Errorf("model = %q, want %q", session.Model(), "opus")
	}

	// Clearing is a real choice, not a missing one: it means "use the default".
	if err := session.SetModel(""); err != nil {
		t.Fatalf("clearing the model: %v", err)
	}
	if session.Model() != "" {
		t.Errorf("model = %q, want it cleared", session.Model())
	}
}

// Refused mid-turn: the flag is read when the subprocess starts, so accepting a
// change now would suggest the running answer came from the new model when it
// did not.
func TestSetModelIsRefusedWhileATurnRuns(t *testing.T) {
	session := NewSession("s1", t.TempDir())
	if err := session.SetModel("sonnet"); err != nil {
		t.Fatal(err)
	}

	// Stand in for a turn in flight without launching a real one.
	session.mu.Lock()
	session.running = &exec.Cmd{}
	session.mu.Unlock()

	if err := session.SetModel("haiku"); err == nil {
		t.Error("changing the model mid-turn should be refused")
	}
	if session.Model() != "sonnet" {
		t.Errorf("a refused change altered the model: %q", session.Model())
	}
}

// The picker's options have to be ones the CLI actually accepts. Each of these
// was run against the installed CLI and answered; a made-up alias is rejected
// by the CLI at use time, which would surface as a broken turn.
func TestModelsAreAliasesTheCLIAccepts(t *testing.T) {
	models := Models()
	if len(models) == 0 {
		t.Fatal("the picker needs something to offer")
	}
	seen := map[string]bool{}
	for _, model := range models {
		if model.ID == "" || model.Label == "" {
			t.Errorf("a choice needs both an id and a label: %+v", model)
		}
		if seen[model.ID] {
			t.Errorf("duplicate model id %q", model.ID)
		}
		seen[model.ID] = true
	}
	for _, want := range []string{"fable", "opus", "sonnet", "haiku"} {
		if !seen[want] {
			t.Errorf("the verified alias %q is not offered", want)
		}
	}
}
