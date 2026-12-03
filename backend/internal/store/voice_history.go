package store

import (
	"context"
	"database/sql"
	"strings"
)

type VoiceSessionSummary struct {
	Session   string `json:"session"`
	StartedAt string `json:"startedAt"`
	LastAt    string `json:"lastAt"`
	Preview   string `json:"preview"`
	Turns     int    `json:"turns"`
}

type VoiceHistoryTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
	At   string `json:"at"`
}

// VoiceSessions lists voice sessions newest first; person "" means everyone's.
func (s *Store) VoiceSessions(ctx context.Context, person string, limit int) ([]VoiceSessionSummary, error) {
	q := `SELECT session, MIN(created_at), MAX(created_at), SUM(role = 'user'),
		COALESCE((SELECT v2.text FROM voice_log v2 WHERE v2.session = v.session AND v2.role = 'user' ORDER BY v2.id LIMIT 1), '')
		FROM voice_log v WHERE ` + inPack
	args := []any{}
	if person != "" {
		q += ` AND person = ?`
		args = append(args, person)
	}
	q += ` GROUP BY session ORDER BY MAX(id) DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VoiceSessionSummary{}
	for rows.Next() {
		var v VoiceSessionSummary
		if err := rows.Scan(&v.Session, &v.StartedAt, &v.LastAt, &v.Turns, &v.Preview); err != nil {
			return nil, err
		}
		if r := []rune(strings.TrimSpace(v.Preview)); len(r) > 80 {
			v.Preview = string(r[:80])
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VoiceSessionTurns returns one session's lines oldest first, or sql.ErrNoRows when it has none
// (for person != "": none of theirs).
func (s *Store) VoiceSessionTurns(ctx context.Context, session, person string) ([]VoiceHistoryTurn, error) {
	q := `SELECT role, text, created_at FROM voice_log WHERE session = ? AND ` + inPack
	args := []any{session}
	if person != "" {
		q += ` AND person = ?`
		args = append(args, person)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VoiceHistoryTurn{}
	for rows.Next() {
		var t VoiceHistoryTurn
		if err := rows.Scan(&t.Role, &t.Text, &t.At); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, sql.ErrNoRows
	}
	return out, nil
}
