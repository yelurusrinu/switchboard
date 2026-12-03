package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Sleep step 1, on a throwaway jcode folder: what it picks, what it must
 * never touch, that a dry run changes nothing, and that Undo puts it back.
 */
func TestSleepSettlesStaleTasksAndPetSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	petDir := AssistantDir()

	write := func(id, dir string, msgs int, mtime time.Time) {
		t.Helper()
		m := make([]string, msgs)
		for i := range m {
			m[i] = "{}"
		}
		body, _ := json.Marshal(map[string]any{"id": id, "working_dir": dir, "messages": make([]any, msgs)})
		p := filepath.Join(jc, "sessions", id+".json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(jc, "sessions", id+".bak"), []byte("{}"), 0o644)
		_ = os.Chtimes(p, mtime, mtime)
	}
	// Memory: a junk line, a duplicate pair and a distinct fact in jcode's store.
	memPath := filepath.Join(jc, "memory", "projects", "p1.json")
	_ = os.MkdirAll(filepath.Dir(memPath), 0o755)
	mem := func(id, content string, access int) map[string]any {
		return map[string]any{"id": id, "content": content, "access_count": access, "confidence": 1.0, "active": true, "created_at": "2026-10-01T00:00:00Z", "source": "s"}
	}
	memBody, _ := json.Marshal(map[string]any{"graph_version": 2, "memories": map[string]any{
		"m_yes":   mem("m_yes", "Yes", 0),
		"m_full":  mem("m_full", "Filter HDFC candidate scans by currentStage and use exact event ids always", 3),
		"m_dup":   mem("m_dup", "Filter HDFC candidate scans by currentStage and use exact event ids", 0),
		"m_other": mem("m_other", "The deploy runs from the main branch after review is complete", 0),
	}})
	_ = os.WriteFile(memPath, memBody, 0o644)
	now := time.Now().Add(30 * 24 * time.Hour) // a month on
	old := time.Now()
	fresh := now.Add(-time.Hour)

	write("session_pet_old", petDir, 4, old)       // one-shot pet job, old: goes
	write("session_pet_fresh", petDir, 4, fresh)   // pet job from an hour ago: stays
	write("session_chat", petDir, 40, old)         // the pet's chat session: stays
	write("session_work", "/Users/x/proj", 9, old) // real work: stays
	write("session_empty_old", "/Users/x/proj", 0, old)
	write("session_running", petDir, 4, old) // has a live process: stays
	_ = os.MkdirAll(filepath.Join(jc, "active_pids"), 0o755)
	_ = os.WriteFile(filepath.Join(jc, "active_pids", "session_running"), []byte("1"), 0o644)
	_ = srv.Store.SetPreference(ctx, assistantSessionKey, `"session_chat"`)

	// Tasks: one long-idle plan task in a quiet session, one in the live
	// session, one a person closed, and one of their own.
	if err := srv.Store.SyncTasks(ctx, "session_work", "proj", store.TaskSourcePlan, []store.SourceTask{
		{Key: "a", Title: "stale plan step", State: "open"},
		{Key: "b", Title: "closed by a person", State: "open"},
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.SyncTasks(ctx, "session_running", "", store.TaskSourcePlan, []store.SourceTask{{Key: "c", Title: "running step", State: "open"}}, true); err != nil {
		t.Fatal(err)
	}
	mine, _ := srv.Store.AddTask(ctx, "session_work", "proj", "my own note", "", "")
	all, _ := srv.Store.Tasks(ctx, nil)
	var staleID, closedID string
	for _, tk := range all {
		switch tk.Title {
		case "stale plan step":
			staleID = tk.ID
		case "closed by a person":
			closedID = tk.ID
		}
	}
	_, _ = srv.Store.SetTaskUserState(ctx, closedID, store.TaskUserClosed, "me")

	// A dry run says what it would do and does none of it.
	plan, err := srv.SleepRun(ctx, now, true)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, p := range plan.Sessions {
		ids[p.ID] = p.Reason
	}
	if len(ids) != 2 || ids["session_pet_old"] != "pet" || ids["session_empty_old"] != "empty" {
		t.Fatalf("picked the wrong sessions: %+v", plan.Sessions)
	}
	if len(plan.Tasks) != 1 || plan.Tasks[0].ID != staleID {
		t.Fatalf("picked the wrong tasks: %+v", plan.Tasks)
	}
	if _, err := os.Stat(filepath.Join(jc, "sessions", "session_pet_old.json")); err != nil {
		t.Fatal("a dry run moved a session")
	}

	if plan.Memory == nil || plan.Memory.Junk != 1 || plan.Memory.Dups != 1 || plan.Memory.Total != 4 {
		t.Fatalf("memory plan wrong: %+v", plan.Memory)
	}
	if raw, _ := os.ReadFile(memPath); !strings.Contains(string(raw), "m_yes") {
		t.Fatal("a dry run changed the memory store")
	}

	// The real run moves them to quarantine (both files) and closes the task.
	rep, err := srv.SleepRun(ctx, now, false)
	if err != nil || rep.Run == "" {
		t.Fatalf("run: %v %+v", err, rep)
	}
	for _, id := range []string{"session_pet_old", "session_empty_old"} {
		if _, err := os.Stat(filepath.Join(jc, "sessions", id+".json")); err == nil {
			t.Errorf("%s is still in place", id)
		}
		if _, err := os.Stat(filepath.Join(jc, "sessions", id+".bak")); err == nil {
			t.Errorf("%s.bak is still in place", id)
		}
		if _, err := os.Stat(filepath.Join(jc, sleepQuarantineDir, rep.Run, id+".json")); err != nil {
			t.Errorf("%s was not kept in quarantine", id)
		}
	}
	for _, id := range []string{"session_pet_fresh", "session_chat", "session_work", "session_running"} {
		if _, err := os.Stat(filepath.Join(jc, "sessions", id+".json")); err != nil {
			t.Errorf("%s must not be touched", id)
		}
	}
	got, _ := srv.Store.Task(ctx, staleID)
	if got.Status != store.TaskUserClosed || got.ClosedBy != sleepClosedBy {
		t.Errorf("stale task not closed by sleep: %+v", got)
	}
	for _, id := range []string{closedID, mine.ID} {
		tk, _ := srv.Store.Task(ctx, id)
		if tk.ClosedBy == sleepClosedBy {
			t.Errorf("sleep touched %s", tk.Title)
		}
	}
	if tk, _ := srv.Store.Task(ctx, mine.ID); tk.Status != store.TaskOpen {
		t.Errorf("a person's own task was changed: %+v", tk)
	}
	if raw, _ := os.ReadFile(memPath); strings.Contains(string(raw), "m_yes") || strings.Contains(string(raw), "m_dup") || !strings.Contains(string(raw), "m_full") || !strings.Contains(string(raw), "m_other") {
		t.Errorf("memory pass removed the wrong entries: %s", raw)
	}
	if rep.Memory == nil || rep.Memory.Junk != 1 || rep.Memory.Dups != 1 {
		t.Errorf("report does not say what was removed: %+v", rep.Memory)
	}
	if run2, _ := srv.SleepRun(ctx, now, false); len(run2.Sessions)+len(run2.Tasks) != 0 {
		t.Errorf("a second run found more to do: %+v", run2)
	}

	// A person decides the closed-by-sleep task again; Undo must not undo that
	// choice, but must reopen others. Here nobody has, so it reopens.
	if _, err := srv.SleepUndo(ctx, ""); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(jc, "sessions", "session_pet_old.json")); err != nil {
		t.Error("undo did not put the session back")
	}
	if _, err := os.Stat(filepath.Join(jc, "sessions", "session_pet_old.bak")); err != nil {
		t.Error("undo did not put the backup back")
	}
	if raw, _ := os.ReadFile(memPath); !strings.Contains(string(raw), "m_yes") || !strings.Contains(string(raw), "m_dup") {
		t.Errorf("undo did not bring the memories back: %s", raw)
	}
	if tk, _ := srv.Store.Task(ctx, staleID); tk.Status != store.TaskOpen {
		t.Errorf("undo did not reopen the task: %+v", tk)
	}
	if _, err := srv.SleepUndo(ctx, ""); err == nil {
		t.Error("undoing twice should be refused")
	}
}

// Runs older than 30 days are removed, newer ones are kept.
func TestSleepPurgesOldQuarantine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	srv.InsightsRoot = &insights.Root{Dir: filepath.Join(home, ".jcode"), Home: home}
	q := srv.sleepQuarantineRoot()
	now := time.Now()
	oldRun := now.Add(-40 * 24 * time.Hour).UTC().Format("20060102-150405")
	newRun := now.Add(-5 * 24 * time.Hour).UTC().Format("20060102-150405")
	for _, r := range []string{oldRun, newRun} {
		_ = os.MkdirAll(filepath.Join(q, r), 0o755)
	}
	if n := srv.sleepPurge(now); n != 1 {
		t.Fatalf("purged %d", n)
	}
	if _, err := os.Stat(filepath.Join(q, oldRun)); err == nil {
		t.Error("old run kept")
	}
	if _, err := os.Stat(filepath.Join(q, newRun)); err != nil {
		t.Error("recent run removed")
	}
}

// The model judges pairs; "replace" removes only the older, "keep" and a failed
// call remove nothing, and a pair is judged once.
func TestSleepSupersedesOnlyWhatTheModelSaysAndKeepsTheRest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	mem := func(id, content, day string) map[string]any {
		return map[string]any{"id": id, "content": content, "created_at": day + "T10:00:00Z", "active": true, "source": "s", "confidence": 1.0}
	}
	path := filepath.Join(jc, "memory", "projects", "p.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	body, _ := json.Marshal(map[string]any{"graph_version": 2, "memories": map[string]any{
		"a_old": mem("a_old", "The collection-mrl export pipeline runs twice daily at 10:00 and 13:00 through launchd triggers", "2026-10-01"),
		"a_new": mem("a_new", "The collection-mrl export pipeline now runs once daily at 22:00 through launchd and the earlier triggers were removed", "2026-10-20"),
		"b_old": mem("b_old", "The billing export reconciliation job compares ledger totals against the provider invoices every month", "2026-10-02"),
		"b_new": mem("b_new", "The billing export reconciliation job also writes a differences sheet for the finance team to review monthly", "2026-10-21"),
	}})
	_ = os.WriteFile(path, body, 0o644)

	asked := 0
	fail := true
	conflictJudge = func(_ context.Context, pairs []insights.MemoryPair) ([]string, error) {
		asked++
		if fail {
			return nil, errors.New("model down")
		}
		out := make([]string, len(pairs))
		for i, p := range pairs {
			out[i] = "keep"
			if p.OldID == "a_old" {
				out[i] = "replace"
			}
		}
		return out, nil
	}
	t.Cleanup(func() { conflictJudge = judgeConflictsWithModel })
	now := time.Now()

	// The model is down: nothing removed, nothing recorded as judged.
	if rep, _ := srv.SleepRun(ctx, now, false); rep.Memory != nil && rep.Memory.Replaced != 0 {
		t.Fatalf("removed on a failed call: %+v", rep.Memory)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "a_old") {
		t.Fatal("a failed model call removed a memory")
	}
	fail = false
	rep, err := srv.SleepRun(ctx, now.Add(time.Hour), false)
	if err != nil || rep.Memory == nil || rep.Memory.Replaced != 1 {
		t.Fatalf("run: %v %+v", err, rep.Memory)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "a_old") || !strings.Contains(string(raw), "a_new") || !strings.Contains(string(raw), "b_old") || !strings.Contains(string(raw), "b_new") {
		t.Errorf("wrong memories removed: %s", raw)
	}
	// Judged pairs are not asked again.
	before := asked
	_, _ = srv.SleepRun(ctx, now.Add(2*time.Hour), false)
	if asked != before {
		t.Errorf("the model was asked about the same pairs again")
	}
	// Undo brings the superseded one back.
	if _, err := srv.SleepUndo(ctx, rep.Run); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "a_old") {
		t.Error("undo did not restore the superseded memory")
	}
}

// If the check after applying fails, everything is put back and the run says so.
func TestSleepRollsBackWhenTheMemoryCheckFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	path := filepath.Join(jc, "memory", "projects", "p.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	mem := func(id, c string) map[string]any {
		return map[string]any{"id": id, "content": c, "created_at": "2026-10-01T00:00:00Z", "active": true, "source": "s", "confidence": 1.0}
	}
	body, _ := json.Marshal(map[string]any{"graph_version": 2, "memories": map[string]any{"y": mem("y", "Yes"), "k": mem("k", "A real memory about the deploy process that matters")}})
	_ = os.WriteFile(path, body, 0o644)
	memoryVerifyHook = func() { _ = os.WriteFile(path, []byte("{broken"), 0o644) } // something corrupts the file between apply and check
	t.Cleanup(func() { memoryVerifyHook = nil })
	rep, _ := srv.SleepRun(context.Background(), time.Now(), false)
	if rep.Memory == nil || len(rep.Memory.Skipped) == 0 || !strings.Contains(rep.Memory.Skipped[len(rep.Memory.Skipped)-1], "check failed") {
		t.Fatalf("the failed check was not reported: %+v", rep.Memory)
	}
	if rep.Memory.Junk != 0 {
		t.Errorf("reports a removal that was rolled back: %+v", rep.Memory)
	}
}

func TestSleepRollbackPutsRemovedMemoriesBack(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	path := filepath.Join(jc, "memory", "projects", "p.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	mem := func(id, c string) map[string]any {
		return map[string]any{"id": id, "content": c, "created_at": "2026-10-01T00:00:00Z", "active": true, "source": "s", "confidence": 1.0}
	}
	all := map[string]any{"y": mem("y", "Yes"), "k": mem("k", "A real memory about the deploy process that matters"), "j": mem("j", "Another real memory about the rollback process that matters")}
	body, _ := json.Marshal(map[string]any{"graph_version": 2, "memories": all})
	_ = os.WriteFile(path, body, 0o644)
	// Something else loses a good memory between the apply and the check.
	memoryVerifyHook = func() {
		cur, _ := os.ReadFile(path)
		var d map[string]any
		_ = json.Unmarshal(cur, &d)
		delete(d["memories"].(map[string]any), "k")
		out, _ := json.Marshal(d)
		_ = os.WriteFile(path, out, 0o644)
	}
	t.Cleanup(func() { memoryVerifyHook = nil })
	rep, _ := srv.SleepRun(context.Background(), time.Now(), false)
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"y"`) {
		t.Errorf("the check failed but the removed memory was not put back: %s", raw)
	}
	if rep.Memory == nil || rep.Memory.Junk != 0 || len(rep.Memory.Skipped) == 0 {
		t.Errorf("report: %+v", rep.Memory)
	}
}

func TestSleepDisposableDirsMatchOnlyThrowawayFolders(t *testing.T) {
	yes := []string{
		"/Users/b/.jcode/scratch/dispatch-api-test-3629803505/dispatch-home/pet",
		"/Users/b/.jcode/scratch/wa8/home/pet",
		"/Users/b/.jcode/scratch/gr6/home/pet",
		"/private/tmp/attach-check",
		"/tmp/x",
		"/var/folders/ab/cd/T/jcode-manager-api-123/pet",
	}
	no := []string{
		"/Users/b/Data/Projects/jcode-manager",
		"/Users/b/Data/Projects/jcode-manager/backend",
		"/Users/b/.jcode/scratch",
		"/Users/b/.jcode/scratch/idg-onboarding-approval-gates",
		"/Users/b/.jcode/scratch/mcptest",
		"/Users/b/workspaces/bhargava-local-trust",
		"/Users/b/.dispatch/pet",
		"/Users/b/tmpfiles/mine",
		"/",
		"",
	}
	for _, d := range yes {
		if !sleepDisposableDir(d) {
			t.Errorf("%s should be disposable", d)
		}
	}
	for _, d := range no {
		if sleepDisposableDir(d) {
			t.Errorf("%s must NOT be disposable", d)
		}
	}
}

func TestSleepMovesDayOldTempSessionsButKeepsYoursAndLiveOnes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	ctx := context.Background()
	temp := filepath.Join(jc, "scratch", "dispatch-api-test-1", "dispatch-home", "pet")
	write := func(id, dir string, age time.Duration, msgs int) {
		body, _ := json.Marshal(map[string]any{"id": id, "working_dir": dir, "messages": make([]any, msgs)})
		p := filepath.Join(jc, "sessions", id+".json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, body, 0o644)
		at := time.Now().Add(-age)
		_ = os.Chtimes(p, at, at)
	}
	write("session_t_old", temp, 30*time.Hour, 6)                      // goes
	write("session_t_new", temp, 2*time.Hour, 6)                       // too fresh
	write("session_t_fav", temp, 30*time.Hour, 6)                      // you favourited it
	write("session_t_named", temp, 30*time.Hour, 6)                    // you named it
	write("session_t_grp", temp, 30*time.Hour, 6)                      // in a group
	write("session_t_live", temp, 30*time.Hour, 6)                     // running
	write("session_proj", "/Users/x/Data/Projects/p", 30*time.Hour, 6) // a real project
	write("session_scratch_work", filepath.Join(jc, "scratch", "idg-gates"), 30*time.Hour, 6)
	_ = os.MkdirAll(filepath.Join(jc, "active_pids"), 0o755)
	_ = os.WriteFile(filepath.Join(jc, "active_pids", "session_t_live"), []byte("1"), 0o644)
	fav := true
	_, _ = srv.Store.UpdateSessionMetadata(ctx, "local", "session_t_fav", store.MetadataPatch{Favorite: &fav})
	name := "keep me"
	_, _ = srv.Store.UpdateSessionMetadata(ctx, "local", "session_t_named", store.MetadataPatch{DisplayName: &name})
	g, err := srv.Store.CreateGroup(ctx, "local", "G", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.AssignSession(ctx, "local", "session_t_grp", g.ID, nil); err != nil {
		t.Fatal(err)
	}

	plan, _ := srv.SleepPlan(ctx, time.Now())
	got := map[string]string{}
	for _, p := range plan.Sessions {
		got[p.ID] = p.Reason
	}
	if len(got) != 1 || got["session_t_old"] != "temp" {
		t.Fatalf("picked %v, want only session_t_old as temp", got)
	}
}

func TestSleepIgnoresAPidMarkerWhoseProcessIsGone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	jc := filepath.Join(home, ".jcode")
	srv.InsightsRoot = &insights.Root{Dir: jc, Home: home}
	temp := filepath.Join(jc, "scratch", "gr6", "home", "pet")
	for _, id := range []string{"session_stale", "session_alive", "session_odd"} {
		body, _ := json.Marshal(map[string]any{"id": id, "working_dir": temp, "messages": make([]any, 4)})
		p := filepath.Join(jc, "sessions", id+".json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, body, 0o644)
		old := time.Now().Add(-48 * time.Hour)
		_ = os.Chtimes(p, old, old)
	}
	_ = os.MkdirAll(filepath.Join(jc, "active_pids"), 0o755)
	// A process that has certainly exited: start one and wait for it.
	cmd := exec.Command("true")
	_ = cmd.Run()
	dead := cmd.Process.Pid
	_ = os.WriteFile(filepath.Join(jc, "active_pids", "session_stale"), []byte(strconv.Itoa(dead)), 0o644)
	_ = os.WriteFile(filepath.Join(jc, "active_pids", "session_alive"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	_ = os.WriteFile(filepath.Join(jc, "active_pids", "session_odd"), []byte("not a pid"), 0o644)
	plan, _ := srv.SleepPlan(context.Background(), time.Now())
	got := map[string]bool{}
	for _, p := range plan.Sessions {
		got[p.ID] = true
	}
	if !got["session_stale"] || got["session_alive"] || got["session_odd"] || len(got) != 1 {
		t.Fatalf("picked %v: a dead marker must not protect, a live or unreadable one must", got)
	}
}
