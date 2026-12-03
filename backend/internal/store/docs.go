package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Docs: titled documents that belong to a session (like Claude artifacts), written by an agent or a person.
// Every save keeps the older version, so nothing an agent rewrites is lost and a version can be restored.
// See docs/PLAN-docs.md.

const (
	DocMarkdown = "markdown"
	DocHTML     = "html"

	// MaxDocBytes is the size of one version. MaxDocVersions is how many are kept; the oldest go first.
	MaxDocBytes    = 200 * 1024
	MaxDocVersions = 50

	DocByAgent  = "agent"
	DocByPerson = "person"
)

var (
	ErrDocNotFound = errors.New("no such doc")
	ErrDocTooBig   = errors.New("a doc can be 200 KB at most")
	ErrDocEmpty    = errors.New("a doc needs a title and some content")
)

// Doc is the latest version of a document, with what is needed to list it.
type Doc struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Content   string `json:"content,omitempty"`
	Version   int    `json:"version"`
	By        string `json:"by"` // who wrote the latest version: agent or person
	Owner     string `json:"owner,omitempty"`
	// Shared is true when a share link is switched on. The token itself is only handed to the owner.
	Shared     bool   `json:"shared"`
	ShareToken string `json:"shareToken,omitempty"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// DocVersion is one saved version.
type DocVersion struct {
	Version   int    `json:"version"`
	Title     string `json:"title"`
	Content   string `json:"content,omitempty"`
	By        string `json:"by"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"createdAt"`
}

func cleanDocKind(k string) string {
	if strings.EqualFold(strings.TrimSpace(k), DocHTML) {
		return DocHTML
	}
	return DocMarkdown
}

// SaveDoc creates a doc (id empty) or adds a version to one. A save that changes nothing adds no version, so an
// agent that rewrites the same text on every turn does not fill the history.
func (s *Store) SaveDoc(ctx context.Context, d Doc, note string) (Doc, error) {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || strings.TrimSpace(d.Content) == "" {
		return Doc{}, ErrDocEmpty
	}
	if len(d.Content) > MaxDocBytes {
		return Doc{}, ErrDocTooBig
	}
	if d.By != DocByAgent {
		d.By = DocByPerson
	}
	d.Kind = cleanDocKind(d.Kind)
	now := time.Now().UTC().Format(time.RFC3339Nano)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Doc{}, err
	}
	defer tx.Rollback()

	if d.ID == "" {
		d.ID = uuid.NewString()
		d.Version = 1
		d.CreatedAt, d.UpdatedAt = now, now
		if _, err := tx.ExecContext(ctx, `INSERT INTO docs (id, session_id, title, kind, version, author, owner, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, d.ID, d.SessionID, d.Title, d.Kind, 1, d.By, d.Owner, now, now); err != nil {
			return Doc{}, err
		}
	} else {
		var cur Doc
		var latest string
		err := tx.QueryRowContext(ctx, `SELECT d.session_id, d.title, d.kind, d.version, d.owner, d.created_at,
			(SELECT content FROM doc_versions v WHERE v.doc_id = d.id AND v.version = d.version)
			FROM docs d WHERE d.id = ?`, d.ID).Scan(&cur.SessionID, &cur.Title, &cur.Kind, &cur.Version, &cur.Owner, &cur.CreatedAt, &latest)
		if errors.Is(err, sql.ErrNoRows) {
			return Doc{}, ErrDocNotFound
		}
		if err != nil {
			return Doc{}, err
		}
		d.SessionID, d.Owner, d.CreatedAt = cur.SessionID, cur.Owner, cur.CreatedAt
		if latest == d.Content && cur.Title == d.Title && cur.Kind == d.Kind {
			d.Version, d.UpdatedAt = cur.Version, now
			return d, nil // nothing changed: no new version
		}
		d.Version = cur.Version + 1
		d.UpdatedAt = now
		if _, err := tx.ExecContext(ctx, `UPDATE docs SET title = ?, kind = ?, version = ?, author = ?, updated_at = ? WHERE id = ?`,
			d.Title, d.Kind, d.Version, d.By, now, d.ID); err != nil {
			return Doc{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO doc_versions (doc_id, version, title, content, author, note, created_at)
		VALUES (?,?,?,?,?,?,?)`, d.ID, d.Version, d.Title, d.Content, d.By, note, now); err != nil {
		return Doc{}, err
	}
	// Keep the newest MaxDocVersions.
	if _, err := tx.ExecContext(ctx, `DELETE FROM doc_versions WHERE doc_id = ? AND version <= ?`, d.ID, d.Version-MaxDocVersions); err != nil {
		return Doc{}, err
	}
	if err := tx.Commit(); err != nil {
		return Doc{}, err
	}
	return d, nil
}

const docCols = `d.id, d.session_id, d.title, d.kind, d.version, d.author, d.owner, d.share_token, d.created_at, d.updated_at`

func scanDoc(sc interface{ Scan(...any) error }, d *Doc) error {
	var token string
	if err := sc.Scan(&d.ID, &d.SessionID, &d.Title, &d.Kind, &d.Version, &d.By, &d.Owner, &token, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return err
	}
	d.Shared, d.ShareToken = token != "", token
	return nil
}

// Doc reads one doc with its latest content.
func (s *Store) Doc(ctx context.Context, id string) (Doc, error) {
	var d Doc
	err := scanDoc(s.db.QueryRowContext(ctx, `SELECT `+docCols+` FROM docs d WHERE d.id = ?`, id), &d)
	if errors.Is(err, sql.ErrNoRows) {
		return Doc{}, ErrDocNotFound
	}
	if err != nil {
		return Doc{}, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT content FROM doc_versions WHERE doc_id = ? AND version = ?`, id, d.Version).Scan(&d.Content)
	return d, err
}

// Docs lists docs without their content, newest change first. A session id limits it to that session; a query
// matches the title.
func (s *Store) Docs(ctx context.Context, sessionID, query string) ([]Doc, error) {
	q := `SELECT ` + docCols + ` FROM docs d WHERE 1=1`
	var args []any
	if sessionID != "" {
		q += ` AND d.session_id = ?`
		args = append(args, sessionID)
	}
	if query = strings.TrimSpace(query); query != "" {
		q += ` AND d.title LIKE ?`
		args = append(args, "%"+query+"%")
	}
	q += ` ORDER BY d.updated_at DESC LIMIT 500`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Doc{}
	for rows.Next() {
		var d Doc
		if err := scanDoc(rows, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DocVersions lists a doc's versions, newest first, with content.
func (s *Store) DocVersions(ctx context.Context, id string) ([]DocVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version, title, content, author, note, created_at FROM doc_versions WHERE doc_id = ? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DocVersion{}
	for rows.Next() {
		var v DocVersion
		if err := rows.Scan(&v.Version, &v.Title, &v.Content, &v.By, &v.Note, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// RestoreDoc makes an old version the newest one (a new version, so the history keeps going forward).
func (s *Store) RestoreDoc(ctx context.Context, id string, version int, by string) (Doc, error) {
	var v DocVersion
	err := s.db.QueryRowContext(ctx, `SELECT title, content FROM doc_versions WHERE doc_id = ? AND version = ?`, id, version).Scan(&v.Title, &v.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return Doc{}, ErrDocNotFound
	}
	if err != nil {
		return Doc{}, err
	}
	cur, err := s.Doc(ctx, id)
	if err != nil {
		return Doc{}, err
	}
	cur.Title, cur.Content, cur.By = v.Title, v.Content, by
	out, err := s.SaveDoc(ctx, cur, "restored version "+strconv.Itoa(version))
	if err != nil {
		return Doc{}, err
	}
	out.Shared, out.ShareToken = cur.Shared, cur.ShareToken
	return out, nil
}

// ShareDoc switches the share link on (a new random token) or off (on=false). Switching it off deletes the token,
// so an old link stops working for good; switching it on again makes a different link.
func (s *Store) ShareDoc(ctx context.Context, id string, on bool) (string, error) {
	token := ""
	if on {
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		token = hex.EncodeToString(raw)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE docs SET share_token = ? WHERE id = ?`, token, id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrDocNotFound
	}
	return token, nil
}

// DocByShareToken finds the doc a link opens. An empty or unknown token finds nothing.
func (s *Store) DocByShareToken(ctx context.Context, token string) (Doc, error) {
	if len(token) < 32 {
		return Doc{}, ErrDocNotFound
	}
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM docs WHERE share_token = ?`, token).Scan(&id); err != nil {
		return Doc{}, ErrDocNotFound
	}
	d, err := s.Doc(ctx, id)
	d.ShareToken, d.Owner = "", "" // a reader of the link does not get the link back, or who owns it
	return d, err
}

// DeleteDoc removes a doc and every version.
func (s *Store) DeleteDoc(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM docs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDocNotFound
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM doc_versions WHERE doc_id = ?`, id)
	// A view pinned to it would point at nothing.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM views WHERE doc_id = ?`, id)
	return err
}

// MoveDoc files a doc under a session (or under none: sessionID ""). Versions are untouched.
func (s *Store) MoveDoc(ctx context.Context, id, sessionID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE docs SET session_id = ? WHERE id = ?`, strings.TrimSpace(sessionID), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDocNotFound
	}
	return nil
}
