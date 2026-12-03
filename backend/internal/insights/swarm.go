package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Sub-agent parentage, read from jcode's swarm state.
//
// jcode's `swarm` tool spawns agents that are sessions in their own right, so
// they appear in list_sessions exactly like something a person started. On a
// machine that uses swarms they outnumber real work and bury it, which is the
// opposite of what a session manager is for.
//
// Nothing in the protocol says who spawned whom. `parent_id` in the session
// file is null even for sessions that are definitely sub-agents, verified on
// three that this Manager watched being spawned. The link lives on disk instead,
// in ~/.jcode/state/swarm/, one file per coordinator.

// SwarmMember is one agent's place in a swarm.
type SwarmMember struct {
	// Coordinator is the session that spawned this one.
	Coordinator string
	// TaskLabel is the short label the coordinator gave the agent, e.g.
	// "api reviewer". Often the only human-readable thing about a sub-agent,
	// because they rarely get titles.
	TaskLabel string
	// Role is "agent" or "coordinator" as jcode records it.
	Role string
}

// swarmFile is the on-disk shape. Only the fields used here are decoded.
type swarmFile struct {
	CoordinatorSessionID string `json:"coordinator_session_id"`
	Members              []struct {
		SessionID string `json:"session_id"`
		TaskLabel string `json:"task_label"`
		Role      string `json:"role"`
		// FriendlyName is the member's own short name, e.g. "flamingo" for
		// session_flamingo_…. When it names something else entirely the entry
		// cannot be describing this session; see borrowedEntry.
		FriendlyName string `json:"friendly_name"`
	} `json:"members"`
}

// SwarmMembership maps each sub-agent session to the session that spawned it.
//
// Coordinators are not included: a coordinator is ordinary work that happens to
// have delegated, and hiding it under itself would be nonsense.
//
// A missing or unreadable directory is not an error. Most machines never use
// swarms, and a Manager must not fail to list sessions because an optional state
// directory is absent.
func (r Root) SwarmMembership() map[string]SwarmMember {
	out := map[string]SwarmMember{}
	dir := filepath.Join(r.Dir, "state", "swarm")
	newerLive := map[string]bool{}
	if backups, err := filepath.Glob(filepath.Join(dir, "*.bak")); err == nil {
		for _, backup := range backups {
			live := strings.TrimSuffix(backup, ".bak") + ".json"
			backupInfo, backupErr := os.Stat(backup)
			liveInfo, liveErr := os.Stat(live)
			if backupErr == nil && liveErr == nil && liveInfo.ModTime().After(backupInfo.ModTime()) {
				newerLive[swarmRosterKey(backup)] = true
			}
		}
	}

	// Backups first, then the live rosters on top.
	//
	// jcode drops a member from the live roster the moment it finishes, so
	// reading only `*.json` nested agents while they ran and let them pop back
	// out to the top level the instant they were done, which is the state a
	// swarm spends most of its life in. Measured: of four agents spawned during
	// one session, the three that had finished were already absent from the live
	// file and all three were still present in its `.bak`.
	//
	// Live entries are applied second so a current label or role wins over a
	// remembered one.
	var matches []string
	for _, pattern := range []string{"*.bak", "*.json"} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			continue
		}
		matches = append(matches, found...)
	}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file swarmFile
		if json.Unmarshal(data, &file) != nil {
			continue
		}

		coordinator := file.CoordinatorSessionID
		if coordinator == "" {
			// Older rosters leave the field empty but still name the coordinator
			// in the filename, as `session_<coordinator id>.json`. Two of the
			// three rosters on the machine this was written against were like
			// that, so the fallback is the difference between finding the parent
			// and not.
			//
			// That fallback is weaker than an explicit field. If a newer live
			// roster exists for the same swarm, an older backup without the field
			// can be stale enough to point unrelated current work at the wrong
			// parent. In that case the live roster wins and the backup is ignored.
			if strings.HasSuffix(path, ".bak") && newerLive[swarmRosterKey(path)] {
				continue
			}
			base := strings.TrimSuffix(filepath.Base(path), ".json")
			base = strings.TrimSuffix(base, ".bak")
			coordinator = strings.TrimPrefix(base, "session_")
		}
		if coordinator == "" {
			continue
		}

		for _, member := range file.Members {
			// The coordinator lists itself as a member. Skip it, or a session
			// would end up nested under itself.
			if member.SessionID == "" || member.SessionID == coordinator {
				continue
			}
			if strings.EqualFold(member.Role, "coordinator") {
				continue
			}
			// A roster entry that carries the coordinator's own name is an
			// artifact of jcode reusing one connection's swarm for a second
			// session, not a spawn.
			//
			// Observed: one connection subscribed session_sabertooth_… and then,
			// twenty-five minutes later, session_koala_…. jcode's log records
			// koala registering swarm_id=session:session_koala_… — its own swarm —
			// while the roster file for sabertooth gained a koala member whose
			// friendly_name still read "sabertooth". This roster names no
			// coordinator, so the filename fallback below attributed a person's
			// real session to an unrelated one and hid it underneath.
			//
			// Nesting real work under the wrong parent is worse than leaving it
			// at the top level, which is where an unproven relationship belongs.
			if borrowedEntry(member.SessionID, member.FriendlyName, coordinator) {
				continue
			}
			out[member.SessionID] = SwarmMember{
				Coordinator: coordinator,
				TaskLabel:   strings.TrimSpace(member.TaskLabel),
				Role:        member.Role,
			}
		}
	}
	return out
}

func swarmRosterKey(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, ".json")
	base = strings.TrimSuffix(base, ".bak")
	return base
}

/**
 * Whether a roster entry describes the coordinator rather than the member.
 *
 * jcode names a session for an animal and repeats that name in the member's
 * `friendly_name`, so a genuine entry's name appears in its own session id. An
 * entry naming the coordinator instead was written for a different session and
 * says nothing about this one.
 *
 * Deliberately narrow: it fires only when the name is absent from the member's
 * own id *and* present in the coordinator's. A merely unfamiliar name, or a
 * roster with no names at all, is left alone, because the cost of being wrong
 * here is un-nesting a real sub-agent.
 */
func borrowedEntry(sessionID, friendlyName, coordinator string) bool {
	name := strings.ToLower(strings.TrimSpace(friendlyName))
	if name == "" || coordinator == "" {
		return false
	}
	if strings.Contains(strings.ToLower(sessionID), name) {
		return false
	}
	return strings.Contains(strings.ToLower(coordinator), name)
}
