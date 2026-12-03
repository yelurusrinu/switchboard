package store

import (
	"context"
	"path/filepath"
	"testing"
)

func openTaskStore(t *testing.T) *Store {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func byTitle(tasks []*Task) map[string]*Task {
	out := map[string]*Task{}
	for _, t := range tasks {
		out[t.Title] = t
	}
	return out
}

func TestSyncUpdatesByKeyAndMarksGone(t *testing.T) {
	db := openTaskStore(t)
	ctx := context.Background()
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, []SourceTask{
		{Key: "1", Title: "write tests", State: "open"},
		{Key: "2", Title: "ship", State: "open"},
	}, false)
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, []SourceTask{
		{Key: "1", Title: "write tests", State: "completed"},
	}, false)
	all, _ := db.Tasks(ctx, nil)
	if len(all) != 2 {
		t.Fatalf("re-sync duplicated tasks: %d", len(all))
	}
	got := byTitle(all)
	if got["write tests"].Status != TaskDone {
		t.Errorf("completed item not done: %s", got["write tests"].Status)
	}
	if got["ship"].Status != TaskDone {
		t.Errorf("item no longer listed should read done, got %s", got["ship"].Status)
	}
}

func TestPersonClosingWinsOverTheAgent(t *testing.T) {
	db := openTaskStore(t)
	ctx := context.Background()
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePage, []SourceTask{{Key: "k", Title: "call vendor", State: "open"}}, true)
	all, _ := db.Tasks(ctx, nil)
	if _, err := db.SetTaskUserState(ctx, all[0].ID, TaskUserClosed, "u1"); err != nil {
		t.Fatal(err)
	}
	// The agent's next turn still lists it as open.
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePage, []SourceTask{{Key: "k", Title: "call vendor", State: "open"}}, true)
	got, _ := db.Task(ctx, all[0].ID)
	if got.Status != TaskUserClosed || got.NeedsYou {
		t.Fatalf("closed task reopened by the agent: %s needsYou=%v", got.Status, got.NeedsYou)
	}
	// Told once, then not again.
	first, _ := db.TasksToAnnounce(ctx, "s1")
	second, _ := db.TasksToAnnounce(ctx, "s1")
	if len(first) != 1 || len(second) != 0 {
		t.Fatalf("announce: first=%d second=%d", len(first), len(second))
	}
}

func TestNeedsYouRules(t *testing.T) {
	db := openTaskStore(t)
	ctx := context.Background()
	// A plan item mid-turn does not need you; once the turn ends and it is
	// still open, it does.
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, []SourceTask{{Key: "1", Title: "step", State: "open"}}, false)
	counts, _ := db.NeedsYouCounts(ctx)
	if counts["s1"] != 0 {
		t.Fatalf("mid-turn plan item counted: %v", counts)
	}
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, []SourceTask{{Key: "1", Title: "step", State: "open"}}, true)
	counts, _ = db.NeedsYouCounts(ctx)
	if counts["s1"] != 1 {
		t.Fatalf("plan item left open after the turn not counted: %v", counts)
	}
	// Waiting and blocked do not count; a manual open task does.
	_ = db.SyncTasks(ctx, "s2", "p", TaskSourcePage, []SourceTask{
		{Key: "a", Title: "w", State: "waiting"}, {Key: "b", Title: "b", State: "blocked"},
	}, true)
	_, _ = db.AddTask(ctx, "s3", "p", "remember to deploy", "", "")
	counts, _ = db.NeedsYouCounts(ctx)
	if counts["s2"] != 0 || counts["s3"] != 1 {
		t.Fatalf("counts wrong: %v", counts)
	}
	// Completing the last one clears it.
	all, _ := db.Tasks(ctx, []string{"s3"})
	_, _ = db.SetTaskUserState(ctx, all[0].ID, TaskUserDone, "u")
	counts, _ = db.NeedsYouCounts(ctx)
	if counts["s3"] != 0 {
		t.Fatalf("completing the last task did not clear needs-you: %v", counts)
	}
	// Reopening brings it back.
	_, _ = db.SetTaskUserState(ctx, all[0].ID, "", "u")
	counts, _ = db.NeedsYouCounts(ctx)
	if counts["s3"] != 1 {
		t.Fatalf("reopen did not restore: %v", counts)
	}
}

// An item the agent is on shows as running and cannot count toward Needs you;
// once its turn ends with it still marked in progress, it is open work again.
func TestInProgressTaskRunsThenReopensAfterTheTurn(t *testing.T) {
	db := openTaskStore(t)
	ctx := context.Background()
	items := []SourceTask{{Key: "1", Title: "Wire the endpoint", State: "in_progress"}}

	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, items, false) // mid-turn
	all, _ := db.Tasks(ctx, nil)
	if all[0].Status != TaskInProgress || all[0].NeedsYou || !all[0].SourceInProgress() {
		t.Fatalf("mid-turn: %+v", all[0])
	}

	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, items, true) // turn over
	all, _ = db.Tasks(ctx, nil)
	if all[0].Status != TaskOpen || !all[0].NeedsYou {
		t.Fatalf("after the turn: %+v", all[0])
	}

	// A new turn picks it up again: running, and not the user's to close.
	_ = db.SyncTasks(ctx, "s1", "p", TaskSourcePlan, items, false)
	all, _ = db.Tasks(ctx, nil)
	if all[0].Status != TaskInProgress {
		t.Fatalf("picked up again: %+v", all[0])
	}
}
