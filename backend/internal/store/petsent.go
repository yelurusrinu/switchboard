package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"
)

// PetSent is one message the pet sent to an agent session for the person.
type PetSent struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	Text      string    `json:"text"`
	SentAt    time.Time `json:"sentAt"`
}

// petSentKeep is how many a person keeps; older ones are dropped as new ones arrive.
const petSentKeep = 100

// AddPetSent records a message the pet sent to a session.
func (s *Store) AddPetSent(ctx context.Context, owner, sessionID, text string) error {
	var b [8]byte
	_, _ = rand.Read(b[:])
	_, err := s.db.ExecContext(ctx, `INSERT INTO pet_sent (id, owner, session_id, text, sent_at) VALUES (?, ?, ?, ?, ?)`,
		"ps_"+hex.EncodeToString(b[:]), owner, sessionID, seal(text), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM pet_sent WHERE owner = ? AND id NOT IN (SELECT id FROM pet_sent WHERE owner = ? ORDER BY sent_at DESC LIMIT ?)`, owner, owner, petSentKeep)
	return nil
}

// PetSentList returns a person's most recent sends, newest first.
func (s *Store) PetSentList(ctx context.Context, owner string, limit int) ([]PetSent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, session_id, text, sent_at FROM pet_sent WHERE owner = ? ORDER BY sent_at DESC LIMIT ?`, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PetSent{}
	for rows.Next() {
		var p PetSent
		var text, at string
		if err := rows.Scan(&p.ID, &p.SessionID, &text, &at); err != nil {
			return nil, err
		}
		p.Text = open(text)
		p.SentAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, p)
	}
	return out, rows.Err()
}
