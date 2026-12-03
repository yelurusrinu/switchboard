package sessions

import "testing"

// ACTIVE and OTHER must be exact opposites.
//
// The sidebar shows them as two tabs beside All, so any session both tabs
// reject is invisible unless the user thinks to switch to All, and any session
// both accept is listed twice as often as it exists. Rather than assert a
// handful of cases, this walks every state crossed with and without attention
// and insists exactly one of the two claims it.
func TestActiveAndOtherPartitionEverySession(t *testing.T) {
	states := []State{
		StateIdle, StateRunning, StateWaiting, StateCompleted, StateError,
		StateStopping, StateDisconnected, StateReconnecting, StateUnknown,
	}
	for _, state := range states {
		for _, attention := range [][]AttentionReason{nil, {AttentionWaiting}} {
			active := MatchesStatus("ACTIVE", state, attention)
			other := MatchesStatus("OTHER", state, attention)
			if active == other {
				t.Errorf("state %s (attention=%d): ACTIVE=%v OTHER=%v, want exactly one",
					state, len(attention), active, other)
			}
			if !MatchesStatus("ALL", state, attention) {
				t.Errorf("state %s: ALL rejected a session", state)
			}
		}
	}
}

// A session that wants the user is ACTIVE whatever state it is in.
//
// This is the case the old two-dropdown UI handled badly: an errored session
// carrying attention is settled by state and urgent in fact, and it belongs
// with the things asking for you.
func TestAttentionMakesASettledSessionActive(t *testing.T) {
	if !MatchesStatus("ACTIVE", StateError, []AttentionReason{AttentionError}) {
		t.Error("an errored session needing attention was not ACTIVE")
	}
	if MatchesStatus("OTHER", StateError, []AttentionReason{AttentionError}) {
		t.Error("an errored session needing attention was filed under OTHER")
	}
	// ...and with nothing to answer, the same state is settled.
	if !MatchesStatus("OTHER", StateError, nil) {
		t.Error("a finished error with no attention was not OTHER")
	}
}

// A dropped connection is not work.
//
// DISCONNECTED and RECONNECTING describe this Manager's link to the session
// rather than what the session is doing, so a flaky socket must not move a row
// between tabs while the user is reading it.
func TestConnectionStatesAreNotTreatedAsLive(t *testing.T) {
	for _, state := range []State{StateDisconnected, StateReconnecting} {
		if MatchesStatus("ACTIVE", state, nil) {
			t.Errorf("%s was treated as live work", state)
		}
	}
}

// The per-state filters still work.
//
// The command palette still offers Running, Idle and Errors by name, and the
// three tabs were added beside those rather than in place of them.
func TestNamedStateFiltersStillMatch(t *testing.T) {
	if !MatchesStatus("RUNNING", StateRunning, nil) {
		t.Error("RUNNING did not match a running session")
	}
	if MatchesStatus("RUNNING", StateIdle, nil) {
		t.Error("RUNNING matched an idle session")
	}
	if !MatchesStatus("ATTENTION", StateIdle, []AttentionReason{AttentionCompleted}) {
		t.Error("ATTENTION did not match a session carrying attention")
	}
	if MatchesStatus("ATTENTION", StateRunning, nil) {
		t.Error("ATTENTION matched a session with nothing to answer")
	}
}
