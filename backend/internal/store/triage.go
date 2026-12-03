package store

import (
	"context"
	"database/sql"
	"time"
)

// InboxTriage is the triage agent's read of an item (ROADMAP I2).
type InboxTriage struct {
	ItemID string `json:"-"`
	Covers string `json:"-"`
	// Ask is what is wanted, in one line ("HDFC: candidate cannot submit the
	// pre-offer kit; asks us to check").
	Ask string `json:"ask"`
	// Urgency is high, normal or low.
	Urgency string `json:"urgency"`
	// ForMe is false for mail that is not really for the person (FYI, a list,
	// someone else's job).
	ForMe bool `json:"forMe"`
	// Suggestion is done, reply, handover, task or wait.
	Suggestion string `json:"suggestion"`
	// SessionID is the agent to hand it to, for handover.
	SessionID string `json:"sessionId,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Model     string `json:"model,omitempty"`
	// Decision is what the person did with it: accepted, dismissed, or "".
	Decision string `json:"decision,omitempty"`
	// Auto says a rule of yours acted on it, and how ("Marked done by your
	// rule: from:hdfc.bank.in").
	Auto string `json:"auto,omitempty"`
	// Correction is the person's note on what was wrong, when they edited it.
	Correction string    `json:"correction,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt"`
	// Stale: a message arrived after the one it read (set when served).
	Stale bool `json:"stale,omitempty"`
}

// InboxTriageAll returns every kept triage, by item id.
func (s *Store) InboxTriageAll(ctx context.Context) (map[string]*InboxTriage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, covers, ask, urgency, for_me, suggestion, session_id, reason, model, decision, auto, correction, updated_at FROM inbox_triage`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*InboxTriage{}
	for rows.Next() {
		var t InboxTriage
		var forMe int
		var updated string
		if err := rows.Scan(&t.ItemID, &t.Covers, &t.Ask, &t.Urgency, &forMe, &t.Suggestion, &t.SessionID, &t.Reason, &t.Model, &t.Decision, &t.Auto, &t.Correction, &updated); err != nil {
			return nil, err
		}
		t.ForMe = forMe != 0
		t.Ask, t.Reason, t.Correction = open(t.Ask), open(t.Reason), open(t.Correction)
		t.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out[t.ItemID] = &t
	}
	return out, rows.Err()
}

// PutInboxTriage keeps a fresh read (clearing any earlier decision).
func (s *Store) PutInboxTriage(ctx context.Context, t InboxTriage) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	forMe := 0
	if t.ForMe {
		forMe = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_triage (item_id, covers, ask, urgency, for_me, suggestion, session_id, reason, model, decision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET covers = excluded.covers, ask = excluded.ask, urgency = excluded.urgency, for_me = excluded.for_me,
			suggestion = excluded.suggestion, session_id = excluded.session_id, reason = excluded.reason, model = excluded.model,
			decision = '', auto = '', correction = '', updated_at = excluded.updated_at`,
		t.ItemID, t.Covers, seal(t.Ask), t.Urgency, forMe, t.Suggestion, t.SessionID, seal(t.Reason), t.Model, now, now)
	return err
}

// DecideInboxTriage records what the person did with the suggestion.
func (s *Store) DecideInboxTriage(ctx context.Context, itemID, decision string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inbox_triage SET decision = ?, updated_at = ? WHERE item_id = ?`, decision, time.Now().UTC().Format(time.RFC3339Nano), itemID)
	return err
}

// SetInboxTriageAuto notes that a routine acted on the item. A message that was never read by the triage agent (AI
// off, or not looked at yet) has no row to put the note on, so one is made: empty ask, no suggestion, only the note,
// which the page shows as the "done by your routine" line and not as a suggestion card.
func (s *Store) SetInboxTriageAuto(ctx context.Context, itemID, note string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_triage (item_id, covers, ask, urgency, for_me, suggestion, session_id, reason, model, decision, auto, created_at, updated_at)
		VALUES (?, '', '', 'normal', 1, '', '', '', '', 'accepted', ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET auto = excluded.auto, decision = 'accepted', updated_at = excluded.updated_at`, itemID, note, now, now)
	return err
}

// CorrectInboxTriage replaces the read with the person's version, marked
// "corrected", with their note on what was wrong.
func (s *Store) CorrectInboxTriage(ctx context.Context, t InboxTriage) error {
	forMe := 0
	if t.ForMe {
		forMe = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE inbox_triage SET ask = ?, urgency = ?, for_me = ?, suggestion = ?, session_id = ?, reason = ?,
		correction = ?, decision = 'corrected', updated_at = ? WHERE item_id = ?`,
		seal(t.Ask), t.Urgency, forMe, t.Suggestion, t.SessionID, seal(t.Reason), seal(t.Correction), time.Now().UTC().Format(time.RFC3339Nano), t.ItemID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
