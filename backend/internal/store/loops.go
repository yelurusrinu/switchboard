package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DefaultLoopRounds is how many rounds a loop gets unless it says otherwise.
const DefaultLoopRounds = 5

// Loop states.
const (
	LoopRunning   = "running"        // a role is working
	LoopApproval  = "needs_approval" // a role says it is approvable: the person confirms
	LoopDisagree  = "needs_you"      // the roles disagree or are stuck: the person decides
	LoopMaxRounds = "max_rounds"     // ran out of rounds: the person decides
	LoopDone      = "done"           // the person accepted it
	LoopStopped   = "stopped"
	LoopFailed    = "failed"
)

// LoopRole is one participant. Roles take turns in order, then it starts over.
type LoopRole struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Instruction string `json:"instruction"`
	SessionID   string `json:"sessionId,omitempty"`
}

// Loop is work handed back and forth between roles.
type Loop struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Brief      string     `json:"brief"`
	Workdir    string     `json:"workdir"`
	ItemID     string     `json:"itemId,omitempty"`
	State      string     `json:"state"`
	Turn       int        `json:"turn"` // how many hand-offs so far
	MaxRounds  int        `json:"maxRounds"`
	Note       string     `json:"note,omitempty"`
	GateTask   string     `json:"gateTask,omitempty"` // the open task that asks the person to decide, while the loop waits
	CreatedAt  string     `json:"createdAt"`
	FinishedAt string     `json:"finishedAt,omitempty"`
	Roles      []LoopRole `json:"roles"`
	// Filled when listed, never stored: the project the folder belongs to, and the groups its sessions are in.
	Project string   `json:"project,omitempty"`
	Groups  []string `json:"groups,omitempty"`
}

// LoopEvent is one hand-off on the timeline.
type LoopEvent struct {
	ID      string `json:"id"`
	LoopID  string `json:"loopId"`
	Turn    int    `json:"turn"`
	Role    string `json:"role"`
	Verdict string `json:"verdict"`
	Text    string `json:"text"`
	At      string `json:"at"`
}

// Round is the 1-based round a hand-off count falls in (a round is every role once).
func (l Loop) Round() int {
	if len(l.Roles) == 0 {
		return 0
	}
	return l.Turn/len(l.Roles) + 1
}

// CreateLoop saves a loop with its roles. Sessions are filled in as they are made.
func (s *Store) CreateLoop(ctx context.Context, l Loop) (Loop, error) {
	l.Name, l.Brief, l.Workdir = strings.TrimSpace(l.Name), strings.TrimSpace(l.Brief), strings.TrimSpace(l.Workdir)
	if l.Name == "" {
		return l, errors.New("a loop needs a name")
	}
	if len(l.Roles) < 2 || len(l.Roles) > 4 {
		return l, errors.New("a loop needs two to four roles")
	}
	for i := range l.Roles {
		l.Roles[i].Index = i
		l.Roles[i].Name = strings.TrimSpace(l.Roles[i].Name)
		l.Roles[i].SessionID = strings.TrimSpace(l.Roles[i].SessionID)
		if l.Roles[i].Name == "" {
			return l, errors.New("every role needs a name")
		}
	}
	if l.MaxRounds <= 0 {
		l.MaxRounds = DefaultLoopRounds
	}
	l.ID, l.State, l.Turn = uuid.NewString(), LoopRunning, 0
	l.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO loops (id, name, brief, workdir, item_id, state, turn, max_rounds, note, created_at) VALUES (?, ?, ?, ?, ?, ?, 0, ?, '', ?)`,
		l.ID, seal(l.Name), seal(l.Brief), seal(l.Workdir), l.ItemID, l.State, l.MaxRounds, l.CreatedAt); err != nil {
		return l, err
	}
	for _, r := range l.Roles {
		if _, err := tx.ExecContext(ctx, `INSERT INTO loop_roles (loop_id, idx, name, instruction, session_id) VALUES (?, ?, ?, ?, ?)`,
			l.ID, r.Index, seal(r.Name), seal(r.Instruction), r.SessionID); err != nil {
			return l, err
		}
	}
	return l, tx.Commit()
}

// SetLoopRoleSession records the session a role runs in.
func (s *Store) SetLoopRoleSession(ctx context.Context, loopID string, idx int, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE loop_roles SET session_id = ? WHERE loop_id = ? AND idx = ?`, sessionID, loopID, idx)
	return err
}

const loopCols = `id, name, brief, workdir, item_id, state, turn, max_rounds, note, created_at, finished_at, gate_task`

type rowScanner interface{ Scan(dest ...any) error }

func scanLoop(r rowScanner) (Loop, error) {
	var l Loop
	err := r.Scan(&l.ID, &l.Name, &l.Brief, &l.Workdir, &l.ItemID, &l.State, &l.Turn, &l.MaxRounds, &l.Note, &l.CreatedAt, &l.FinishedAt, &l.GateTask)
	l.Name, l.Brief, l.Workdir, l.Note = open(l.Name), open(l.Brief), open(l.Workdir), open(l.Note)
	return l, err
}

func (s *Store) loopRoles(ctx context.Context, id string) ([]LoopRole, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT idx, name, instruction, session_id FROM loop_roles WHERE loop_id = ? ORDER BY idx`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoopRole
	for rows.Next() {
		var r LoopRole
		if err := rows.Scan(&r.Index, &r.Name, &r.Instruction, &r.SessionID); err != nil {
			return nil, err
		}
		r.Name, r.Instruction = open(r.Name), open(r.Instruction)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Loop reads one loop with its roles.
func (s *Store) Loop(ctx context.Context, id string) (Loop, error) {
	l, err := scanLoop(s.db.QueryRowContext(ctx, `SELECT `+loopCols+` FROM loops WHERE id = ?`, id))
	if err != nil {
		return l, err
	}
	l.Roles, err = s.loopRoles(ctx, id)
	return l, err
}

// Loops lists loops, newest first.
func (s *Store) Loops(ctx context.Context) ([]Loop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+loopCols+` FROM loops ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	var out []Loop
	for rows.Next() {
		l, err := scanLoop(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	rows.Close()
	for i := range out {
		out[i].Roles, _ = s.loopRoles(ctx, out[i].ID)
	}
	return out, nil
}

// LoopForSession finds the running loop a session is a role in, and which role.
func (s *Store) LoopForSession(ctx context.Context, sessionID string) (Loop, int, bool) {
	var id string
	var idx int
	err := s.db.QueryRowContext(ctx, `SELECT r.loop_id, r.idx FROM loop_roles r JOIN loops l ON l.id = r.loop_id WHERE r.session_id = ? AND l.state = ?`, sessionID, LoopRunning).Scan(&id, &idx)
	if err != nil {
		return Loop{}, 0, false
	}
	l, err := s.Loop(ctx, id)
	return l, idx, err == nil
}

// AdvanceLoop sets the state, the hand-off count and a note. A finished state stamps the time.
func (s *Store) AdvanceLoop(ctx context.Context, id, state string, turn int, note string) error {
	fin := ""
	if state != LoopRunning {
		fin = time.Now().UTC().Format(time.RFC3339Nano)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE loops SET state = ?, turn = ?, note = ?, finished_at = ? WHERE id = ?`, state, turn, seal(note), fin, id)
	return err
}

// AddLoopEvent appends a hand-off to the timeline.
func (s *Store) AddLoopEvent(ctx context.Context, e LoopEvent) error {
	e.ID, e.At = uuid.NewString(), time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `INSERT INTO loop_events (id, loop_id, turn, role, verdict, text, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.LoopID, e.Turn, seal(e.Role), e.Verdict, seal(e.Text), e.At)
	return err
}

// LoopEvents is a loop's timeline, oldest first.
func (s *Store) LoopEvents(ctx context.Context, id string) ([]LoopEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, loop_id, turn, role, verdict, text, at FROM loop_events WHERE loop_id = ? ORDER BY at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LoopEvent{}
	for rows.Next() {
		var e LoopEvent
		if err := rows.Scan(&e.ID, &e.LoopID, &e.Turn, &e.Role, &e.Verdict, &e.Text, &e.At); err != nil {
			return nil, err
		}
		e.Role, e.Text = open(e.Role), open(e.Text)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetLoopMaxRounds changes how many rounds a loop may run.
func (s *Store) SetLoopMaxRounds(ctx context.Context, id string, n int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE loops SET max_rounds = ? WHERE id = ?`, n, id)
	return err
}

// SetLoopGateTask records the task that asks the person to decide ("" once it is closed).
func (s *Store) SetLoopGateTask(ctx context.Context, id, taskID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE loops SET gate_task = ? WHERE id = ?`, taskID, id)
	return err
}

// LoopMemoryNote is one lesson a loop learned about a folder.
type LoopMemoryNote struct {
	ID        string `json:"id"`
	Workdir   string `json:"workdir"`
	Note      string `json:"note"`
	LoopID    string `json:"loopId,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// LoopMemoryMax is how many lessons are kept per folder: the newest. Old ones make way, so what roles are
// told stays short enough to be read.
const LoopMemoryMax = 20

// AddLoopMemory saves lessons for a folder, skipping ones already there, and trims to the newest LoopMemoryMax.
func (s *Store) AddLoopMemory(ctx context.Context, workdir, loopID string, notes []string) (int, error) {
	workdir = strings.TrimSpace(workdir)
	if workdir == "" {
		return 0, errors.New("a lesson belongs to a folder")
	}
	have, err := s.LoopMemory(ctx, workdir)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, n := range have {
		seen[strings.ToLower(n.Note)] = true
	}
	added := 0
	for _, n := range notes {
		n = strings.TrimSpace(n)
		if n == "" || len([]rune(n)) > 300 || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		if _, err := s.db.ExecContext(ctx, `INSERT INTO loop_memory (id, workdir, note, loop_id, created_at) VALUES (?, ?, ?, ?, ?)`,
			uuid.NewString(), seal(workdir), seal(n), loopID, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return added, err
		}
		added++
	}
	// Keep the newest.
	all, _ := s.LoopMemory(ctx, workdir)
	for i := 0; i < len(all)-LoopMemoryMax; i++ {
		_ = s.ForgetLoopMemory(ctx, all[i].ID)
	}
	return added, nil
}

// LoopMemory lists the lessons for a folder, oldest first. Ordered by when each was written, not by its timestamp text:
// RFC3339Nano drops trailing zeros, so "…05.12Z" sorts after "…05.123Z" and the newest could be trimmed away.
func (s *Store) LoopMemory(ctx context.Context, workdir string) ([]LoopMemoryNote, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, workdir, note, loop_id, created_at FROM loop_memory ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LoopMemoryNote{}
	for rows.Next() {
		var n LoopMemoryNote
		if err := rows.Scan(&n.ID, &n.Workdir, &n.Note, &n.LoopID, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Workdir, n.Note = open(n.Workdir), open(n.Note)
		if n.Workdir == strings.TrimSpace(workdir) {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

// ForgetLoopMemory removes one lesson.
func (s *Store) ForgetLoopMemory(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM loop_memory WHERE id = ?`, id)
	return err
}

// LoopsToLearnFrom lists loops that are over (accepted or stopped) and not yet read for lessons. One waiting for the
// person is not over: they may send it on.
func (s *Store) LoopsToLearnFrom(ctx context.Context) ([]Loop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+loopCols+` FROM loops WHERE distilled = 0 AND state IN (?, ?) ORDER BY created_at`,
		LoopDone, LoopStopped)
	if err != nil {
		return nil, err
	}
	var out []Loop
	for rows.Next() {
		l, err := scanLoop(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	rows.Close()
	return out, nil
}

// MarkLoopDistilled says a loop has been read for lessons.
func (s *Store) MarkLoopDistilled(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE loops SET distilled = 1 WHERE id = ?`, id)
	return err
}

// ActiveLoopSessions maps each session that is a role of a loop still going (working, or waiting for the person) to
// that loop. A finished loop (accepted, stopped, failed) lets its sessions go.
func (s *Store) ActiveLoopSessions(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.session_id, r.loop_id FROM loop_roles r JOIN loops l ON l.id = r.loop_id
		WHERE r.session_id != '' AND l.state NOT IN (?, ?, ?)`, LoopDone, LoopStopped, LoopFailed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var sid, lid string
		if err := rows.Scan(&sid, &lid); err != nil {
			return nil, err
		}
		out[sid] = lid
	}
	return out, rows.Err()
}
