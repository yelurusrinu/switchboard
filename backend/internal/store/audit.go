package store

import (
	"context"
	"strings"
)

/**
 * The audit trail: one row for every change made through the app's API, and
 * a run history with an event for every item Sleep touched.
 *
 * Rows say who (actor and how: the app, a paired phone, a token, the nightly
 * timer), what (the route and the thing it named), and how it ended. They
 * never carry request or reply bodies, so a message's words or a draft's text
 * are not copied into the log. Kept until a person clears them: an audit
 * trail that deletes itself is not one.
 */
type AuditEntry struct {
	ID        int64  `json:"id"`
	At        string `json:"at"`
	Actor     string `json:"actor"`
	Via       string `json:"via"`
	Area      string `json:"area"`
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"`
	Status    int    `json:"status,omitempty"`
	Outcome   string `json:"outcome"`
	RequestID string `json:"requestId,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// AddAudit records one row. It never fails the caller: a log that breaks the action it logs is worse than a gap.
func (s *Store) AddAudit(ctx context.Context, e AuditEntry) {
	if e.At == "" {
		e.At = nowRFC()
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_log (at, actor, via, area, action, target, status, outcome, request_id, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.At, e.Actor, e.Via, e.Area, e.Action, truncateText(e.Target, 300), e.Status, e.Outcome, e.RequestID, seal(truncateText(e.Detail, 1000)))
}

// AuditFilter narrows the log. Before is an id: rows older than it (for paging).
type AuditFilter struct {
	Area   string
	Before int64
	Limit  int
}

// AuditLog lists rows newest first.
func (s *Store) AuditLog(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	q := `SELECT id, at, actor, via, area, action, target, status, outcome, request_id, detail FROM audit_log WHERE 1=1`
	var args []any
	if f.Area != "" {
		q += ` AND area = ?`
		args = append(args, f.Area)
	}
	if f.Before > 0 {
		q += ` AND id < ?`
		args = append(args, f.Before)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var detail string
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Via, &e.Area, &e.Action, &e.Target, &e.Status, &e.Outcome, &e.RequestID, &detail); err != nil {
			return nil, err
		}
		e.Detail = open(detail)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AuditAreas lists the areas that have rows, with counts, for the filter.
func (s *Store) AuditAreas(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT area, COUNT(1) FROM audit_log GROUP BY area`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var a string
		var n int
		if err := rows.Scan(&a, &n); err != nil {
			return nil, err
		}
		out[a] = n
	}
	return out, rows.Err()
}

// SleepRunRow is one Sleep run in the history: what it did, and whether it was undone.
type SleepRunRow struct {
	Run      string `json:"run"`
	At       string `json:"at"`
	Trigger  string `json:"trigger"` // "nightly" or "manual"
	Tasks    int    `json:"tasks"`
	Sessions int    `json:"sessions"`
	Archived int    `json:"archived"`
	Memories int    `json:"memories"`
	Lessons  int    `json:"lessons"`
	Failed   int    `json:"failed"`
	Bytes    int64  `json:"bytes"`
	UndoneAt string `json:"undoneAt,omitempty"`
}

// SleepEvent is one thing a run did to one item (or Undo did to put it back).
type SleepEvent struct {
	ID      int64  `json:"id"`
	Run     string `json:"run"`
	At      string `json:"at"`
	Kind    string `json:"kind"` // task_closed, session_moved, session_archived, memory_removed, lessons_kept, check_failed
	Target  string `json:"target"`
	Title   string `json:"title,omitempty"`
	Outcome string `json:"outcome"` // done, failed, skipped, restored
	Note    string `json:"note,omitempty"`
}

// SaveSleepRun writes (or rewrites) a run's row.
func (s *Store) SaveSleepRun(ctx context.Context, r SleepRunRow) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO sleep_runs (run, at, trigger, tasks, sessions, archived, memories, lessons, failed, bytes, undone_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Run, r.At, r.Trigger, r.Tasks, r.Sessions, r.Archived, r.Memories, r.Lessons, r.Failed, r.Bytes, r.UndoneAt)
	return err
}

// MarkSleepRunUndone stamps the run as put back.
func (s *Store) MarkSleepRunUndone(ctx context.Context, run string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sleep_runs SET undone_at = ? WHERE run = ?`, nowRFC(), run)
	return err
}

// AddSleepEvents writes a run's events in one go.
func (s *Store) AddSleepEvents(ctx context.Context, events []SleepEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO sleep_events (run, at, kind, target, title, outcome, note) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range events {
		if e.At == "" {
			e.At = nowRFC()
		}
		if _, err := stmt.ExecContext(ctx, e.Run, e.At, e.Kind, truncateText(e.Target, 300), seal(truncateText(e.Title, 200)), e.Outcome, truncateText(e.Note, 300)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SleepRuns lists runs newest first.
func (s *Store) SleepRuns(ctx context.Context, limit int) ([]SleepRunRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, `SELECT run, at, trigger, tasks, sessions, archived, memories, lessons, failed, bytes, undone_at FROM sleep_runs ORDER BY at DESC, run DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SleepRunRow{}
	for rows.Next() {
		var r SleepRunRow
		if err := rows.Scan(&r.Run, &r.At, &r.Trigger, &r.Tasks, &r.Sessions, &r.Archived, &r.Memories, &r.Lessons, &r.Failed, &r.Bytes, &r.UndoneAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SleepEvents lists a run's events in the order they happened, a page at a time.
func (s *Store) SleepEvents(ctx context.Context, run, kind string, after int64, limit int) ([]SleepEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := `SELECT id, run, at, kind, target, title, outcome, note FROM sleep_events WHERE run = ? AND id > ?`
	args := []any{run, after}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY id LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SleepEvent{}
	for rows.Next() {
		var e SleepEvent
		var title string
		if err := rows.Scan(&e.ID, &e.Run, &e.At, &e.Kind, &e.Target, &title, &e.Outcome, &e.Note); err != nil {
			return nil, err
		}
		e.Title = open(title)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SleepEventCounts says how many events a run has of each kind.
func (s *Store) SleepEventCounts(ctx context.Context, run string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, COUNT(1) FROM sleep_events WHERE run = ? GROUP BY kind`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// AuditArea turns /api/v1/<area>/... into its area, for the log's filter.
func AuditArea(path string) string {
	p := strings.TrimPrefix(path, "/api/v1/")
	if i := strings.IndexAny(p, "/?"); i >= 0 {
		p = p[:i]
	}
	if p == "" {
		return "app"
	}
	return p
}
