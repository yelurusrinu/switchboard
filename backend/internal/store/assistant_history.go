package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// AssistantHistoryMax is how many chat messages are kept.
const AssistantHistoryMax = 200

/**
 * AssistantHistory is the assistant's chat as the window shows it: a JSON
 * array of messages, oldest first, and when it last changed. Sealed at rest
 * like the Inbox (it quotes mail and names people).
 */
func (s *Store) AssistantHistory(ctx context.Context) (json.RawMessage, time.Time, error) {
	var body, at string
	err := s.db.QueryRowContext(ctx, `SELECT body, updated_at FROM assistant_history WHERE id = 1`).Scan(&body, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage(`[]`), time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	plain := open(body)
	if !json.Valid([]byte(plain)) {
		// A wrong key reads as empty: start an empty chat rather than fail.
		return json.RawMessage(`[]`), time.Time{}, nil
	}
	t, _ := time.Parse(time.RFC3339Nano, at)
	return json.RawMessage(plain), t, nil
}

// SetAssistantHistory keeps the chat (the last AssistantHistoryMax messages).
func (s *Store) SetAssistantHistory(ctx context.Context, msgs []json.RawMessage) (time.Time, error) {
	if len(msgs) > AssistantHistoryMax {
		msgs = msgs[len(msgs)-AssistantHistoryMax:]
	}
	if msgs == nil {
		msgs = []json.RawMessage{}
	}
	body, err := json.Marshal(msgs)
	if err != nil {
		return time.Time{}, err
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `INSERT INTO assistant_history (id, body, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at`, seal(string(body)), now.Format(time.RFC3339Nano))
	return now, err
}
