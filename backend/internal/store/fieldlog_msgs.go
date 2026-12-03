package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// Migration 904: this file must sort after fieldlog_intel.go (903) because Go runs init() in file-name order.
func init() {
	migrations = append(migrations, migration{
		version: 904,
		name:    "org_messages",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS org_messages (
				id TEXT PRIMARY KEY,
				org TEXT NOT NULL DEFAULT '',
				from_person TEXT NOT NULL,
				to_person TEXT NOT NULL DEFAULT '',
				channel TEXT NOT NULL DEFAULT 'direct',
				text TEXT NOT NULL,
				lang TEXT NOT NULL DEFAULT '',
				index_en TEXT NOT NULL DEFAULT '',
				reply_to TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS org_messages_created ON org_messages(created_at)`,
		},
	})
}

type OrgMessage struct {
	ID        string `json:"id"`
	Org       string `json:"org"`
	From      string `json:"from"`
	To        string `json:"to"`
	Channel   string `json:"channel"`
	Text      string `json:"text"`
	Lang      string `json:"lang"`
	IndexEN   string `json:"-"`
	ReplyTo   string `json:"replyTo,omitempty"`
	CreatedAt string `json:"createdAt"`
}

func (s *Store) OrgMessages(ctx context.Context) ([]OrgMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, from_person, to_person, channel, text, lang, index_en, reply_to, created_at FROM org_messages ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OrgMessage
	for rows.Next() {
		var m OrgMessage
		if err := rows.Scan(&m.ID, &m.Org, &m.From, &m.To, &m.Channel, &m.Text, &m.Lang, &m.IndexEN, &m.ReplyTo, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SendOrgMessage stores a message from one person to another (to "" means their whole team) inside Switchboard.
func (s *Store) SendOrgMessage(ctx context.Context, org, from, to, text, lang, indexEN, replyTo string) (OrgMessage, error) {
	m := OrgMessage{ID: "MSG-" + strings.ToUpper(uuid.NewString()[:6]), Org: org, From: from, To: to, Channel: "direct", Text: strings.TrimSpace(text),
		Lang: lang, IndexEN: indexEN, ReplyTo: replyTo, CreatedAt: nowStamp()}
	if to == "" {
		m.Channel = "team"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO org_messages (id, org, from_person, to_person, channel, text, lang, index_en, reply_to, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.Org, m.From, m.To, m.Channel, m.Text, m.Lang, m.IndexEN, m.ReplyTo, m.CreatedAt)
	return m, err
}

// MessageTexts makes people's messages searchable knowledge.
func (s *Store) MessageTexts(ctx context.Context) []TextSource {
	msgs, err := s.OrgMessages(ctx)
	if err != nil {
		return nil
	}
	names := map[string]string{}
	if people, err := s.People(ctx); err == nil {
		for _, p := range people {
			names[p.ID] = p.Name
		}
	}
	out := make([]TextSource, 0, len(msgs))
	for _, m := range msgs {
		to := orDefault(names[m.To], "team")
		out = append(out, TextSource{ID: m.ID, Kind: "message", Title: orDefault(names[m.From], m.From) + " → " + to, Lang: m.Lang, Authority: 1,
			Source: "Switchboard message", UpdatedAt: m.CreatedAt, Body: m.Text, IndexEN: m.IndexEN})
	}
	return out
}

// VoiceLinesBy returns what each person said to the assistant, for learning how they talk.
func (s *Store) VoiceLinesBy(ctx context.Context) (map[string][]VoiceLine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT person, session, role, text, lang, created_at FROM voice_log WHERE role = 'user' AND person != '' AND ` + inPack + ` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]VoiceLine{}
	for rows.Next() {
		var person string
		var l VoiceLine
		if err := rows.Scan(&person, &l.Session, &l.Role, &l.Text, &l.Lang, &l.CreatedAt); err != nil {
			return nil, err
		}
		out[person] = append(out[person], l)
	}
	return out, rows.Err()
}
