package codex

import (
	"io"
	"log/slog"
	"os/exec"
	"testing"
)

/**
 * Why Codex cannot get stuck saying RUNNING.
 *
 * The same reasoning as `internal/claudecode/running_test.go`, and worth
 * stating twice because the two packages are independent and either could
 * drift on its own.
 *
 * jcode's running state has to be deduced: its sessions live behind a bridge
 * whose `list_sessions` answers `"idle"` for every session ever created, so the
 * Manager infers from write recency and from frames that are not always sent. A
 * turn whose `turn_done` never arrived left one pinned RUNNING for twelve
 * hours.
 *
 * Codex has no such gap. The Manager forks the CLI and holds the `*exec.Cmd`;
 * `Running()` is that handle being non-nil, and it is cleared after
 * `cmd.Wait()` returns, which happens whenever the process ends by any means.
 * The signal is the process itself rather than a report about it.
 *
 * These tests fail if anyone replaces that with a transcript scan, a timestamp
 * or a heartbeat.
 */

func quietTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Before the first turn, and after every finished one.
func TestRunningIsFalseWithoutAProcess(t *testing.T) {
	session := NewSession("s1", t.TempDir())

	if session.Running() {
		t.Error("a session that has never run reports running")
	}
}

// Pinned to the handle: set means running, cleared means not.
func TestRunningFollowsTheProcessHandle(t *testing.T) {
	session := NewSession("s1", t.TempDir())

	session.mu.Lock()
	session.running = &exec.Cmd{}
	session.mu.Unlock()

	if !session.Running() {
		t.Error("a session with a live process reports idle")
	}

	// Cleared the way Send clears it once cmd.Wait returns.
	session.mu.Lock()
	session.running = nil
	session.mu.Unlock()

	if session.Running() {
		t.Error("the state outlived the process, which is the jcode bug")
	}
}

// A Manager that restarted took its child processes with it, so an empty
// registry honestly means nothing is running.
func TestAFreshManagerHasNothingRunning(t *testing.T) {
	manager := NewManager(quietTestLogger())

	for _, info := range manager.List() {
		if info.Running {
			t.Errorf("session %s reports running in a fresh manager", info.SessionID)
		}
	}
}
