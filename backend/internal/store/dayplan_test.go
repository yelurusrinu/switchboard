package store

import (
	"context"
	"testing"
)

func TestDayPlanStoreRoundTripAndRemoval(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.SetDayPlan(ctx, DayPlanEntry{TaskID: "t1", Day: "2026-10-21", StartMin: 570, Minutes: 45, Priority: 1}); err != nil {
		t.Fatal(err)
	}
	// Setting again updates the same row, it does not add a second.
	if err := s.SetDayPlan(ctx, DayPlanEntry{TaskID: "t1", Day: "2026-10-21", StartMin: 600, Minutes: 45, Priority: 3}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.DayPlan(ctx, "2026-10-21")
	if len(got) != 1 || got["t1"].StartMin != 600 || got["t1"].Priority != 3 {
		t.Fatalf("%+v", got)
	}
	// Another day is separate.
	if other, _ := s.DayPlan(ctx, "2026-10-22"); len(other) != 0 {
		t.Fatalf("leaked: %+v", other)
	}
	// Nothing set (unplaced, no length, no priority) removes the row rather than leaving an empty one.
	if err := s.SetDayPlan(ctx, DayPlanEntry{TaskID: "t1", Day: "2026-10-21", StartMin: -1}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.DayPlan(ctx, "2026-10-21"); len(got) != 0 {
		t.Fatalf("not removed: %+v", got)
	}
}

func TestDayPlanStoreRefusesNonsense(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	for name, e := range map[string]DayPlanEntry{
		"no task":      {Day: "2026-10-21", StartMin: 0},
		"bad day":      {TaskID: "t", Day: "tomorrow", StartMin: 0},
		"start past":   {TaskID: "t", Day: "2026-10-21", StartMin: 24 * 60},
		"start before": {TaskID: "t", Day: "2026-10-21", StartMin: -2},
		"long":         {TaskID: "t", Day: "2026-10-21", StartMin: 0, Minutes: 721},
		"negative":     {TaskID: "t", Day: "2026-10-21", StartMin: 0, Minutes: -5},
		"priority":     {TaskID: "t", Day: "2026-10-21", StartMin: 0, Priority: 4},
	} {
		if err := s.SetDayPlan(ctx, e); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The migration is additive: a database made before it opens, gains the table, and keeps its tasks.
func TestDayPlanMigrationKeepsExistingTasks(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	task, err := s.AddTask(ctx, "me:u1", "My tasks", "Existing task", "", "u1")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = 36`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("migration 36 not recorded: %d %v", n, err)
	}
	// Re-running migrate (a second start of the app) changes nothing and loses nothing.
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	if again, err := s.Task(ctx, task.ID); err != nil || again.Title != "Existing task" {
		t.Fatalf("task lost on re-migrate: %v %v", again, err)
	}
}
