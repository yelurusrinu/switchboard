package codex

import (
	"testing"
	"time"
)

/*
The manager's own job is small: know which sessions exist, where they run, and
what makes each resumable. These tests are about the last one, because getting
it wrong is invisible until a second turn.
*/

func TestCreateGivesASessionAnIdAndADirectory(t *testing.T) {
	m := NewManager(nil)
	info := m.Create("/tmp/work")

	if info.SessionID == "" {
		t.Fatal("a session must be addressable before it runs")
	}
	if info.WorkingDir != "/tmp/work" {
		t.Fatalf("want the working directory back, got %q", info.WorkingDir)
	}
	if info.Runtime != "codex" {
		t.Fatalf("want the runtime named, got %q", info.Runtime)
	}
	// No thread yet: the CLI assigns one, and nothing has run.
	if info.ThreadID != "" {
		t.Fatalf("a session that has not run has no thread, got %q", info.ThreadID)
	}
}

/*
Adopting restores the thread id, which is the whole point of adopting.

Without it a restarted Manager would start a fresh conversation on the next
message, silently losing the context of every session it had ever run.
*/
func TestAdoptRestoresTheThreadId(t *testing.T) {
	m := NewManager(nil)
	m.Adopt("session-1", "/tmp/work", "thread-abc", time.Now())

	session, ok := m.Get("session-1")
	if !ok {
		t.Fatal("adopted session should be found")
	}
	if session.ThreadID() != "thread-abc" {
		t.Fatalf("want the thread restored, got %q", session.ThreadID())
	}
}

/*
An empty thread id is a fact, not a gap.

It says the session was created but never ran, so the next message must start a
fresh thread rather than resume one the CLI never made.
*/
func TestAdoptWithoutAThreadLeavesItUnset(t *testing.T) {
	m := NewManager(nil)
	m.Adopt("session-2", "/tmp/work", "", time.Now())

	session, _ := m.Get("session-2")
	if session.ThreadID() != "" {
		t.Fatalf("want no thread, got %q", session.ThreadID())
	}
}

func TestAdoptDoesNotClobberALiveSession(t *testing.T) {
	m := NewManager(nil)
	info := m.Create("/tmp/original")
	m.Adopt(info.SessionID, "/tmp/different", "thread-x", time.Now())

	session, _ := m.Get(info.SessionID)
	if session.WorkingDir != "/tmp/original" {
		t.Fatalf("adopting an existing session must not replace it, got %q", session.WorkingDir)
	}
}

func TestListIsNewestFirst(t *testing.T) {
	m := NewManager(nil)
	first := m.Create("/tmp/a")
	time.Sleep(2 * time.Millisecond)
	second := m.Create("/tmp/b")

	items := m.List()
	if len(items) != 2 {
		t.Fatalf("want both sessions, got %d", len(items))
	}
	if items[0].SessionID != second.SessionID || items[1].SessionID != first.SessionID {
		t.Fatal("the most recently created session should be listed first")
	}
}

func TestSendingToAnUnknownSessionIsAnError(t *testing.T) {
	m := NewManager(nil)
	// Better than starting a CLI for a session nobody made: the caller has a
	// bug, and running the turn anyway would hide it.
	if err := m.Send("nope", "hello", nil, nil); err == nil {
		t.Fatal("want an error for an unknown session")
	}
	if err := m.Interrupt("nope"); err == nil {
		t.Fatal("want an error interrupting an unknown session")
	}
}

/*
Capabilities are stated, not inferred.

The UI hides what a runtime cannot do rather than showing controls that fail,
so a capability claimed here that the runtime lacks becomes a broken button.
*/
func TestCapabilitiesClaimOnlyWhatTheCLIOffers(t *testing.T) {
	c := CodexCapabilities()
	if c.Steer || c.Queue || c.Compact || c.Clear || c.Insights {
		t.Fatal("a subprocess runtime has no mid-turn channel and no jcode state")
	}
	if !c.Interrupt || !c.Resume {
		t.Fatal("signalling the process and exec resume both work")
	}
}
