package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// GroupNote is something the person said about what belongs in a group (a space) or a sub-group (an
// issue in it). A "definition" is written by hand ("candidate onboarding questions from HDFC HR"); a
// "lesson" comes from moving a message and saying why, and carries what was moved (Context).
type GroupNote struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // definition | lesson
	Space     string `json:"space"`
	Issue     string `json:"issue,omitempty"`
	Body      string `json:"body"`
	Context   string `json:"context,omitempty"`
	CreatedAt string `json:"createdAt"`
}

const (
	NoteDefinition = "definition"
	NoteLesson     = "lesson"
	// lessonsKept is how many lessons are kept per group: the newest, so what was learned long ago and
	// since changed does not outvote what was just said.
	lessonsKept = 30
)

// GroupNotes returns every note, definitions first, then lessons newest first.
func (s *Store) GroupNotes(ctx context.Context) ([]GroupNote, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, space, issue, body, context, created_at FROM group_notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupNote
	for rows.Next() {
		var n GroupNote
		if err := rows.Scan(&n.ID, &n.Kind, &n.Space, &n.Issue, &n.Body, &n.Context, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Space, n.Issue, n.Body, n.Context = open(n.Space), open(n.Issue), open(n.Body), open(n.Context)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Kind == NoteDefinition) != (out[j].Kind == NoteDefinition) {
			return out[i].Kind == NoteDefinition
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out, nil
}

// SetGroupDefinition sets what belongs in a group (issue "" for the whole group). An empty body removes it.
// There is one definition per group or sub-group: setting it again replaces it.
func (s *Store) SetGroupDefinition(ctx context.Context, space, issue, body string) error {
	space, issue, body = strings.TrimSpace(space), strings.TrimSpace(issue), strings.TrimSpace(body)
	if space == "" {
		return nil
	}
	all, err := s.GroupNotes(ctx)
	if err != nil {
		return err
	}
	for _, n := range all {
		if n.Kind == NoteDefinition && n.Space == space && n.Issue == issue {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM group_notes WHERE id = ?`, n.ID); err != nil {
				return err
			}
		}
	}
	if body == "" {
		return nil
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO group_notes (id, kind, space, issue, body, context, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), NoteDefinition, seal(space), seal(issue), seal(body), seal(""), time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// AddGroupLesson records why a message was moved into a group (or sub-group), keeping the newest
// lessonsKept for that group.
func (s *Store) AddGroupLesson(ctx context.Context, space, issue, body, about string) (GroupNote, error) {
	space, issue, body = strings.TrimSpace(space), strings.TrimSpace(issue), strings.TrimSpace(body)
	n := GroupNote{ID: uuid.NewString(), Kind: NoteLesson, Space: space, Issue: issue, Body: body, Context: strings.TrimSpace(about), CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if space == "" || body == "" {
		return n, nil
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO group_notes (id, kind, space, issue, body, context, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Kind, seal(space), seal(issue), seal(body), seal(n.Context), n.CreatedAt); err != nil {
		return n, err
	}
	all, err := s.GroupNotes(ctx)
	if err != nil {
		return n, err
	}
	kept := 0
	for _, o := range all { // newest first
		if o.Kind != NoteLesson || o.Space != space || o.Issue != issue {
			continue
		}
		if kept++; kept > lessonsKept {
			_, _ = s.db.ExecContext(ctx, `DELETE FROM group_notes WHERE id = ?`, o.ID)
		}
	}
	return n, nil
}

// DeleteGroupNote forgets one note.
func (s *Store) DeleteGroupNote(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM group_notes WHERE id = ?`, id)
	return err
}

// RenameGroupNotes follows a rename of a group (or, with issue set, one sub-group) so what was said
// about it stays attached.
func (s *Store) RenameGroupNotes(ctx context.Context, space, issue, newName string) error {
	all, err := s.GroupNotes(ctx)
	if err != nil {
		return err
	}
	for _, n := range all {
		if n.Space != space || (issue != "" && n.Issue != issue) {
			continue
		}
		if issue == "" {
			n.Space = newName
		} else {
			n.Issue = newName
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE group_notes SET space = ?, issue = ? WHERE id = ?`, seal(n.Space), seal(n.Issue), n.ID); err != nil {
			return err
		}
	}
	return nil
}
