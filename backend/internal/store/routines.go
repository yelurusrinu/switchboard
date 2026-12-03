package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Routine hands new mail in a group to an agent session to leave a draft. It can only ask for a DRAFT: the
// instruction is wrapped by the runner (api/routines.go) and never allows a send.
type Routine struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Space        string `json:"space"`
	Issue        string `json:"issue,omitempty"`
	AgentSession string `json:"agentSession"`
	AgentTitle   string `json:"agentTitle"`
	Instruction  string `json:"instruction"`
	// Description: the kind of mail it is for, in words ("a candidate cannot submit the pre-offer kit"). Optional,
	// like the group, but one of the two is needed; a mail has to pass each one that is set.
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"createdAt"`
	// Notes: what it learned it is NOT for ("Not for general vendor invoices"), each a short rule the person
	// confirmed after saying a match was wrong. Shown to the matcher with the description. Not part of SaveRoutine:
	// saving the form never changes them (SetRoutineNotes does).
	Notes []string `json:"notes,omitempty"`
	// Action is what it does with a message it takes: "agent" (hand it over, the default), "done", "ignore" (done and
	// read, quietly), "snooze" (for SnoozeHours) or "task". Only "agent" needs an agent and an instruction.
	Action string `json:"action,omitempty"`
	// Match is an optional filter in the search box's language ("from:support@ripplehire.com", "in:#ops"). A message
	// has to pass it as well as the group and the description, whichever are set. With only this set, no model is
	// asked: it is a rule.
	Match       string `json:"match,omitempty"`
	SnoozeHours int    `json:"snoozeHours,omitempty"`
	// Loop is what a "loop" action starts: who takes part, where they work and how many rounds at most.
	Loop *RoutineLoopSpec `json:"loop,omitempty"`
	// Filled when listed: the latest run, and how many are still running.
	Last    *RoutineRun `json:"last,omitempty"`
	Running int         `json:"running"`
}

// RoutineLoopSpec is the loop a routine starts for each message it takes.
type RoutineLoopSpec struct {
	Workdir   string     `json:"workdir"`
	MaxRounds int        `json:"maxRounds,omitempty"`
	Roles     []LoopRole `json:"roles"`
}

// What a routine can do with a message it takes.
const (
	RoutineAgent  = "agent"
	RoutineDone   = "done"
	RoutineIgnore = "ignore"
	RoutineSnooze = "snooze"
	RoutineTask   = "task"
	RoutineLoop   = "loop" // start a loop of agents from the message (see api/loops.go)
)

// RoutineActions are the actions a routine may have.
var RoutineActions = map[string]bool{RoutineAgent: true, RoutineDone: true, RoutineIgnore: true, RoutineSnooze: true, RoutineTask: true, RoutineLoop: true}

// Run states.
const (
	RunRunning    = "running"     // handed to the agent, waiting for it to finish
	RunDraftReady = "draft_ready" // the agent finished and a draft is on the mail
	RunNoDraft    = "no_draft"    // the agent finished but left no draft
	// RunReported: the agent finished on an item that has no drafts (Slack, Teams, GitHub, a ticket) and its
	// report is in its session. There is nothing to find on the item itself, so this is the honest end state.
	RunReported = "reported"
	// RunApplied: a routine that does something itself (done, ignore, snooze, task) did it. Nothing waits on an agent.
	RunApplied  = "applied"
	RunFailed   = "failed"    // could not be handed over
	RunTimedOut = "timed_out" // the agent never finished
)

// RoutineRun is one mail a routine took.
type RoutineRun struct {
	ID         string `json:"id"`
	RoutineID  string `json:"routineId"`
	ItemID     string `json:"itemId"`
	Subject    string `json:"subject"`
	State      string `json:"state"`
	Note       string `json:"note,omitempty"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
	Seen       bool   `json:"seen"`
	// Filled for the pet: which routine, and its agent.
	RoutineName  string `json:"routineName,omitempty"`
	AgentSession string `json:"agentSession,omitempty"`
	// SessionID is the agent session that took this message (the routine's agent, or a loop's first role), and LoopID the
	// loop it started, so the message can show how it is going and link to the work.
	SessionID string `json:"sessionId,omitempty"`
	LoopID    string `json:"loopId,omitempty"`
}

// SaveRoutine creates a routine, or changes the one with r.ID. A new routine only takes mail that arrives after it.
func (s *Store) SaveRoutine(ctx context.Context, r Routine) (Routine, error) {
	r.Name, r.Space, r.Issue = strings.TrimSpace(r.Name), strings.TrimSpace(r.Space), strings.TrimSpace(r.Issue)
	r.Description = strings.TrimSpace(r.Description)
	r.Match = strings.TrimSpace(r.Match)
	r.AgentSession, r.AgentTitle, r.Instruction = strings.TrimSpace(r.AgentSession), strings.TrimSpace(r.AgentTitle), strings.TrimSpace(r.Instruction)
	if r.Action == "" {
		r.Action = RoutineAgent
	}
	if !RoutineActions[r.Action] {
		return r, errors.New("that is not something a routine can do")
	}
	if r.Space == "" && r.Description == "" && r.Match == "" {
		return r, errors.New("a routine needs a group, a filter or a description")
	}
	switch r.Action {
	case RoutineAgent:
		if r.AgentSession == "" || r.Instruction == "" {
			return r, errors.New("a routine that hands over to an agent needs the agent and what it should do")
		}
		r.SnoozeHours = 0
	case RoutineLoop:
		if r.Loop == nil || len(r.Loop.Roles) < 2 || len(r.Loop.Roles) > 4 {
			return r, errors.New("a routine that starts a loop needs two to four roles")
		}
		for i := range r.Loop.Roles {
			r.Loop.Roles[i] = LoopRole{Index: i, Name: strings.TrimSpace(r.Loop.Roles[i].Name), Instruction: strings.TrimSpace(r.Loop.Roles[i].Instruction)}
			if r.Loop.Roles[i].Name == "" {
				return r, errors.New("every role needs a name")
			}
		}
		if r.Loop.MaxRounds < 1 || r.Loop.MaxRounds > 20 {
			r.Loop.MaxRounds = DefaultLoopRounds
		}
		r.SnoozeHours = 0
		r.AgentSession, r.AgentTitle, r.Instruction = "", "", ""
	case RoutineSnooze:
		if r.SnoozeHours < 1 || r.SnoozeHours > 24*60 {
			return r, errors.New("say how long to snooze for")
		}
		r.AgentSession, r.AgentTitle, r.Instruction = "", "", ""
	default:
		r.SnoozeHours = 0
		r.AgentSession, r.AgentTitle, r.Instruction = "", "", ""
	}
	if r.Action != RoutineLoop {
		r.Loop = nil
	}
	if r.Space == "" {
		r.Issue = ""
	}
	if r.Name == "" {
		r.Name = r.Space
		if r.Issue != "" {
			r.Name += " > " + r.Issue
		}
		if r.Name == "" {
			r.Name = r.Match
		}
		if r.Name == "" {
			r.Name = r.Description
		}
		if len([]rune(r.Name)) > 40 {
			r.Name = string([]rune(r.Name)[:40]) + "…"
		}
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
		if r.CreatedAt == "" {
			r.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
		_, err := s.db.ExecContext(ctx, `INSERT INTO routines (id, name, space, issue, agent_session, agent_title, instruction, description, enabled, created_at, action, match_query, snooze_hours, loop_spec) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, seal(r.Name), seal(r.Space), seal(r.Issue), r.AgentSession, seal(r.AgentTitle), seal(r.Instruction), seal(r.Description), boolInt(r.Enabled), r.CreatedAt, r.Action, seal(r.Match), r.SnoozeHours, seal(loopSpecJSON(r.Loop)))
		return r, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE routines SET name = ?, space = ?, issue = ?, agent_session = ?, agent_title = ?, instruction = ?, description = ?, enabled = ?, action = ?, match_query = ?, snooze_hours = ?, loop_spec = ? WHERE id = ?`,
		seal(r.Name), seal(r.Space), seal(r.Issue), r.AgentSession, seal(r.AgentTitle), seal(r.Instruction), seal(r.Description), boolInt(r.Enabled), r.Action, seal(r.Match), r.SnoozeHours, seal(loopSpecJSON(r.Loop)), r.ID)
	if err != nil {
		return r, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return r, errors.New("no such routine")
	}
	return r, nil
}

func scanRoutine(row interface{ Scan(...any) error }) (Routine, error) {
	var r Routine
	var en int
	var notes, spec string
	if err := row.Scan(&r.ID, &r.Name, &r.Space, &r.Issue, &r.AgentSession, &r.AgentTitle, &r.Instruction, &r.Description, &en, &r.CreatedAt, &notes, &r.Action, &r.Match, &r.SnoozeHours, &spec); err != nil {
		return r, err
	}
	r.Loop = parseLoopSpec(open(spec))
	r.Match = open(r.Match)
	if r.Action == "" {
		r.Action = RoutineAgent
	}
	for _, line := range strings.Split(open(notes), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			r.Notes = append(r.Notes, line)
		}
	}
	r.Name, r.Space, r.Issue, r.AgentTitle, r.Instruction, r.Description = open(r.Name), open(r.Space), open(r.Issue), open(r.AgentTitle), open(r.Instruction), open(r.Description)
	r.Enabled = en != 0
	return r, nil
}

const routineCols = `id, name, space, issue, agent_session, agent_title, instruction, description, enabled, created_at, notes, action, match_query, snooze_hours, loop_spec`

// Routines lists every routine, newest first, each with its latest run and how many are running.
func (s *Store) Routines(ctx context.Context) ([]Routine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+routineCols+` FROM routines ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	var out []Routine
	for rows.Next() {
		r, err := scanRoutine(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	for i := range out {
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM routine_runs WHERE routine_id = ? AND state = ?`, out[i].ID, RunRunning).Scan(&out[i].Running)
		if run, err := s.scanRun(s.db.QueryRowContext(ctx, `SELECT `+runCols+` FROM routine_runs WHERE routine_id = ? ORDER BY started_at DESC LIMIT 1`, out[i].ID)); err == nil {
			out[i].Last = &run
		}
	}
	return out, nil
}

// DeleteRoutine removes a routine. Its runs stay: the executions list is a record of what happened, so deleting
// the routine must not rewrite history. They show under "a deleted routine" (RoutineRunList).
func (s *Store) DeleteRoutine(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM routines WHERE id = ?`, id)
	return err
}

const runCols = `id, routine_id, item_id, subject, state, note, started_at, finished_at, seen, session_id, loop_id`

func (s *Store) scanRun(row interface{ Scan(...any) error }) (RoutineRun, error) {
	var r RoutineRun
	var seen int
	if err := row.Scan(&r.ID, &r.RoutineID, &r.ItemID, &r.Subject, &r.State, &r.Note, &r.StartedAt, &r.FinishedAt, &seen, &r.SessionID, &r.LoopID); err != nil {
		return r, err
	}
	r.Subject, r.Note = open(r.Subject), open(r.Note)
	r.Seen = seen != 0
	return r, nil
}

// StartRoutineRun records that a routine took a mail. It says false if this routine already took it
// (one run per mail per routine: a second message in the thread does not start another).
func (s *Store) StartRoutineRun(ctx context.Context, routineID, itemID, subject string) (RoutineRun, bool, error) {
	run := RoutineRun{ID: uuid.NewString(), RoutineID: routineID, ItemID: itemID, Subject: subject, State: RunRunning, StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO routine_runs (id, routine_id, item_id, subject, state, note, started_at, finished_at, seen) VALUES (?, ?, ?, ?, ?, ?, ?, '', 0)`,
		run.ID, routineID, itemID, seal(subject), run.State, seal(""), run.StartedAt)
	if err != nil {
		return run, false, err
	}
	n, _ := res.RowsAffected()
	return run, n > 0, nil
}

// FinishRoutineRun sets how a run ended.
func (s *Store) FinishRoutineRun(ctx context.Context, id, state, note string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE routine_runs SET state = ?, note = ?, finished_at = ? WHERE id = ?`, state, seal(note), time.Now().UTC().Format(time.RFC3339Nano), id)
	return err
}

// RoutineRunning lists the runs still waiting on their agent, oldest first.
func (s *Store) RoutineRunning(ctx context.Context) ([]RoutineRun, error) {
	return s.runsWhere(ctx, `state = 'running' ORDER BY started_at`)
}

// RoutineRunsUnseen lists finished runs the person has not been told about, newest first.
func (s *Store) RoutineRunsUnseen(ctx context.Context) ([]RoutineRun, error) {
	runs, err := s.runsWhere(ctx, `state != 'running' AND seen = 0 ORDER BY finished_at DESC`)
	if err != nil {
		return nil, err
	}
	rs, _ := s.Routines(ctx)
	by := map[string]Routine{}
	for _, r := range rs {
		by[r.ID] = r
	}
	for i := range runs {
		runs[i].RoutineName, runs[i].AgentSession = by[runs[i].RoutineID].Name, by[runs[i].RoutineID].AgentSession
	}
	return runs, nil
}

// MarkRoutineRunSeen: the person was told, or closed the card.
func (s *Store) MarkRoutineRunSeen(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE routine_runs SET seen = 1 WHERE id = ?`, id)
	return err
}

// RoutineRunsToday counts the runs a routine started in the last hour (its rate limit).
func (s *Store) RoutineRunsSince(ctx context.Context, routineID string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM routine_runs WHERE routine_id = ? AND started_at >= ?`, routineID, since.UTC().Format(time.RFC3339Nano)).Scan(&n)
	return n, err
}

// RoutineHasRun: this routine already took this mail.
func (s *Store) RoutineHasRun(ctx context.Context, routineID, itemID string) bool {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM routine_runs WHERE routine_id = ? AND item_id = ?`, routineID, itemID).Scan(&one)
	return !errors.Is(err, sql.ErrNoRows) && err == nil
}

func (s *Store) runsWhere(ctx context.Context, where string) ([]RoutineRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM routine_runs WHERE `+where)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoutineRun
	for rows.Next() {
		r, err := s.scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return false })
	return out, rows.Err()
}

// SetRoutineEnabled pauses or resumes a routine.
func (s *Store) SetRoutineEnabled(ctx context.Context, id string, on bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE routines SET enabled = ? WHERE id = ?`, boolInt(on), id)
	return err
}

// RoutineLastStates returns the states of a routine's last n runs that have ended, newest first.
func (s *Store) RoutineLastStates(ctx context.Context, id string, n int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT state FROM routine_runs WHERE routine_id = ? AND state != ? ORDER BY finished_at DESC LIMIT ?`, id, RunRunning, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var st string
		if err := rows.Scan(&st); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// RoutineMatch is the decision made for a mail: the routine it belongs to, or none (RoutineID empty).
type RoutineMatch struct {
	ItemID    string `json:"itemId"`
	RoutineID string `json:"routineId"`
	Reason    string `json:"reason,omitempty"`
	Matcher   string `json:"matcher,omitempty"`
}

// RoutineMatchFor reads the decision for a mail; ok is false when none was made yet.
func (s *Store) RoutineMatchFor(ctx context.Context, itemID string) (RoutineMatch, bool) {
	m := RoutineMatch{ItemID: itemID}
	err := s.db.QueryRowContext(ctx, `SELECT routine_id, reason, matcher FROM routine_matches WHERE item_id = ?`, itemID).Scan(&m.RoutineID, &m.Reason, &m.Matcher)
	if err != nil {
		return m, false
	}
	m.Reason = open(m.Reason)
	return m, true
}

// PutRoutineMatch records the decision for a mail, once: a later call for the same mail changes nothing.
func (s *Store) PutRoutineMatch(ctx context.Context, m RoutineMatch) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO routine_matches (item_id, routine_id, reason, matcher, decided_at) VALUES (?, ?, ?, ?, ?)`,
		m.ItemID, m.RoutineID, seal(m.Reason), m.Matcher, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// RoutineOutcome is what a mail shows of its routine decision: the routine's name, or none matched.
type RoutineOutcome struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	None   bool   `json:"none,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RoutineMatchesAll reads every decision, keyed by mail.
func (s *Store) RoutineMatchesAll(ctx context.Context) (map[string]RoutineMatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, routine_id, reason, matcher FROM routine_matches`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RoutineMatch{}
	for rows.Next() {
		var m RoutineMatch
		if err := rows.Scan(&m.ItemID, &m.RoutineID, &m.Reason, &m.Matcher); err != nil {
			return nil, err
		}
		m.Reason = open(m.Reason)
		out[m.ItemID] = m
	}
	return out, rows.Err()
}

// SetRoutineMatch records the person's own decision for a mail, replacing any earlier one. The routine id is a
// routine's, or empty for none. Unlike PutRoutineMatch (the first decision wins) a person's word is the last.
func (s *Store) SetRoutineMatch(ctx context.Context, m RoutineMatch) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO routine_matches (item_id, routine_id, reason, matcher, decided_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET routine_id = excluded.routine_id, reason = excluded.reason, matcher = excluded.matcher, decided_at = excluded.decided_at`,
		m.ItemID, m.RoutineID, seal(m.Reason), m.Matcher, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// ForgetRoutineMatch removes the decision for a mail, so the next look decides it again.
func (s *Store) ForgetRoutineMatch(ctx context.Context, itemID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM routine_matches WHERE item_id = ?`, itemID)
	return err
}

// RoutineRunList is one page of the execution history, newest first, with the routine's name and agent filled in.
// routineID "" means every routine; state "" means every state. A routine that was deleted keeps its runs: they
// show under "a deleted routine", because the history is a record of what happened, not of what exists.
func (s *Store) RoutineRunList(ctx context.Context, routineID, state string, limit, offset int) ([]RoutineRun, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where, args := "1=1", []any{}
	if routineID != "" {
		where += " AND routine_id = ?"
		args = append(args, routineID)
	}
	if state != "" {
		where += " AND state = ?"
		args = append(args, state)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM routine_runs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM routine_runs WHERE `+where+` ORDER BY started_at DESC, id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []RoutineRun{}
	for rows.Next() {
		r, err := s.scanRun(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rs, _ := s.Routines(ctx)
	by := map[string]Routine{}
	for _, r := range rs {
		by[r.ID] = r
	}
	for i := range out {
		out[i].RoutineName, out[i].AgentSession = by[out[i].RoutineID].Name, by[out[i].RoutineID].AgentSession
	}
	return out, total, nil
}

// Limits on what a routine learns: a rule is a short sentence, and only the latest few count, so the matcher's
// question stays short and an old rule that stopped being true ages out instead of piling up.
const (
	RoutineNoteMax  = 8
	RoutineNoteSize = 200
)

// TidyRoutineNote makes a rule one short line, or "" when there is nothing in it.
func TidyRoutineNote(note string) string {
	note = strings.Join(strings.Fields(note), " ")
	if r := []rune(note); len(r) > RoutineNoteSize {
		note = string(r[:RoutineNoteSize])
	}
	return note
}

// SetRoutineNotes replaces what a routine has learned (the person removing one, or adding one). Tidied, de-duplicated
// (ignoring case) and cut to the latest RoutineNoteMax.
func (s *Store) SetRoutineNotes(ctx context.Context, id string, notes []string) ([]string, error) {
	var clean []string
	seen := map[string]bool{}
	for _, n := range notes {
		if n = TidyRoutineNote(n); n != "" && !seen[strings.ToLower(n)] {
			seen[strings.ToLower(n)] = true
			clean = append(clean, n)
		}
	}
	if len(clean) > RoutineNoteMax {
		clean = clean[len(clean)-RoutineNoteMax:]
	}
	res, err := s.db.ExecContext(ctx, `UPDATE routines SET notes = ? WHERE id = ?`, seal(strings.Join(clean, "\n")), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, errors.New("no such routine")
	}
	return clean, nil
}

// AddRoutineNote teaches a routine one more thing it is not for. Returns the rules it now has.
func (s *Store) AddRoutineNote(ctx context.Context, id, note string) ([]string, error) {
	var current string
	if err := s.db.QueryRowContext(ctx, `SELECT notes FROM routines WHERE id = ?`, id).Scan(&current); err != nil {
		return nil, errors.New("no such routine")
	}
	var have []string
	for _, l := range strings.Split(open(current), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			have = append(have, l)
		}
	}
	return s.SetRoutineNotes(ctx, id, append(have, note))
}

func loopSpecJSON(l *RoutineLoopSpec) string {
	if l == nil {
		return ""
	}
	b, _ := json.Marshal(l)
	return string(b)
}

func parseLoopSpec(s string) *RoutineLoopSpec {
	if s == "" {
		return nil
	}
	var l RoutineLoopSpec
	if json.Unmarshal([]byte(s), &l) != nil {
		return nil
	}
	return &l
}

// SetRoutineRunWork records the agent session (and loop) a run handed the message to.
func (s *Store) SetRoutineRunWork(ctx context.Context, runID, sessionID, loopID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE routine_runs SET session_id = ?, loop_id = ? WHERE id = ?`, sessionID, loopID, runID)
	return err
}

// RoutineRunsForItem is every run on one message, newest first: what the message shows of its routines.
func (s *Store) RoutineRunsForItem(ctx context.Context, itemID string) ([]RoutineRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM routine_runs WHERE item_id = ? ORDER BY started_at DESC, id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoutineRun{}
	for rows.Next() {
		r, err := s.scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
