package store

import (
	"context"
	"errors"
	"time"
)

// DayPlanEntry is what the person set for one task on one day.
type DayPlanEntry struct {
	TaskID   string `json:"taskId"`
	Day      string `json:"day"` // YYYY-MM-DD
	StartMin int    `json:"start"`
	Minutes  int    `json:"minutes"`
	Priority int    `json:"priority"`
}

// DayPlan returns what is set for a day (only tasks the person placed, sized or ranked).
func (s *Store) DayPlan(ctx context.Context, day string) (map[string]DayPlanEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT task_id, day, start_min, minutes, priority FROM day_plan WHERE day = ?`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]DayPlanEntry{}
	for rows.Next() {
		var e DayPlanEntry
		if err := rows.Scan(&e.TaskID, &e.Day, &e.StartMin, &e.Minutes, &e.Priority); err != nil {
			return nil, err
		}
		out[e.TaskID] = e
	}
	return out, rows.Err()
}

// SetDayPlan sets one task's plan for a day. A start below zero means "not placed";
// an entry with nothing set (not placed, no length, no priority) is removed.
func (s *Store) SetDayPlan(ctx context.Context, e DayPlanEntry) error {
	if e.TaskID == "" || len(e.Day) != 10 {
		return errors.New("a task and a day are needed")
	}
	if e.StartMin < -1 || e.StartMin >= 24*60 {
		return errors.New("start is a time within the day")
	}
	if e.Minutes < 0 || e.Minutes > 12*60 {
		return errors.New("minutes is between 0 and 720")
	}
	if e.Priority < 0 || e.Priority > 3 {
		return errors.New("priority is 1 (first), 2, 3 (later), or 0 for none")
	}
	if e.StartMin < 0 && e.Minutes == 0 && e.Priority == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM day_plan WHERE task_id = ? AND day = ?`, e.TaskID, e.Day)
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO day_plan (task_id, day, start_min, minutes, priority, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(task_id, day) DO UPDATE SET start_min = excluded.start_min, minutes = excluded.minutes,
			priority = excluded.priority, updated_at = excluded.updated_at`,
		e.TaskID, e.Day, e.StartMin, e.Minutes, e.Priority, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
