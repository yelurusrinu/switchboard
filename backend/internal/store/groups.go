package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Group is a user-arranged folder for sessions. Groups nest to any depth via
// ParentID, and a session belongs to at most one group.
//
// This is Manager-owned metadata. Deleting a group never deletes a jcode session;
// it only removes the arrangement.
type Group struct {
	ID        string    `json:"id"`
	ServerID  string    `json:"serverId"`
	ParentID  *string   `json:"parentId"`
	Name      string    `json:"name"`
	Color     string    `json:"color,omitempty"`
	Position  int       `json:"position"`
	Collapsed bool      `json:"collapsed"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	// Children and SessionIDs are filled by GroupTree, not by a flat read.
	Children   []*Group `json:"children,omitempty"`
	SessionIDs []string `json:"sessionIds,omitempty"`
}

// Errors callers are expected to branch on.
var (
	ErrGroupNotFound = errors.New("group not found")
	// ErrGroupCycle means the requested move would make a group its own ancestor.
	// Allowing it would detach a whole subtree from the root and make the tree
	// unreachable, so it is refused rather than repaired.
	ErrGroupCycle = errors.New("that move would put a group inside itself")
	// ErrGroupDepth bounds nesting so a runaway client cannot build a structure
	// the UI cannot render or a recursive read cannot walk.
	ErrGroupDepth = errors.New("group nesting is too deep")
)

// MaxGroupDepth is the deepest allowed nesting, counting the root as depth 1.
const MaxGroupDepth = 10

// CreateGroup adds a group, optionally inside parentID.
func (s *Store) CreateGroup(ctx context.Context, serverID, name string, parentID *string) (*Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("a group name is required")
	}
	if serverID == "" {
		serverID = "local"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if parentID != nil {
		depth, err := groupDepth(ctx, tx, *parentID)
		if err != nil {
			return nil, err
		}
		if depth+1 > MaxGroupDepth {
			return nil, fmt.Errorf("%w: maximum is %d levels", ErrGroupDepth, MaxGroupDepth)
		}
	}

	// Append to the end of its siblings, so a new group appears where the user
	// expects rather than jumping to the top.
	var position int
	row := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM session_groups
		 WHERE server_id = ? AND parent_id IS ?`, serverID, parentID)
	if err := row.Scan(&position); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	id := newID("grp")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_groups (id, server_id, parent_id, name, position, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, serverID, parentID, name, position,
		now.Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &Group{
		ID: id, ServerID: serverID, ParentID: parentID, Name: name,
		Position: position, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// groupDepth counts how many levels down a group sits, root being 1.
func groupDepth(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	depth := 0
	current := &id
	for current != nil {
		if depth > MaxGroupDepth+1 {
			// Defensive: a pre-existing cycle must not spin forever.
			return 0, ErrGroupCycle
		}
		var parent sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT parent_id FROM session_groups WHERE id = ?`, *current).Scan(&parent)
		if err == sql.ErrNoRows {
			return 0, ErrGroupNotFound
		}
		if err != nil {
			return 0, err
		}
		depth++
		if !parent.Valid {
			return depth, nil
		}
		next := parent.String
		current = &next
	}
	return depth, nil
}

// GroupPatch is a partial update; nil fields are left alone.
type GroupPatch struct {
	Name      *string `json:"name,omitempty"`
	Color     *string `json:"color,omitempty"`
	Collapsed *bool   `json:"collapsed,omitempty"`
}

// UpdateGroup applies a patch.
func (s *Store) UpdateGroup(ctx context.Context, serverID, id string, patch GroupPatch) (*Group, error) {
	set := []string{"updated_at = ?"}
	args := []any{time.Now().UTC().Format(time.RFC3339)}

	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return nil, errors.New("a group name is required")
		}
		set = append(set, "name = ?")
		args = append(args, name)
	}
	if patch.Color != nil {
		set = append(set, "color = ?")
		args = append(args, strings.TrimSpace(*patch.Color))
	}
	if patch.Collapsed != nil {
		set = append(set, "collapsed = ?")
		args = append(args, boolToInt(*patch.Collapsed))
	}
	args = append(args, serverID, id)

	result, err := s.db.ExecContext(ctx,
		"UPDATE session_groups SET "+strings.Join(set, ", ")+" WHERE server_id = ? AND id = ?", args...)
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, ErrGroupNotFound
	}
	return s.Group(ctx, serverID, id)
}

// MoveGroup renests a group under newParent, or to the root when newParent is nil.
//
// Refuses a move that would make the group its own ancestor, which is the one way
// a tree like this can be corrupted into an unreachable cycle.
func (s *Store) MoveGroup(ctx context.Context, serverID, id string, newParent *string, position *int) error {
	if newParent != nil && *newParent == id {
		return fmt.Errorf("%w: a group cannot be its own parent", ErrGroupCycle)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM session_groups WHERE server_id = ? AND id = ?`, serverID, id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrGroupNotFound
	}

	if newParent != nil {
		// Walk up from the proposed parent: meeting the moving group means the
		// move would form a cycle.
		cursor := newParent
		steps := 0
		for cursor != nil {
			if *cursor == id {
				return fmt.Errorf("%w: %s is inside %s", ErrGroupCycle, *newParent, id)
			}
			steps++
			if steps > MaxGroupDepth+1 {
				return ErrGroupCycle
			}
			var parent sql.NullString
			err := tx.QueryRowContext(ctx,
				`SELECT parent_id FROM session_groups WHERE server_id = ? AND id = ?`,
				serverID, *cursor).Scan(&parent)
			if err == sql.ErrNoRows {
				return ErrGroupNotFound
			}
			if err != nil {
				return err
			}
			if !parent.Valid {
				break
			}
			next := parent.String
			cursor = &next
		}

		// The subtree being moved must still fit within the depth limit.
		parentDepth, err := groupDepth(ctx, tx, *newParent)
		if err != nil {
			return err
		}
		subtreeHeight, err := subtreeHeight(ctx, tx, serverID, id, 0)
		if err != nil {
			return err
		}
		if parentDepth+subtreeHeight > MaxGroupDepth {
			return fmt.Errorf("%w: the result would be %d levels", ErrGroupDepth, parentDepth+subtreeHeight)
		}
	}

	pos := 0
	if position != nil {
		pos = *position
	} else {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(position), -1) + 1 FROM session_groups
			 WHERE server_id = ? AND parent_id IS ?`, serverID, newParent).Scan(&pos); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE session_groups SET parent_id = ?, position = ?, updated_at = ?
		 WHERE server_id = ? AND id = ?`,
		newParent, pos, time.Now().UTC().Format(time.RFC3339), serverID, id); err != nil {
		return err
	}
	return tx.Commit()
}

// subtreeHeight returns how many levels a group spans, itself counting as 1.
func subtreeHeight(ctx context.Context, tx *sql.Tx, serverID, id string, guard int) (int, error) {
	if guard > MaxGroupDepth+1 {
		return 0, ErrGroupCycle
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM session_groups WHERE server_id = ? AND parent_id = ?`, serverID, id)
	if err != nil {
		return 0, err
	}
	children := []string{}
	for rows.Next() {
		var child string
		if err := rows.Scan(&child); err != nil {
			rows.Close()
			return 0, err
		}
		children = append(children, child)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	tallest := 1
	for _, child := range children {
		height, err := subtreeHeight(ctx, tx, serverID, child, guard+1)
		if err != nil {
			return 0, err
		}
		if height+1 > tallest {
			tallest = height + 1
		}
	}
	return tallest, nil
}

// DeleteGroup removes a group and, by cascade, its subtree and memberships.
// jcode sessions are untouched: they simply become ungrouped.
func (s *Store) DeleteGroup(ctx context.Context, serverID, id string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM session_groups WHERE server_id = ? AND id = ?`, serverID, id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrGroupNotFound
	}
	return nil
}

// Group reads one group.
func (s *Store) Group(ctx context.Context, serverID, id string) (*Group, error) {
	group := &Group{}
	var parent sql.NullString
	var collapsed int
	var created, updated string

	err := s.db.QueryRowContext(ctx,
		`SELECT id, server_id, parent_id, name, color, position, collapsed, created_at, updated_at
		 FROM session_groups WHERE server_id = ? AND id = ?`, serverID, id,
	).Scan(&group.ID, &group.ServerID, &parent, &group.Name, &group.Color,
		&group.Position, &collapsed, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, ErrGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	if parent.Valid {
		group.ParentID = &parent.String
	}
	group.Collapsed = collapsed != 0
	group.CreatedAt, _ = time.Parse(time.RFC3339, created)
	group.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return group, nil
}

// GroupTree returns the full hierarchy with each group's session ids attached.
//
// Built from two flat queries rather than a recursive one, so the cost does not
// grow with depth and a cycle cannot cause unbounded recursion.
func (s *Store) GroupTree(ctx context.Context, serverID string) ([]*Group, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, server_id, parent_id, name, color, position, collapsed, created_at, updated_at
		 FROM session_groups WHERE server_id = ?
		 ORDER BY position, name`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := map[string]*Group{}
	order := []*Group{}
	for rows.Next() {
		group := &Group{}
		var parent sql.NullString
		var collapsed int
		var created, updated string
		if err := rows.Scan(&group.ID, &group.ServerID, &parent, &group.Name, &group.Color,
			&group.Position, &collapsed, &created, &updated); err != nil {
			return nil, err
		}
		if parent.Valid {
			group.ParentID = &parent.String
		}
		group.Collapsed = collapsed != 0
		group.CreatedAt, _ = time.Parse(time.RFC3339, created)
		group.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		group.Children = []*Group{}
		group.SessionIDs = []string{}
		byID[group.ID] = group
		order = append(order, group)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	memberRows, err := s.db.QueryContext(ctx,
		`SELECT group_id, session_id FROM session_group_members
		 WHERE server_id = ? ORDER BY position, session_id`, serverID)
	if err != nil {
		return nil, err
	}
	defer memberRows.Close()
	for memberRows.Next() {
		var groupID, sessionID string
		if err := memberRows.Scan(&groupID, &sessionID); err != nil {
			return nil, err
		}
		if group, ok := byID[groupID]; ok {
			group.SessionIDs = append(group.SessionIDs, sessionID)
		}
	}
	if err := memberRows.Err(); err != nil {
		return nil, err
	}

	roots := []*Group{}
	for _, group := range order {
		if group.ParentID == nil {
			roots = append(roots, group)
			continue
		}
		parent, ok := byID[*group.ParentID]
		if !ok {
			// A parent that no longer exists would otherwise hide the group
			// entirely; surfacing it at the root keeps it reachable.
			roots = append(roots, group)
			continue
		}
		parent.Children = append(parent.Children, group)
	}
	return roots, nil
}

// AssignSession puts a session into a group, replacing any previous assignment.
// Passing an empty groupID removes it from every group.
func (s *Store) AssignSession(ctx context.Context, serverID, sessionID, groupID string, position *int) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("a session id is required")
	}

	if groupID == "" {
		_, err := s.db.ExecContext(ctx,
			`DELETE FROM session_group_members WHERE server_id = ? AND session_id = ?`,
			serverID, sessionID)
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM session_groups WHERE server_id = ? AND id = ?`,
		serverID, groupID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrGroupNotFound
	}

	pos := 0
	if position != nil {
		pos = *position
	} else {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(position), -1) + 1 FROM session_group_members WHERE group_id = ?`,
			groupID).Scan(&pos); err != nil {
			return err
		}
	}

	// A session lives in at most one group, so this replaces rather than adds.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_group_members (session_id, server_id, group_id, position, assigned_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(server_id, session_id) DO UPDATE SET
		   group_id = excluded.group_id,
		   position = excluded.position,
		   assigned_at = excluded.assigned_at`,
		sessionID, serverID, groupID, pos, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// SessionGroups maps session id to group id for one server, so the session list
// can be annotated without a query per row.
func (s *Store) SessionGroups(ctx context.Context, serverID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, group_id FROM session_group_members WHERE server_id = ?`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var sessionID, groupID string
		if err := rows.Scan(&sessionID, &groupID); err != nil {
			return nil, err
		}
		out[sessionID] = groupID
	}
	return out, rows.Err()
}

// GroupNamesForSession returns the assigned group and its ancestors, nearest
// first. These names are user-authored project buckets, so they are useful as a
// fallback when old jcode sessions were started from the wrong working directory.
func (s *Store) GroupNamesForSession(ctx context.Context, serverID, sessionID string) ([]string, error) {
	var groupID string
	err := s.db.QueryRowContext(ctx,
		`SELECT group_id FROM session_group_members WHERE server_id = ? AND session_id = ?`,
		serverID, sessionID).Scan(&groupID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	names := []string{}
	seen := map[string]bool{}
	for groupID != "" {
		if seen[groupID] {
			return names, ErrGroupCycle
		}
		seen[groupID] = true

		var name string
		var parent sql.NullString
		if err := s.db.QueryRowContext(ctx,
			`SELECT name, parent_id FROM session_groups WHERE server_id = ? AND id = ?`,
			serverID, groupID).Scan(&name, &parent); err != nil {
			if err == sql.ErrNoRows {
				return names, nil
			}
			return nil, err
		}
		if strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
		if !parent.Valid {
			break
		}
		groupID = parent.String
	}
	return names, nil
}

// ReorderGroups sets sibling order in one transaction, which is what a drag
// within a level produces.
func (s *Store) ReorderGroups(ctx context.Context, serverID string, orderedIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(time.RFC3339)
	for position, id := range orderedIDs {
		if _, err := tx.ExecContext(ctx,
			`UPDATE session_groups SET position = ?, updated_at = ? WHERE server_id = ? AND id = ?`,
			position, now, serverID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
