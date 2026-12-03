package sessions

import "strings"

/*
 * One definition of what a status filter means.
 *
 * This rule existed twice: once in filterSessions for jcode's own sessions,
 * and once in the API handler for the runtimes merged in after that call. The
 * two drifted, and "Running" listed 25 sessions of which 24 were neither
 * running nor jcode's. Splitting a rule across two call sites is what let that
 * happen, so there is now one function and both call it.
 *
 * ALL and the empty string mean no filtering.
 *
 * ACTIVE and OTHER are the sidebar's three-way cut. ACTIVE is "this session
 * is live or wants me", which is running, waiting, stopping, or carrying
 * attention; the previous UI made the user choose between Running and Needs
 * attention, a distinction the system makes but a person asking "what is
 * happening" does not. OTHER is its exact complement, so the two tabs and All
 * always account for every session and the counts add up.
 *
 * The remaining values are matched against the state name itself, which keeps
 * the older per-state filters (IDLE, ERROR, RUNNING) working unchanged.
 */
func MatchesStatus(status string, state State, attention []AttentionReason) bool {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status == "" || status == "ALL" {
		return true
	}
	switch status {
	case "ATTENTION":
		// Attention is a property a session carries, not a state it is in, so
		// it is spelled out rather than compared against the state name.
		return len(attention) > 0
	case "ACTIVE":
		return isLiveState(state) || len(attention) > 0
	case "OTHER":
		return !(isLiveState(state) || len(attention) > 0)
	default:
		return string(state) == status
	}
}

// isLiveState reports whether the session is doing something right now.
//
// STOPPING counts as live because the session is still winding down and
// disappearing from the list mid-shutdown would look like a crash. The
// disconnected and reconnecting states do not: those describe this Manager's
// link to the session rather than the work, and a dropped socket should not
// move a row between tabs.
func isLiveState(state State) bool {
	switch state {
	case StateRunning, StateWaiting, StateStopping:
		return true
	default:
		return false
	}
}
