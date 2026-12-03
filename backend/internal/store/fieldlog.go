package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

func init() {
	migrations = append(migrations, migration{
		version: 902,
		name:    "voice_log",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS voice_log (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				session TEXT NOT NULL,
				role TEXT NOT NULL,
				text TEXT NOT NULL,
				lang TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS voice_log_created ON voice_log(created_at)`,
		},
	})
}

type VoiceLine struct {
	Session   string `json:"session"`
	Role      string `json:"role"`
	Text      string `json:"text"`
	Lang      string `json:"lang"`
	CreatedAt string `json:"createdAt"`
}

func (s *Store) LogVoice(ctx context.Context, session, role, text, lang string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if s.VoiceConfig(ctx, "mask_personal") != "off" {
		text = MaskPersonal(text)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO voice_log (session, role, text, lang, created_at) VALUES (?, ?, ?, ?, ?)`, session, role, text, lang, nowStamp())
	return err
}

// VoiceDay returns the conversation lines and actions whose timestamps start with day (YYYY-MM-DD, UTC).
func (s *Store) VoiceDay(ctx context.Context, day string) ([]VoiceLine, []VoiceAction, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session, role, text, lang, created_at FROM voice_log WHERE created_at LIKE ? AND ` + inPack + ` ORDER BY id`, day+"%")
	if err != nil {
		return nil, nil, err
	}
	var lines []VoiceLine
	for rows.Next() {
		var l VoiceLine
		if err := rows.Scan(&l.Session, &l.Role, &l.Text, &l.Lang, &l.CreatedAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		lines = append(lines, l)
	}
	rows.Close()
	arows, err := s.db.QueryContext(ctx, `SELECT id, kind, args, readback, status, result, evidence, created_at, done_at FROM voice_actions WHERE created_at LIKE ? AND ` + inPack + ` ORDER BY created_at`, day+"%")
	if err != nil {
		return lines, nil, err
	}
	defer arows.Close()
	var acts []VoiceAction
	for arows.Next() {
		var a VoiceAction
		var args, ev string
		if err := arows.Scan(&a.ID, &a.Kind, &args, &a.Readback, &a.Status, &a.Result, &ev, &a.CreatedAt, &a.DoneAt); err != nil {
			return lines, acts, err
		}
		a.Args, a.Evidence = []byte(args), []byte(ev)
		acts = append(acts, a)
	}
	return lines, acts, arows.Err()
}

// CaptureKnowledge stores a tip a worker spoke, so the next search finds it.
func (s *Store) CaptureKnowledge(ctx context.Context, org, title, lang, body, indexEN, by string) (FieldDoc, error) {
	d := FieldDoc{
		ID: "TIP-" + strings.ToUpper(uuid.NewString()[:6]), Org: orDefault(org, "plant"), Kind: "captured", Title: title,
		Lang: orDefault(lang, "en"), Authority: 1, Source: orDefault(by, "Voice capture"), UpdatedAt: nowStamp(), Body: body,
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_docs (id, org, kind, title, lang, authority, source, updated_at, body, index_en) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Org, d.Kind, d.Title, d.Lang, d.Authority, d.Source, d.UpdatedAt, d.Body, indexEN)
	return d, err
}

func (s *Store) CapturedDocs(ctx context.Context) ([]FieldDoc, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, kind, title, lang, authority, source, updated_at, body FROM field_docs WHERE kind = 'captured' AND ` + inPack + ` ORDER BY updated_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldDoc
	for rows.Next() {
		var d FieldDoc
		if err := rows.Scan(&d.ID, &d.Org, &d.Kind, &d.Title, &d.Lang, &d.Authority, &d.Source, &d.UpdatedAt, &d.Body); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
