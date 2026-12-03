package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// GroupRule is a filter that files mail into a group or sub-group: "from:hdfc.bank.in subject:kit". Mail that
// passes it is filed there in code, before the model files anything (api/grouprules.go).
type GroupRule struct {
	ID        string `json:"id"`
	Space     string `json:"space"`
	Issue     string `json:"issue,omitempty"`
	Filter    string `json:"filter"`
	Enabled   bool   `json:"enabled"`
	Applied   int    `json:"applied"`
	CreatedAt string `json:"createdAt"`
}

const groupRuleCols = `id, space, issue, filter, enabled, applied, created_at`

func scanGroupRule(row interface{ Scan(...any) error }) (GroupRule, error) {
	var r GroupRule
	var en int
	if err := row.Scan(&r.ID, &r.Space, &r.Issue, &r.Filter, &en, &r.Applied, &r.CreatedAt); err != nil {
		return r, err
	}
	r.Space, r.Issue, r.Filter, r.Enabled = open(r.Space), open(r.Issue), open(r.Filter), en != 0
	return r, nil
}

// GroupRules lists every rule, oldest first (the first that matches a mail files it).
func (s *Store) GroupRules(ctx context.Context) ([]GroupRule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+groupRuleCols+` FROM group_rules ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupRule
	for rows.Next() {
		r, err := scanGroupRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveGroupRule creates a rule, or changes the one with r.ID. A group and a filter are needed.
func (s *Store) SaveGroupRule(ctx context.Context, r GroupRule) (GroupRule, error) {
	r.Space, r.Issue, r.Filter = strings.TrimSpace(r.Space), strings.TrimSpace(r.Issue), strings.TrimSpace(r.Filter)
	if r.Space == "" || r.Filter == "" {
		return r, errors.New("a rule needs a group and a filter")
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
		r.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		_, err := s.db.ExecContext(ctx, `INSERT INTO group_rules (id, space, issue, filter, enabled, applied, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)`,
			r.ID, seal(r.Space), seal(r.Issue), seal(r.Filter), boolInt(r.Enabled), r.CreatedAt)
		return r, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE group_rules SET space = ?, issue = ?, filter = ?, enabled = ? WHERE id = ?`,
		seal(r.Space), seal(r.Issue), seal(r.Filter), boolInt(r.Enabled), r.ID)
	if err != nil {
		return r, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return r, errors.New("no such rule")
	}
	return r, nil
}

// DeleteGroupRule removes a rule. Mail it filed stays where it is.
func (s *Store) DeleteGroupRule(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE inbox_space SET rule_id = '' WHERE rule_id = ?`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM group_rules WHERE id = ?`, id)
	return err
}

// BumpGroupRule counts mail a rule filed.
func (s *Store) BumpGroupRule(ctx context.Context, id string, n int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE group_rules SET applied = applied + ? WHERE id = ?`, n, id)
	return err
}

// PutRuleFiling files an item under a group because a rule says so. It never replaces what the person chose
// (by_person), and it does replace what a model chose: the person's own rule outranks a guess.
func (s *Store) PutRuleFiling(ctx context.Context, itemID, space, issue, ruleID string) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, `INSERT INTO inbox_space (item_id, space, issue, by_person, updated_at, rule_id) VALUES (?, ?, ?, 0, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET space = excluded.space, issue = excluded.issue, updated_at = excluded.updated_at, rule_id = excluded.rule_id, by_desc = 0
		WHERE inbox_space.by_person = 0`, itemID, seal(space), seal(issue), now, ruleID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RuleFilings reads which rule filed which item (item id -> rule id), for the items a rule filed.
func (s *Store) RuleFilings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, rule_id FROM inbox_space WHERE rule_id != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, rule string
		if err := rows.Scan(&id, &rule); err != nil {
			return nil, err
		}
		out[id] = rule
	}
	return out, rows.Err()
}

// GroupDescMatch is what a group description decided for a mail: the group, or none (Space empty).
type GroupDescMatch struct {
	ItemID string `json:"itemId"`
	Space  string `json:"space"`
	Issue  string `json:"issue,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// GroupDescMatchFor reads the decision for a mail; ok is false when none was made yet.
func (s *Store) GroupDescMatchFor(ctx context.Context, itemID string) (GroupDescMatch, bool) {
	m := GroupDescMatch{ItemID: itemID}
	if err := s.db.QueryRowContext(ctx, `SELECT space, issue, reason FROM group_desc_matches WHERE item_id = ?`, itemID).Scan(&m.Space, &m.Issue, &m.Reason); err != nil {
		return m, false
	}
	m.Space, m.Issue, m.Reason = open(m.Space), open(m.Issue), open(m.Reason)
	return m, true
}

// PutGroupDescMatch records the decision for a mail, once: a later call for the same mail changes nothing.
func (s *Store) PutGroupDescMatch(ctx context.Context, m GroupDescMatch) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO group_desc_matches (item_id, space, issue, reason, decided_at) VALUES (?, ?, ?, ?, ?)`,
		m.ItemID, seal(m.Space), seal(m.Issue), seal(m.Reason), time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// PutDescFiling files an item under a group because the group's description fits it. Like a rule's filing it
// never replaces what the person chose, and unlike a rule's it does not replace a rule's filing either: a filter
// is the person's exact word, a description is a reading of it. It replaces only a model's guess or nothing.
func (s *Store) PutDescFiling(ctx context.Context, itemID, space, issue string) (bool, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, `INSERT INTO inbox_space (item_id, space, issue, by_person, updated_at, rule_id, by_desc) VALUES (?, ?, ?, 0, ?, '', 1)
		ON CONFLICT(item_id) DO UPDATE SET space = excluded.space, issue = excluded.issue, updated_at = excluded.updated_at, by_desc = 1
		WHERE inbox_space.by_person = 0 AND inbox_space.rule_id = ''`, itemID, seal(space), seal(issue), now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
