package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// InboxSummary is a thread's kept summary.
type InboxSummary struct {
	ItemID    string    `json:"itemId"`
	Text      string    `json:"text"`
	Covers    string    `json:"-"`
	Edited    bool      `json:"edited"`
	Model     string    `json:"model,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Stale: messages arrived after the one it covers (set when read).
	Stale bool `json:"stale"`
}

// InboxSummaryFor returns the kept summary, or nil.
func (s *Store) InboxSummaryFor(ctx context.Context, itemID string) (*InboxSummary, error) {
	var sm InboxSummary
	var edited int
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT item_id, text, covers, edited, model, created_at, updated_at FROM inbox_summaries WHERE item_id = ?`, itemID).
		Scan(&sm.ItemID, &sm.Text, &sm.Covers, &edited, &sm.Model, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sm.Text = open(sm.Text)
	sm.Edited = edited != 0
	sm.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	sm.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &sm, nil
}

// PutInboxSummary keeps a summary (generated or corrected).
func (s *Store) PutInboxSummary(ctx context.Context, sm InboxSummary) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	edited := 0
	if sm.Edited {
		edited = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_summaries (item_id, text, covers, edited, model, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET text = excluded.text, covers = excluded.covers, edited = excluded.edited, model = excluded.model, updated_at = excluded.updated_at`,
		sm.ItemID, seal(sm.Text), sm.Covers, edited, sm.Model, now, now)
	return err
}

// InboxItemCovers is the item's latest message id (what a summary is "of").
func (s *Store) InboxItemCovers(ctx context.Context, itemID string) (string, error) {
	var ext string
	err := s.db.QueryRowContext(ctx, `SELECT external_id FROM inbox_items WHERE id = ?`, itemID).Scan(&ext)
	return ext, err
}
