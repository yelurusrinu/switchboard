package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// PetBriefing is one day's morning briefing for one person.
type PetBriefing struct {
	Day       string    `json:"day"`
	Text      string    `json:"text"`
	Source    string    `json:"source"` // morning (made on schedule), asked (made on request)
	CreatedAt time.Time `json:"createdAt"`
	Seen      bool      `json:"seen"`
}

// PetBriefingFor returns the briefing for a day, or nil when there is none.
func (s *Store) PetBriefingFor(ctx context.Context, owner, day string) (*PetBriefing, error) {
	var text, source, c, seen string
	err := s.db.QueryRowContext(ctx, `SELECT text, source, created_at, seen_at FROM pet_briefing WHERE owner = ? AND day = ?`, owner, day).Scan(&text, &source, &c, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b := &PetBriefing{Day: day, Text: open(text), Source: source, Seen: seen != ""}
	b.CreatedAt, _ = time.Parse(time.RFC3339Nano, c)
	return b, nil
}

// StartPetBriefing claims a day for a person: true only for the one caller that
// got to write it. A day with a row is done for good (not made twice, even by two
// windows at once, or after a restart), and the claim is held before the model is
// asked, so a slow write cannot be raced by the next tick.
func (s *Store) StartPetBriefing(ctx context.Context, owner, day, source string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO pet_briefing (owner, day, text, source, created_at) VALUES (?, ?, '', ?, ?)`,
		owner, day, source, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FinishPetBriefing puts the written briefing (and the facts it was made from) on a claimed day.
func (s *Store) FinishPetBriefing(ctx context.Context, owner, day, text, facts string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pet_briefing SET text = ?, facts = ? WHERE owner = ? AND day = ?`, seal(text), seal(facts), owner, day)
	return err
}

// AbandonPetBriefing frees a claimed day that never got its text (the write
// failed), so the next tick can try again. A day that has text is never freed.
func (s *Store) AbandonPetBriefing(ctx context.Context, owner, day string) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM pet_briefing WHERE owner = ? AND day = ? AND text = ''`, owner, day)
}

// ReopenPetBriefing makes a briefing that was just remade count as unseen again, so the pet
// shows the new one ("brief me now" is asking to see it).
func (s *Store) ReopenPetBriefing(ctx context.Context, owner, day string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pet_briefing SET seen_at = '' WHERE owner = ? AND day = ?`, owner, day)
	return err
}

// MarkPetBriefingSeen records that the person has seen a day's briefing.
func (s *Store) MarkPetBriefingSeen(ctx context.Context, owner, day string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE pet_briefing SET seen_at = ? WHERE owner = ? AND day = ? AND seen_at = ''`, time.Now().UTC().Format(time.RFC3339Nano), owner, day)
	return err
}

// LatestUnseenPetBriefing is the newest finished briefing the person has not seen yet.
func (s *Store) LatestUnseenPetBriefing(ctx context.Context, owner string) (*PetBriefing, error) {
	var day string
	err := s.db.QueryRowContext(ctx, `SELECT day FROM pet_briefing WHERE owner = ? AND text != '' AND seen_at = '' ORDER BY day DESC LIMIT 1`, owner).Scan(&day)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.PetBriefingFor(ctx, owner, day)
}
