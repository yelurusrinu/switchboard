package claudecode

import (
	"os/exec"
	"testing"
)

/**
 * Why Claude Code cannot get stuck saying RUNNING.
 *
 * jcode did, and the fix there was involved: its sessions live behind a socket
 * whose `list_sessions` reports `"idle"` for everything, so "is this working"
 * has to be deduced from write recency and from frames that the bridge does not
 * reliably send. A turn whose `turn_done` never arrived left a session pinned
 * RUNNING for twelve hours.
 *
 * None of that applies here, and the reason is structural rather than lucky:
 * the Manager forks the CLI itself and holds the `*exec.Cmd`. `Running()` is
 * that handle being non-nil, and the handle is cleared after `cmd.Wait()`
 * returns, which the operating system guarantees happens when the process ends
 * however it ends — cleanly, by signal, or by crash. There is no frame to miss
 * because there is no protocol in between.
 *
 * These tests exist to keep that true. The day someone reports running state
 * from a transcript, a heartbeat or a timestamp instead of from the process
 * handle, this file should fail.
 */

// A session with no process is not running. This is the state every session is
// in before its first turn and after every completed one.
func TestRunningIsFalseWithoutAProcess(t *testing.T) {
	session := NewSession("s1", t.TempDir())

	if session.Running() {
		t.Error("a session that has never run reports running")
	}
}

// And a session holding a process handle is running. Together with the test
// above this pins `Running()` to the handle and nothing else.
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

/**
 * A restarted Manager reports nothing as running, which is correct.
 *
 * The CLI is a child of the Manager, so a Manager that died took its turns with
 * it. An empty registry therefore means "nothing is running" rather than
 * "nothing is known", and the listing says so honestly.
 */
func TestAFreshManagerHasNothingRunning(t *testing.T) {
	manager := NewManager(quietLogger())

	for _, info := range manager.List() {
		if info.Running {
			t.Errorf("session %s reports running in a fresh manager", info.SessionID)
		}
	}
}
