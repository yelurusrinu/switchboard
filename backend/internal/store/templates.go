package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

/**
 * Template is a prompt you send often (ROADMAP S4): "Review this PR for
 * {{focus}}". Inserted from the composer's / menu, beside skills (a skill is
 * a playbook the agent runs; a template is text you send). Variables in
 * {{double braces}} are asked for on insert.
 */
type Template struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner,omitempty"`
	Name      string    `json:"name"`
	Body      string    `json:"body"`
	Shared    bool      `json:"shared"`
	Uses      int       `json:"uses"`
	Vars      []string  `json:"vars"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

var templateVar = regexp.MustCompile(`\{\{\s*([A-Za-z][\w .-]{0,40}?)\s*\}\}`)

// TemplateVars are the {{names}} in a body, in order, once each.
func TemplateVars(body string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range templateVar.FindAllStringSubmatch(body, -1) {
		n := strings.TrimSpace(m[1])
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

var nameOK = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Validate: a slug-like name (it is typed after /) and a body.
func (t Template) Validate() error {
	if !nameOK.MatchString(t.Name) {
		return errors.New("a template name is lowercase letters, digits and dashes (it is typed after /), up to 40")
	}
	if strings.TrimSpace(t.Body) == "" || len(t.Body) > 20000 {
		return errors.New("a template needs some text (20,000 characters at most)")
	}
	return nil
}

func scanTemplate(row interface{ Scan(...any) error }) (*Template, error) {
	var t Template
	var shared int
	var created, updated string
	if err := row.Scan(&t.ID, &t.Owner, &t.Name, &t.Body, &shared, &t.Uses, &created, &updated); err != nil {
		return nil, err
	}
	t.Shared = shared != 0
	t.Vars = TemplateVars(t.Body)
	t.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	t.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &t, nil
}

const templateCols = `id, owner, name, body, shared, uses, created_at, updated_at`

// Templates are the ones this person can use: theirs, and the shared ones.
// Most used first, then by name.
func (s *Store) Templates(ctx context.Context, owner string) ([]*Template, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+templateCols+` FROM templates WHERE owner = ? OR shared = 1 ORDER BY uses DESC, name`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) Template(ctx context.Context, id string) (*Template, error) {
	return scanTemplate(s.db.QueryRowContext(ctx, `SELECT `+templateCols+` FROM templates WHERE id = ?`, id))
}

// SaveTemplate adds one (no ID) or updates its owner's own (with ID).
func (s *Store) SaveTemplate(ctx context.Context, t Template) (*Template, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	// One name per owner: it is how / finds it.
	var clash string
	_ = s.db.QueryRowContext(ctx, `SELECT id FROM templates WHERE name = ? AND owner = ? AND id != ?`, t.Name, t.Owner, t.ID).Scan(&clash)
	if clash != "" {
		return nil, errors.New("you already have a template with that name")
	}
	shared := 0
	if t.Shared {
		shared = 1
	}
	if t.ID == "" {
		var b [6]byte
		_, _ = rand.Read(b[:])
		t.ID = "tpl_" + hex.EncodeToString(b[:])
		if _, err := s.db.ExecContext(ctx, `INSERT INTO templates (`+templateCols+`) VALUES (?, ?, ?, ?, ?, 0, ?, ?)`, t.ID, t.Owner, t.Name, t.Body, shared, now, now); err != nil {
			return nil, err
		}
	} else {
		res, err := s.db.ExecContext(ctx, `UPDATE templates SET name = ?, body = ?, shared = ?, updated_at = ? WHERE id = ? AND owner = ?`, t.Name, t.Body, shared, now, t.ID, t.Owner)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, sql.ErrNoRows
		}
	}
	return s.Template(ctx, t.ID)
}

// DeleteTemplate removes its owner's template.
func (s *Store) DeleteTemplate(ctx context.Context, id, owner string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM templates WHERE id = ? AND owner = ?`, id, owner)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UseTemplate counts an insert, so the most used come first.
func (s *Store) UseTemplate(ctx context.Context, id string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE templates SET uses = uses + 1 WHERE id = ?`, id)
}
