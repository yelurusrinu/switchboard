package store

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Migration 905: this file must sort after fieldlog_msgs.go (904) because Go runs init() in file-name order.
func init() {
	migrations = append(migrations, migration{
		version: 905,
		name:    "uploads, approvals",
		stmts: []string{
			`ALTER TABLE field_docs ADD COLUMN unit TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE voice_actions ADD COLUMN requested_by TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE voice_actions ADD COLUMN approver TEXT NOT NULL DEFAULT ''`,
		},
	})
}

// AddDoc stores an uploaded document as organisation knowledge; uploaded ids start with UP-.
func (s *Store) AddDoc(ctx context.Context, d FieldDoc, indexEN, unit string) (FieldDoc, error) {
	d.ID = "UP-" + strings.ToUpper(uuid.NewString()[:6])
	if d.UpdatedAt == "" {
		d.UpdatedAt = nowStamp()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO field_docs (id, org, kind, title, lang, authority, source, updated_at, body, index_en, unit) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Org, d.Kind, d.Title, d.Lang, d.Authority, d.Source, d.UpdatedAt, d.Body, indexEN, unit)
	return d, err
}

func (s *Store) DeleteUploadedDoc(ctx context.Context, id string) error {
	if !strings.HasPrefix(id, "UP-") {
		return fmt.Errorf("only uploaded documents can be removed")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM field_docs WHERE id = ?`, id)
	return err
}

type DocRow struct {
	FieldDoc
	Unit    string `json:"unit"`
	IndexEN string `json:"indexEn"`
	Size    int    `json:"size"`
}

func (s *Store) AllDocs(ctx context.Context) ([]DocRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, org, kind, title, lang, authority, source, updated_at, body, index_en, unit FROM field_docs WHERE ` + inPack + ` ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DocRow
	for rows.Next() {
		var d DocRow
		if err := rows.Scan(&d.ID, &d.Org, &d.Kind, &d.Title, &d.Lang, &d.Authority, &d.Source, &d.UpdatedAt, &d.Body, &d.IndexEN, &d.Unit); err != nil {
			return nil, err
		}
		d.Size = len(d.Body)
		if len(d.Body) > 400 {
			d.Body = d.Body[:400]
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) RequestApproval(ctx context.Context, id, requester, approver string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE voice_actions SET status = 'awaiting_approval', requested_by = ?, approver = ? WHERE id = ? AND status = 'pending'`, requester, approver, id)
	return err
}

func (s *Store) AwaitingApproval(ctx context.Context, approver string) ([]VoiceAction, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM voice_actions WHERE status = 'awaiting_approval' AND (approver = ? OR ? = '') AND ` + inPack + ` ORDER BY created_at DESC`, approver, approver)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	var out []VoiceAction
	for _, id := range ids {
		if a, err := s.VoiceActionByID(ctx, id); err == nil {
			out = append(out, a)
		}
	}
	return out, nil
}

var (
	emailRe   = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	aadhaarRe = regexp.MustCompile(`\b\d{4}[ -]?\d{4}[ -]?\d{4}\b`)
	cardRe    = regexp.MustCompile(`\b\d(?:[ -]?\d){12,15}\b`)
	panRe     = regexp.MustCompile(`\b[A-Z]{5}\d{4}[A-Z]\b`)
	phoneRe   = regexp.MustCompile(`(?:\+?91[ -]?)?\b[6-9]\d{4}[ -]?\d{5}\b`)
)

// MaskPersonal hides emails, phone, Aadhaar, PAN and card numbers before text is written to logs.
func MaskPersonal(text string) string {
	text = emailRe.ReplaceAllString(text, "[email]")
	text = cardRe.ReplaceAllStringFunc(text, func(m string) string {
		if len(strings.Map(keepDigit, m)) >= 13 {
			return "[card]"
		}
		return m
	})
	text = aadhaarRe.ReplaceAllString(text, "[id number]")
	text = panRe.ReplaceAllString(text, "[PAN]")
	text = phoneRe.ReplaceAllString(text, "[phone]")
	return text
}

func keepDigit(r rune) rune {
	if r >= '0' && r <= '9' {
		return r
	}
	return -1
}

func (s *Store) ReopenAction(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE voice_actions SET status = 'pending' WHERE id = ? AND status = 'awaiting_approval'`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("action %s is not waiting for approval", id)
	}
	return nil
}
