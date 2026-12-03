package store

import (
	"context"
	"time"
)

// InboxSpace files an item under what it is about: a space (client,
// organisation or project) and an issue in it. See api/spaces.go.
type InboxSpace struct {
	ItemID   string `json:"itemId"`
	Space    string `json:"space"`
	Issue    string `json:"issue"`
	ByPerson bool   `json:"byPerson,omitempty"`
	// RuleID: the rule of yours that filed it here, when one did (api/grouprules.go).
	RuleID string `json:"ruleId,omitempty"`
	// ByDesc: a group's written description put it here (api/groupdesc.go).
	ByDesc bool `json:"byDesc,omitempty"`
}

// InboxSpacesAll returns every filing, by item id.
func (s *Store) InboxSpacesAll(ctx context.Context) (map[string]*InboxSpace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, space, issue, by_person, rule_id, by_desc FROM inbox_space`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*InboxSpace{}
	for rows.Next() {
		var f InboxSpace
		var by, desc int
		if err := rows.Scan(&f.ItemID, &f.Space, &f.Issue, &by, &f.RuleID, &desc); err != nil {
			return nil, err
		}
		f.Space, f.Issue, f.ByPerson, f.ByDesc = open(f.Space), open(f.Issue), by != 0, desc != 0
		out[f.ItemID] = &f
	}
	return out, rows.Err()
}

// PutInboxSpace files an item. A model's read never replaces the person's
// choice, nor a filing one of the person's filters or group descriptions made; the person's always does.
// Order of authority: you > a filter of yours > a group description of yours > the model's guess.
func (s *Store) PutInboxSpace(ctx context.Context, f InboxSpace) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	by := boolInt(f.ByPerson)
	_, err := s.db.ExecContext(ctx, `INSERT INTO inbox_space (item_id, space, issue, by_person, updated_at, rule_id, by_desc) VALUES (?, ?, ?, ?, ?, '', 0)
		ON CONFLICT(item_id) DO UPDATE SET space = excluded.space, issue = excluded.issue, by_person = excluded.by_person, updated_at = excluded.updated_at, rule_id = '', by_desc = 0
		WHERE excluded.by_person = 1 OR (inbox_space.by_person = 0 AND inbox_space.rule_id = '' AND inbox_space.by_desc = 0)`,
		f.ItemID, seal(f.Space), seal(f.Issue), by, now)
	return err
}

// RenameInboxSpace renames a space (or, with issue set, one issue in it)
// for every item filed there, as the person's choice.
func (s *Store) RenameInboxSpace(ctx context.Context, space, issue, newName string) (int, error) {
	all, err := s.InboxSpacesAll(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range all {
		if f.Space != space || (issue != "" && f.Issue != issue) {
			continue
		}
		if issue == "" {
			f.Space = newName
		} else {
			f.Issue = newName
		}
		f.ByPerson = true
		if err := s.PutInboxSpace(ctx, *f); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
