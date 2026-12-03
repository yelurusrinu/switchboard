package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

/**
 * Pending tasks (ROADMAP X1).
 *
 * A task comes from one of three sources, and whoever produced it, a person's
 * decision about it is final:
 *
 *   - "plan":    the agent's todo list for a session
 *   - "page":    an unchecked item on one of the session's pending pages
 *   - "manual":  added by a person
 *
 * Sources are synced in: SyncTasks is told what a source currently lists and
 * brings the table in line, updating by source_key rather than adding
 * duplicates, and marking items the source no longer lists as gone. It never
 * touches user_state, which is how "closed by a person" survives the agent
 * rewriting its list every turn.
 */

const (
	TaskSourcePlan   = "plan"
	TaskSourcePage   = "page"
	TaskSourceManual = "manual"
)

// Task states, as the source reports them.
const (
	TaskOpen = "open"
	// TaskInProgress is an item the agent says it is working on right now.
	// It is shown as running and cannot be completed or closed while the
	// agent is on it; once its turn has ended with the item still marked in
	// progress, it is simply open again (the agent stopped mid-item).
	TaskInProgress = "in_progress"
	TaskWaiting    = "waiting"
	TaskBlocked    = "blocked"
	TaskDone       = "done"
)

// A person's decision, which overrides the source.
const (
	TaskUserDone   = "done"
	TaskUserClosed = "closed"
)

var ErrTaskNotFound = errors.New("task not found")

type Task struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	Project   string `json:"project"`
	Source    string `json:"source"`
	SourceKey string `json:"-"`
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	Owner     string `json:"owner,omitempty"`
	// Status is the one state the UI shows: open, waiting, blocked, done or
	// closed, with a person's decision taking precedence over the source's.
	Status   string `json:"status"`
	ClosedBy string `json:"closedBy,omitempty"`
	// NeedsYou says this task makes its session "Needs you".
	NeedsYou  bool      `json:"needsYou"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	state        string
	userState    string
	seenOpenIdle bool
	gone         bool
}

/**
 * status and needsYou, derived in one place so the list, the counts and the
 * session's Needs-you flag cannot disagree.
 *
 * Needs you is an open task only (waiting and blocked are with someone
 * else), and for the agent's own plan only once it has survived a turn ending
 * (`seen_open_idle`): otherwise every running session would need you for the
 * steps it is about to take itself.
 */
func (t *Task) derive() {
	switch {
	case t.userState != "":
		t.Status = t.userState
	case t.gone && t.state != TaskDone:
		// The source stopped listing it without a person closing it: the
		// agent finished or dropped it. Shown as done so the open list is the
		// source's current truth.
		t.Status = TaskDone
	case t.state == TaskInProgress && t.seenOpenIdle:
		// Still "in progress" after the turn ended: nobody is working on it.
		t.Status = TaskOpen
	default:
		t.Status = t.state
	}
	t.NeedsYou = t.Status == TaskOpen && (t.Source != TaskSourcePlan || t.seenOpenIdle)
}

// SourceInProgress says the source lists this item as being worked on, which
// the API combines with the session's live state.
func (t *Task) SourceInProgress() bool {
	return t.state == TaskInProgress && t.userState == "" && !t.gone
}

// SourceTask is one item as a source currently lists it.
type SourceTask struct {
	Key    string
	Title  string
	Detail string
	Owner  string
	State  string
}

func nowText() string { return time.Now().UTC().Format(time.RFC3339Nano) }

/**
 * SyncTasks brings one source's tasks for a session in line with what it lists.
 *
 * idle says the session is not mid-turn: plan items still open then are
 * marked as having survived a turn, which is what lets them count toward
 * Needs you.
 */
func (s *Store) SyncTasks(ctx context.Context, sessionID, project, source string, items []SourceTask, idle bool) error {
	if source == TaskSourceManual {
		return errors.New("manual tasks are not synced")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := nowText()
	listed := map[string]bool{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		title := strings.TrimSpace(item.Title)
		if key == "" || title == "" {
			continue
		}
		listed[key] = true
		state := normaliseState(item.State)
		seen := 0
		if idle && (state == TaskOpen || state == TaskInProgress) {
			seen = 1
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO tasks (id, server_id, session_id, project, source, source_key, title, detail, owner, state, seen_open_idle, created_at, updated_at)
			VALUES (?, 'local', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(server_id, session_id, source, source_key) WHERE source_key <> '' DO UPDATE SET
				project = excluded.project,
				title = excluded.title,
				detail = excluded.detail,
				owner = excluded.owner,
				state = excluded.state,
				gone = 0,
				-- Open items keep having survived a turn; an in-progress item
				-- reflects now: running while the agent writes its list,
				-- open once the list has sat unchanged past a turn.
				seen_open_idle = CASE
					WHEN excluded.state = 'open' THEN MAX(tasks.seen_open_idle, excluded.seen_open_idle)
					WHEN excluded.state = 'in_progress' THEN excluded.seen_open_idle
					ELSE 0 END,
				updated_at = CASE WHEN tasks.state <> excluded.state OR tasks.title <> excluded.title OR tasks.gone = 1 THEN excluded.updated_at ELSE tasks.updated_at END`,
			uuid.NewString(), sessionID, project, source, key, title, item.Detail, item.Owner, state, seen, now, now)
		if err != nil {
			return fmt.Errorf("sync task: %w", err)
		}
	}

	// Anything this source used to list and no longer does.
	rows, err := tx.QueryContext(ctx,
		`SELECT id, source_key FROM tasks WHERE server_id = 'local' AND session_id = ? AND source = ? AND gone = 0`,
		sessionID, source)
	if err != nil {
		return err
	}
	var goneIDs []string
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			rows.Close()
			return err
		}
		if !listed[key] {
			goneIDs = append(goneIDs, id)
		}
	}
	rows.Close()
	for _, id := range goneIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET gone = 1, updated_at = ? WHERE id = ?`, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func normaliseState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "done", "completed", "complete", "cancelled", "canceled", "skipped":
		return TaskDone
	case "in_progress", "in-progress", "inprogress", "active", "doing", "running":
		return TaskInProgress
	case "waiting":
		return TaskWaiting
	case "blocked":
		return TaskBlocked
	default:
		return TaskOpen
	}
}

// AddTask records a task a person wrote.
func (s *Store) AddTask(ctx context.Context, sessionID, project, title, detail, owner string) (*Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, errors.New("a task needs a title")
	}
	id := uuid.NewString()
	now := nowText()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO tasks (id, server_id, session_id, project, source, title, detail, owner, state, created_at, updated_at)
		VALUES (?, 'local', ?, ?, 'manual', ?, ?, ?, 'open', ?, ?)`,
		id, sessionID, project, title, strings.TrimSpace(detail), owner, now, now); err != nil {
		return nil, err
	}
	return s.Task(ctx, id)
}

/**
 * SetTaskUserState records a person completing, closing or reopening a task.
 *
 * Reopening clears the decision, so the source's own state shows again.
 * Closing a plan or page task marks it for telling the agent on its next turn.
 */
func (s *Store) SetTaskUserState(ctx context.Context, id, userState, by string) (*Task, error) {
	switch userState {
	case TaskUserDone, TaskUserClosed, "":
	default:
		return nil, fmt.Errorf("unknown task state %q", userState)
	}
	closedBy := by
	if userState == "" {
		closedBy = ""
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET user_state = ?, closed_by = ?, agent_notified = 0, updated_at = ? WHERE id = ?`,
		userState, closedBy, nowText(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrTaskNotFound
	}
	return s.Task(ctx, id)
}

const taskColumns = `id, session_id, project, source, source_key, title, detail, owner, state, user_state, closed_by, seen_open_idle, gone, created_at, updated_at`

func scanTask(scan func(...any) error) (*Task, error) {
	var t Task
	var created, updated string
	var seen, gone int
	if err := scan(&t.ID, &t.SessionID, &t.Project, &t.Source, &t.SourceKey, &t.Title, &t.Detail, &t.Owner,
		&t.state, &t.userState, &t.ClosedBy, &seen, &gone, &created, &updated); err != nil {
		return nil, err
	}
	t.seenOpenIdle, t.gone = seen == 1, gone == 1
	t.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	t.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	t.derive()
	return &t, nil
}

func (s *Store) Task(ctx context.Context, id string) (*Task, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id)
	t, err := scanTask(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	return t, err
}

/**
 * Tasks lists tasks, newest activity first. sessionIDs limits to those
 * sessions (nil means all); the caller applies visibility and filters, since
 * status is derived and cannot be compared in SQL alone.
 */
func (s *Store) Tasks(ctx context.Context, sessionIDs []string) ([]*Task, error) {
	query := `SELECT ` + taskColumns + ` FROM tasks WHERE server_id = 'local'`
	var args []any
	if sessionIDs != nil {
		if len(sessionIDs) == 0 {
			return []*Task{}, nil
		}
		query += ` AND session_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(sessionIDs)), ",") + `)`
		for _, id := range sessionIDs {
			args = append(args, id)
		}
	}
	query += ` ORDER BY updated_at DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Task{}
	for rows.Next() {
		t, err := scanTask(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// NeedsYouCounts is the number of Needs-you tasks per session.
func (s *Store) NeedsYouCounts(ctx context.Context) (map[string]int, error) {
	all, err := s.Tasks(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, t := range all {
		if t.NeedsYou {
			out[t.SessionID]++
		}
	}
	return out, nil
}

/**
 * TasksToAnnounce returns plan and page tasks a person has closed or completed
 * and the agent has not been told about, and marks them as told. Called when
 * a message is about to be sent to the session.
 */
func (s *Store) TasksToAnnounce(ctx context.Context, sessionID string) ([]*Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM tasks
		WHERE server_id = 'local' AND session_id = ? AND user_state <> '' AND agent_notified = 0 AND source <> 'manual'`, sessionID)
	if err != nil {
		return nil, err
	}
	var out []*Task
	for rows.Next() {
		t, err := scanTask(rows.Scan)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	for _, t := range out {
		if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET agent_notified = 1 WHERE id = ?`, t.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

/**
 * UnannounceTasks undoes TasksToAnnounce for a message that was never
 * delivered, so the note goes out with the next one instead of being lost.
 */
func (s *Store) UnannounceTasks(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET agent_notified = 0 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}
