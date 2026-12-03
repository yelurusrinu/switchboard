package insights

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSwarm(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "state", "swarm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state", "swarm", name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// jcode's swarm tool spawns agents that are full sessions, so without this they
// appear in the list exactly like work a person started and bury it.
func TestSwarmMembershipLinksAgentsToTheirCoordinator(t *testing.T) {
	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_zebra_1.json", `{
	  "swarm_id": "session:session_zebra_1",
	  "coordinator_session_id": "session_zebra_1",
	  "members": [
	    {"session_id": "session_frog_2", "task_label": "api reviewer", "role": "agent"},
	    {"session_id": "session_zebra_1", "task_label": "", "role": "coordinator"}
	  ]
	}`)

	got := Root{Dir: dir}.SwarmMembership()
	if len(got) != 1 {
		t.Fatalf("linked %d sessions, want 1: %+v", len(got), got)
	}
	member, ok := got["session_frog_2"]
	if !ok {
		t.Fatal("the sub-agent was not linked to its coordinator")
	}
	if member.Coordinator != "session_zebra_1" {
		t.Errorf("coordinator = %q", member.Coordinator)
	}
	// Sub-agents rarely have titles, so the label is usually all there is.
	if member.TaskLabel != "api reviewer" {
		t.Errorf("task label = %q", member.TaskLabel)
	}
	// A coordinator is ordinary work that happens to have delegated. Nesting it
	// under itself would be nonsense.
	if _, nested := got["session_zebra_1"]; nested {
		t.Error("the coordinator was listed as its own sub-agent")
	}
}

// Older rosters leave coordinator_session_id empty and name the coordinator in
// the filename instead. Two of the three rosters on the machine this was written
// against were like that, so the fallback is the difference between finding the
// parent and not.
func TestSwarmMembershipRecoversTheCoordinatorFromTheFilename(t *testing.T) {
	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_kangaroo_9.json", `{
	  "members": [{"session_id": "session_sabertooth_8", "role": "agent"}]
	}`)

	got := Root{Dir: dir}.SwarmMembership()
	member, ok := got["session_sabertooth_8"]
	if !ok {
		t.Fatal("no link recovered from the filename")
	}
	if member.Coordinator != "session_kangaroo_9" {
		t.Errorf("coordinator = %q, want session_kangaroo_9", member.Coordinator)
	}
}

// Most machines never run a swarm. Listing sessions must not depend on an
// optional state directory existing, nor break on a half-written file.
func TestSwarmMembershipToleratesAbsentAndBrokenState(t *testing.T) {
	if got := (Root{Dir: t.TempDir()}).SwarmMembership(); len(got) != 0 {
		t.Errorf("expected no links with no swarm directory, got %+v", got)
	}

	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_a_1.json", `{"members":[{"session_id":"b"`)
	writeSwarm(t, dir, "session_session_c_1.json", `{"coordinator_session_id":"c","members":[{"session_id":"d","role":"agent"}]}`)
	got := Root{Dir: dir}.SwarmMembership()
	if len(got) != 1 || got["d"].Coordinator != "c" {
		t.Errorf("a truncated roster should be skipped, not fatal: %+v", got)
	}
}

// A sub-agent must stay nested after it finishes.
//
// jcode drops a member from the live roster the moment it is done, so reading
// only the live file nested an agent while it ran and let it pop back out to the
// top level the instant it finished, which is the state a swarm spends most of
// its life in. Measured on this machine: of four agents spawned during one
// session, the three that had finished were absent from the live roster and all
// three were still in its .bak.
func TestSwarmMembershipRemembersFinishedAgents(t *testing.T) {
	dir := t.TempDir()
	// The live roster holds only the agent still running.
	writeSwarm(t, dir, "session_session_zebra_1.json", `{
	  "coordinator_session_id": "session_zebra_1",
	  "members": [{"session_id": "session_live_3", "task_label": "still going", "role": "agent"}]
	}`)
	// The backup remembers the ones that have finished.
	writeSwarm(t, dir, "session_session_zebra_1.bak", `{
	  "coordinator_session_id": "session_zebra_1",
	  "members": [
	    {"session_id": "session_done_2", "task_label": "finished work", "role": "agent"},
	    {"session_id": "session_live_3", "task_label": "still going", "role": "agent"}
	  ]
	}`)

	got := Root{Dir: dir}.SwarmMembership()
	if _, ok := got["session_done_2"]; !ok {
		t.Error("a finished sub-agent was forgotten and would show as top-level work")
	}
	if _, ok := got["session_live_3"]; !ok {
		t.Error("the running sub-agent was lost")
	}
	if got["session_done_2"].Coordinator != "session_zebra_1" {
		t.Errorf("coordinator = %q", got["session_done_2"].Coordinator)
	}
}

// The live roster is authoritative where the two disagree: a relabelled agent
// should read as its current label, not the one it was spawned with.
func TestSwarmMembershipPrefersTheLiveRoster(t *testing.T) {
	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_a_1.bak", `{
	  "coordinator_session_id": "session_a_1",
	  "members": [{"session_id": "session_b_2", "task_label": "old label", "role": "agent"}]
	}`)
	writeSwarm(t, dir, "session_session_a_1.json", `{
	  "coordinator_session_id": "session_a_1",
	  "members": [{"session_id": "session_b_2", "task_label": "current label", "role": "agent"}]
	}`)

	membership := Root{Dir: dir}.SwarmMembership()
	if got := membership["session_b_2"].TaskLabel; got != "current label" {
		t.Errorf("task label = %q, want the live roster's", got)
	}
}

// A backup without coordinator_session_id depends on a filename fallback. If a
// newer live roster for that same file exists, the backup may now describe an old
// relationship and should not keep nesting unrelated current work.
func TestSwarmMembershipIgnoresOlderBackupWithOnlyInferredCoordinator(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "state", "swarm", "session_session_zebra_1.bak")
	live := filepath.Join(dir, "state", "swarm", "session_session_zebra_1.json")
	writeSwarm(t, dir, "session_session_zebra_1.bak", `{
	  "members": [{"session_id": "session_old_2", "task_label": "old work", "role": "agent"}]
	}`)
	writeSwarm(t, dir, "session_session_zebra_1.json", `{
	  "members": [{"session_id": "session_zebra_1", "task_label": "current work", "role": "agent"}]
	}`)
	old := time.Now().Add(-2 * time.Minute)
	newer := time.Now().Add(-1 * time.Minute)
	if err := os.Chtimes(backup, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(live, newer, newer); err != nil {
		t.Fatal(err)
	}

	membership := Root{Dir: dir}.SwarmMembership()
	if _, ok := membership["session_old_2"]; ok {
		t.Fatalf("stale backup with inferred coordinator was kept: %+v", membership)
	}
}

/**
 * A session that borrowed another's roster is not its sub-agent.
 *
 * Observed on this machine: one connection subscribed session_sabertooth_… and
 * later session_koala_…, and jcode wrote koala into sabertooth's roster file
 * with friendly_name still reading "sabertooth". jcode's own log shows koala
 * registering swarm_id=session:session_koala_… — its own swarm — so it was
 * nobody's sub-agent. With no coordinator_session_id in the file, the filename
 * fallback nested a person's real session under an unrelated one and hid it.
 */
func TestSwarmMembershipRejectsAnEntryNamedAfterTheCoordinator(t *testing.T) {
	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_sabertooth_1.json", `{
	  "swarm_id": "session:session_sabertooth_1",
	  "members": [
	    {"session_id": "session_koala_2", "friendly_name": "sabertooth", "role": "agent"}
	  ]
	}`)

	got := Root{Dir: dir}.SwarmMembership()
	if member, ok := got["session_koala_2"]; ok {
		t.Fatalf("real work was nested under an unrelated session: %+v", member)
	}
}

// The guard must stay narrow: a genuine sub-agent names itself, and un-nesting
// one would put swarm noise back in the list this feature exists to keep clean.
func TestSwarmMembershipKeepsAgentsThatNameThemselves(t *testing.T) {
	dir := t.TempDir()
	writeSwarm(t, dir, "session_session_sabertooth_1.json", `{
	  "swarm_id": "session:session_sabertooth_1",
	  "members": [
	    {"session_id": "session_flamingo_3", "friendly_name": "flamingo", "role": "agent"},
	    {"session_id": "session_frog_4", "task_label": "api reviewer", "role": "agent"}
	  ]
	}`)

	got := Root{Dir: dir}.SwarmMembership()
	if got["session_flamingo_3"].Coordinator != "session_sabertooth_1" {
		t.Errorf("a self-named sub-agent was dropped: %+v", got)
	}
	// No friendly_name at all is the common case and must be left alone.
	if got["session_frog_4"].Coordinator != "session_sabertooth_1" {
		t.Errorf("an unnamed sub-agent was dropped: %+v", got)
	}
}
