package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

/**
 * Meetings: a note or a recorded meeting (docs/MEETINGS_PLAN.md).
 *
 * A meeting is an Inbox item (source "meetings", id "meeting-<uuid>") so it
 * is listed, searched, snoozed and done like everything else; this table
 * keeps what only a meeting has: your typed notes, the transcript as it
 * grows, and what the AI made of it (summary, decisions, action items).
 * Text only: audio is never stored. Notes and transcript are sealed like
 * message bodies.
 */

// MeetingLine is one finished line of the transcript.
type MeetingLine struct {
	// Who: "Me", "Them", or a name when known.
	Who  string `json:"who"`
	Text string `json:"text"`
	// At: seconds from the start.
	At float64 `json:"at"`
	// Flag: "action" or "decision" when marked during the meeting.
	Flag string `json:"flag,omitempty"`
}

// MeetingAction is one action item.
type MeetingAction struct {
	Text  string `json:"text"`
	Owner string `json:"owner,omitempty"`
	Due   string `json:"due,omitempty"`
	// Mine: the user owns it (becomes a "needs you" task).
	Mine   bool   `json:"mine"`
	TaskID string `json:"taskId,omitempty"`
}

// MeetingResult is what the AI made of a meeting.
type MeetingResult struct {
	Notes     string          `json:"notes"`
	Summary   string          `json:"summary"`
	Decisions []string        `json:"decisions"`
	Questions []string        `json:"questions"`
	Actions   []MeetingAction `json:"actions"`
	Model     string          `json:"model,omitempty"`
	MadeAt    string          `json:"madeAt,omitempty"`
}

// Meeting is one note or meeting.
type Meeting struct {
	ID        string   `json:"id"`
	ItemID    string   `json:"itemId"`
	Title     string   `json:"title"`
	Kind      string   `json:"kind"` // "meeting" or "note"
	Template  string   `json:"template"`
	Attendees []string `json:"attendees"`
	// State: "live" while recording, "paused", "ended".
	State      string         `json:"state"`
	StartedAt  string         `json:"startedAt"`
	EndedAt    string         `json:"endedAt,omitempty"`
	Seconds    float64        `json:"seconds"`
	Notes      string         `json:"notes"`
	Transcript []MeetingLine  `json:"transcript"`
	Result     *MeetingResult `json:"result,omitempty"`
	// Device: where it was recorded ("mac", "phone", "web").
	Device    string `json:"device,omitempty"`
	UpdatedAt string `json:"updatedAt"`
}

// MeetingStates.
const (
	MeetingLive   = "live"
	MeetingPaused = "paused"
	MeetingEnded  = "ended"
)

// ErrMeetingEnded: lines cannot be added to an ended meeting.
var ErrMeetingEnded = errors.New("this meeting has ended")

const meetingColumns = `id, item_id, title, kind, template, attendees, state, started_at, ended_at, seconds, notes, transcript, result, device, updated_at`

func scanMeeting(row interface{ Scan(...any) error }) (*Meeting, error) {
	var m Meeting
	var attendees, notes, transcript, result string
	if err := row.Scan(&m.ID, &m.ItemID, &m.Title, &m.Kind, &m.Template, &attendees, &m.State, &m.StartedAt, &m.EndedAt, &m.Seconds,
		&notes, &transcript, &result, &m.Device, &m.UpdatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(attendees), &m.Attendees)
	m.Notes = open(notes)
	_ = json.Unmarshal([]byte(open(transcript)), &m.Transcript)
	if r := open(result); r != "" {
		var res MeetingResult
		if json.Unmarshal([]byte(r), &res) == nil {
			m.Result = &res
		}
	}
	if m.Attendees == nil {
		m.Attendees = []string{}
	}
	if m.Transcript == nil {
		m.Transcript = []MeetingLine{}
	}
	return &m, nil
}

// StartMeeting creates a meeting (live) and its Inbox item.
func (s *Store) StartMeeting(ctx context.Context, title, kind, template, device string, attendees []string) (*Meeting, error) {
	if kind != "note" {
		kind = "meeting"
	}
	title = strings.TrimSpace(title)
	now := time.Now().UTC()
	if title == "" {
		switch {
		case template == "auto":
			title = "Recording"
		case kind == "note":
			title = "Voice note"
		default:
			title = "Meeting"
		}
		title += " · " + now.Local().Format("2 Jan, 3:04 PM")
	}
	if template == "" {
		template = "general"
	}
	if attendees == nil {
		attendees = []string{}
	}
	id := uuid.NewString()
	itemID := "meeting-" + id
	ts := now.Format(time.RFC3339Nano)
	att, _ := json.Marshal(attendees)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO meetings (`+meetingColumns+`) VALUES (?, ?, ?, ?, ?, ?, 'live', ?, '', 0, '', ?, '', ?, ?)`,
		id, itemID, title, kind, template, string(att), ts, seal("[]"), device, ts); err != nil {
		return nil, err
	}
	folder := "Meetings"
	if kind == "note" {
		folder = "Notes"
	}
	// Done from the start: a meeting is not something waiting on you; its
	// action items are (as tasks). It shows under Meetings and in search.
	if _, err := tx.ExecContext(ctx, `INSERT INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
		status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn)
		VALUES (?, 'meetings', ?, ?, 'You', ?, ?, 'medium', ?, 'done', 1, ?, '', '', ?, ?, ?, 0, 'meetings')`,
		itemID, seal(title), seal("Recording…"), strings.Join(attendees, ", "), folder, folder, ts, ts, ts, ts); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Meeting(ctx, id)
}

// Meeting reads one meeting by id or by its Inbox item id.
func (s *Store) Meeting(ctx context.Context, id string) (*Meeting, error) {
	id = strings.TrimPrefix(id, "meeting-")
	return scanMeeting(s.db.QueryRowContext(ctx, `SELECT `+meetingColumns+` FROM meetings WHERE id = ?`, id))
}

// Meetings lists meetings, newest first.
func (s *Store) Meetings(ctx context.Context, limit int) ([]*Meeting, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+meetingColumns+` FROM meetings ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Meeting{}
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MeetingPatch changes what the person can change.
type MeetingPatch struct {
	Title     *string   `json:"title"`
	Notes     *string   `json:"notes"`
	Template  *string   `json:"template"`
	Attendees *[]string `json:"attendees"`
	State     *string   `json:"state"`
	Seconds   *float64  `json:"seconds"`
	// Kind: meeting or note (a recording's write-up says which it was).
	Kind *string `json:"kind"`
	// Speakers renames transcript speakers ("Them" → "Priya").
	Speakers map[string]string `json:"speakers"`
}

// AppendMeeting adds finished transcript lines (and the running time).
func (s *Store) AppendMeeting(ctx context.Context, id string, lines []MeetingLine, seconds float64) (*Meeting, error) {
	m, err := s.Meeting(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.State == MeetingEnded {
		return nil, ErrMeetingEnded
	}
	for _, l := range lines {
		l.Text = strings.TrimSpace(l.Text)
		if l.Text == "" {
			continue
		}
		if l.Who == "" {
			l.Who = "Them"
		}
		m.Transcript = append(m.Transcript, l)
	}
	if seconds > m.Seconds {
		m.Seconds = seconds
	}
	return m, s.saveMeeting(ctx, m)
}

// PatchMeeting applies a patch. Ending a meeting stamps its end.
func (s *Store) PatchMeeting(ctx context.Context, id string, p MeetingPatch) (*Meeting, error) {
	m, err := s.Meeting(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Title != nil && strings.TrimSpace(*p.Title) != "" {
		m.Title = strings.TrimSpace(*p.Title)
	}
	if p.Notes != nil {
		m.Notes = *p.Notes
	}
	if p.Template != nil && *p.Template != "" {
		m.Template = *p.Template
	}
	if p.Attendees != nil {
		m.Attendees = *p.Attendees
	}
	if p.Kind != nil && (*p.Kind == "meeting" || *p.Kind == "note") {
		m.Kind = *p.Kind
	}
	for from, to := range p.Speakers {
		to = strings.TrimSpace(to)
		if from == "" || to == "" || from == "Me" || len(to) > 60 {
			continue
		}
		for i := range m.Transcript {
			if m.Transcript[i].Who == from {
				m.Transcript[i].Who = to
			}
		}
	}
	if p.Seconds != nil && *p.Seconds > m.Seconds {
		m.Seconds = *p.Seconds
	}
	if p.State != nil {
		switch *p.State {
		case MeetingLive, MeetingPaused:
			if m.State == MeetingEnded {
				return nil, ErrMeetingEnded
			}
			m.State = *p.State
		case MeetingEnded:
			if m.State != MeetingEnded {
				m.State = MeetingEnded
				m.EndedAt = time.Now().UTC().Format(time.RFC3339Nano)
			}
		default:
			return nil, errors.New("state is live, paused or ended")
		}
	}
	return m, s.saveMeeting(ctx, m)
}

// SetMeetingResult keeps what the AI made of a meeting.
func (s *Store) SetMeetingResult(ctx context.Context, id string, r MeetingResult) (*Meeting, error) {
	m, err := s.Meeting(ctx, id)
	if err != nil {
		return nil, err
	}
	m.Result = &r
	return m, s.saveMeeting(ctx, m)
}

// saveMeeting writes a meeting and refreshes its Inbox item (title, a short
// summary, the searchable text).
func (s *Store) saveMeeting(ctx context.Context, m *Meeting) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	m.UpdatedAt = now
	att, _ := json.Marshal(m.Attendees)
	tr, _ := json.Marshal(m.Transcript)
	res := ""
	if m.Result != nil {
		b, _ := json.Marshal(m.Result)
		res = string(b)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE meetings SET title = ?, kind = ?, template = ?, attendees = ?, state = ?, ended_at = ?, seconds = ?,
		notes = ?, transcript = ?, result = ?, updated_at = ? WHERE id = ?`,
		m.Title, m.Kind, m.Template, string(att), m.State, m.EndedAt, m.Seconds, seal(m.Notes), seal(string(tr)), seal(res), now, m.ID); err != nil {
		return err
	}
	summary := ""
	switch {
	case m.Result != nil && m.Result.Summary != "":
		summary = m.Result.Summary
	case m.State != MeetingEnded:
		summary = "Recording…"
	case len(m.Transcript) > 0:
		summary = m.Transcript[len(m.Transcript)-1].Text
	default:
		summary = strings.TrimSpace(m.Notes)
		if summary == "" {
			summary = "Nothing was heard or written"
		}
	}
	if len([]rune(summary)) > 280 {
		summary = string([]rune(summary)[:280]) + "…"
	}
	// Searchable text: the result, your notes, then the transcript.
	var b strings.Builder
	if m.Result != nil {
		b.WriteString(m.Result.Summary + "\n\n")
		for _, a := range m.Result.Actions {
			b.WriteString("- [ ] " + a.Text)
			if a.Owner != "" {
				b.WriteString(" (" + a.Owner + ")")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if strings.TrimSpace(m.Notes) != "" {
		b.WriteString("Notes:\n" + m.Notes + "\n\n")
	}
	for _, l := range m.Transcript {
		b.WriteString(l.Who + ": " + l.Text + "\n")
	}
	content := b.String()
	if len(content) > 200_000 {
		content = content[:200_000]
	}
	folder := "Meetings"
	if m.Kind == "note" {
		folder = "Notes"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_items SET title = ?, summary = ?, channel = ?, full_content = ?, folder = ?, grp = ?, updated_at = ? WHERE id = ?`,
		seal(m.Title), seal(summary), strings.Join(m.Attendees, ", "), seal(content), folder, folder, now, m.ItemID)
	return err
}

// DeleteMeeting deletes a meeting and its Inbox item.
func (s *Store) DeleteMeeting(ctx context.Context, id string) error {
	m, err := s.Meeting(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM meetings WHERE id = ?`, m.ID); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM inbox_items WHERE id = ?`, m.ItemID)
	return err
}
