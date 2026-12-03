package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

/**
 * Schedule is a prompt that runs on its own (ROADMAP A1): on some weekdays
 * at a time, or every N minutes. Each run starts a session with the prompt
 * (filed in a group named after the schedule), or sends it to one existing
 * session when SessionID is set.
 */
type Schedule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prompt     string `json:"prompt"`
	Runtime    string `json:"runtime"`
	WorkingDir string `json:"workingDir"`
	// SessionID: send each run to this session instead of starting a new one.
	SessionID string `json:"sessionId,omitempty"`
	// Days are weekdays (0 = Sunday) for AtTime; empty with EveryMinutes set.
	Days []int `json:"days"`
	// AtTime is "HH:MM", local time.
	AtTime       string     `json:"atTime,omitempty"`
	EveryMinutes int        `json:"everyMinutes,omitempty"`
	Enabled      bool       `json:"enabled"`
	NextRunAt    *time.Time `json:"nextRunAt,omitempty"`
	LastRunAt    *time.Time `json:"lastRunAt,omitempty"`
	LastSession  string     `json:"lastSessionId,omitempty"`
	LastError    string     `json:"lastError,omitempty"`
	Runs         int        `json:"runs"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// Validate checks the rule is one that can run.
func (sc Schedule) Validate() error {
	if strings.TrimSpace(sc.Name) == "" || strings.TrimSpace(sc.Prompt) == "" {
		return errors.New("a schedule needs a name and a prompt")
	}
	if sc.EveryMinutes > 0 {
		if sc.EveryMinutes < 15 {
			return errors.New("the shortest interval is 15 minutes")
		}
		return nil
	}
	if len(sc.Days) == 0 {
		return errors.New("pick at least one day")
	}
	for _, d := range sc.Days {
		if d < 0 || d > 6 {
			return errors.New("days are 0 (Sunday) to 6")
		}
	}
	if _, _, err := parseHM(sc.AtTime); err != nil {
		return err
	}
	return nil
}

func parseHM(s string) (int, int, error) {
	h, m, ok := strings.Cut(s, ":")
	hh, e1 := strconv.Atoi(h)
	mm, e2 := strconv.Atoi(m)
	if !ok || e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, fmt.Errorf("time must be HH:MM, not %q", s)
	}
	return hh, mm, nil
}

// Next is the first time after `after` the rule fires (in loc).
func (sc Schedule) Next(after time.Time, loc *time.Location) time.Time {
	if sc.EveryMinutes > 0 {
		return after.Add(time.Duration(sc.EveryMinutes) * time.Minute).Truncate(time.Minute)
	}
	hh, mm, err := parseHM(sc.AtTime)
	if err != nil || len(sc.Days) == 0 {
		return time.Time{}
	}
	days := map[int]bool{}
	for _, d := range sc.Days {
		days[d] = true
	}
	t := after.In(loc)
	for i := 0; i < 8; i++ {
		day := time.Date(t.Year(), t.Month(), t.Day()+i, hh, mm, 0, 0, loc)
		if day.After(after) && days[int(day.Weekday())] {
			return day
		}
	}
	return time.Time{}
}

func joinDays(d []int) string {
	parts := make([]string, len(d))
	for i, v := range d {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func splitDays(s string) []int {
	out := []int{}
	for _, p := range strings.Split(s, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func fmtTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTimePtr(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	return &t
}

const scheduleCols = `id, name, prompt, runtime, working_dir, session_id, days, at_time, every_minutes, enabled, next_run_at, last_run_at, last_session_id, last_error, runs, created_at`

func scanSchedule(row interface{ Scan(...any) error }) (*Schedule, error) {
	var sc Schedule
	var days, next, last, created string
	var enabled int
	if err := row.Scan(&sc.ID, &sc.Name, &sc.Prompt, &sc.Runtime, &sc.WorkingDir, &sc.SessionID, &days, &sc.AtTime, &sc.EveryMinutes, &enabled, &next, &last, &sc.LastSession, &sc.LastError, &sc.Runs, &created); err != nil {
		return nil, err
	}
	sc.Days = splitDays(days)
	sc.Enabled = enabled != 0
	sc.NextRunAt, sc.LastRunAt = parseTimePtr(next), parseTimePtr(last)
	sc.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return &sc, nil
}

// Schedules lists every schedule, by name.
func (s *Store) Schedules(ctx context.Context) ([]*Schedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+scheduleCols+` FROM schedules ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Schedule{}
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// ErrScheduleNotFound is returned for an unknown id.
var ErrScheduleNotFound = errors.New("no such schedule")

// ScheduleByID returns one schedule.
func (s *Store) ScheduleByID(ctx context.Context, id string) (*Schedule, error) {
	sc, err := scanSchedule(s.db.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM schedules WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrScheduleNotFound
	}
	return sc, err
}

// PutSchedule creates or replaces a schedule's rule (keeping its run history).
func (s *Store) PutSchedule(ctx context.Context, sc Schedule) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	enabled := 0
	if sc.Enabled {
		enabled = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO schedules (id, name, prompt, runtime, working_dir, session_id, days, at_time, every_minutes, enabled, next_run_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, prompt = excluded.prompt, runtime = excluded.runtime, working_dir = excluded.working_dir,
			session_id = excluded.session_id, days = excluded.days, at_time = excluded.at_time, every_minutes = excluded.every_minutes,
			enabled = excluded.enabled, next_run_at = excluded.next_run_at, updated_at = excluded.updated_at`,
		sc.ID, sc.Name, sc.Prompt, sc.Runtime, sc.WorkingDir, sc.SessionID, joinDays(sc.Days), sc.AtTime, sc.EveryMinutes, enabled, fmtTime(sc.NextRunAt), now, now)
	return err
}

// RecordScheduleRun notes a run's outcome and the next due time.
func (s *Store) RecordScheduleRun(ctx context.Context, id string, ranAt time.Time, sessionID, runErr string, next *time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE schedules SET last_run_at = ?, last_session_id = CASE WHEN ? = '' THEN last_session_id ELSE ? END,
		last_error = ?, runs = runs + 1, next_run_at = ?, updated_at = ? WHERE id = ?`,
		fmtTime(&ranAt), sessionID, sessionID, runErr, fmtTime(next), time.Now().UTC().Format(time.RFC3339Nano), id)
	return err
}

// SetScheduleNext moves a schedule's next run (a skipped, missed run).
func (s *Store) SetScheduleNext(ctx context.Context, id string, next *time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE schedules SET next_run_at = ? WHERE id = ?`, fmtTime(next), id)
	return err
}

// DeleteSchedule removes one.
func (s *Store) DeleteSchedule(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, id)
	return err
}
