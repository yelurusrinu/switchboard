package store

import (
	"context"
	"database/sql"
	"errors"
)

/**
 * Who may see a session.
 *
 * Sessions are private to whoever created them. This is the one place that
 * decides, used by the list query and by every route that takes a session id,
 * because the alternative — filtering in the list and checking in the routes —
 * is two implementations that drift. The force-push hole was exactly that: a
 * role was read-only in the permission table and in the UI, and one route
 * gated on the wrong permission let an operator write anyway.
 *
 * A session id is unguessable, so nobody stumbles onto one. But ids travel:
 * they are in the URL, they get pasted into chat, they appear in logs. The
 * list being filtered is the product; this check is what makes the filter
 * true.
 */

/**
 * CanSeeSession reports whether a user may see one session.
 *
 * Three ways to qualify, in the order they are cheapest to answer:
 *
 *   the super administrator, who can see everything
 *   the creator
 *   someone it has been shared with, directly or through a team
 *
 * A session with no recorded creator is visible only to the super
 * administrator. Those predate ownership or were started from a terminal, and
 * handing them to whoever asks would be inventing a fact; `cmd/claim` exists
 * to assign them deliberately.
 */
func (s *Store) CanSeeSession(ctx context.Context, user *User, serverID, sessionID string) (bool, error) {
	if user == nil {
		return false, nil
	}
	if Can(user.Role, PermViewAllSessions) {
		return true, nil
	}
	if serverID == "" {
		serverID = "local"
	}

	var owner sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT created_by FROM session_metadata WHERE server_id = ? AND session_id = ?`,
		serverID, sessionID).Scan(&owner)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		/**
		 * No metadata row at all.
		 *
		 * The session exists as far as the runtime is concerned but the
		 * Manager has never recorded anything about it, which is the same
		 * situation as an unowned row: nobody can claim it, so nobody but the
		 * super administrator sees it.
		 */
		return false, nil
	case err != nil:
		return false, err
	}

	if !owner.Valid || owner.String == "" {
		return false, nil
	}
	if owner.String == user.ID {
		return true, nil
	}

	return s.sessionSharedWith(ctx, user.ID, serverID, sessionID)
}

/**
 * sessionSharedWith answers whether a session was shared with this user.
 *
 * Directly, or with a team they belong to. Phase 2 adds the UI for creating
 * these; the table and the check exist now so that the boundary is written
 * once rather than retrofitted around a screen.
 */
func (s *Store) sessionSharedWith(ctx context.Context, userID, serverID, sessionID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM session_shares
		WHERE server_id = ? AND session_id = ?
		  AND (
		    (subject_kind = 'user' AND subject_id = ?)
		    OR (subject_kind = 'team' AND subject_id IN (
		          SELECT team_id FROM team_members WHERE user_id = ?
		       ))
		  )`,
		serverID, sessionID, userID, userID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

/**
 * VisibleSessionIDs returns the sessions a user may see, as a set.
 *
 * For the list endpoint, which would otherwise ask CanSeeSession once per row:
 * the list is the busiest query in the app and a per-row lookup there is how a
 * sidebar becomes slow at a few hundred sessions.
 *
 * Returns nil when the caller can see everything, which the caller reads as
 * "no filtering needed" rather than "nothing is visible". Those two are
 * opposite answers and a bool is the only honest way to tell them apart.
 */
func (s *Store) VisibleSessionIDs(ctx context.Context, user *User, serverID string) (ids map[string]bool, unrestricted bool, err error) {
	if user == nil {
		return map[string]bool{}, false, nil
	}
	if Can(user.Role, PermViewAllSessions) {
		return nil, true, nil
	}
	if serverID == "" {
		serverID = "local"
	}

	visible := map[string]bool{}

	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id FROM session_metadata WHERE server_id = ? AND created_by = ?`,
		serverID, user.ID)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, false, err
		}
		visible[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	shared, err := s.db.QueryContext(ctx, `
		SELECT session_id FROM session_shares
		WHERE server_id = ?
		  AND (
		    (subject_kind = 'user' AND subject_id = ?)
		    OR (subject_kind = 'team' AND subject_id IN (
		          SELECT team_id FROM team_members WHERE user_id = ?
		       ))
		  )`, serverID, user.ID, user.ID)
	if err != nil {
		return nil, false, err
	}
	defer shared.Close()
	for shared.Next() {
		var id string
		if err := shared.Scan(&id); err != nil {
			return nil, false, err
		}
		visible[id] = true
	}
	return visible, false, shared.Err()
}

// Share kinds.
const (
	ShareWithUser = "user"
	ShareWithTeam = "team"
)

/**
 * SessionOwner reports who created a session.
 *
 * Separate from CanSeeSession because seeing and sharing are different
 * questions: somebody a session was shared with can open it, and must not be
 * able to pass it on. Returns an empty string when the session has no owner,
 * which is not an error: sessions that predate ownership are exactly that.
 */
func (s *Store) SessionOwner(ctx context.Context, serverID, sessionID string) (string, error) {
	if serverID == "" {
		serverID = "local"
	}
	var owner sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT created_by FROM session_metadata WHERE server_id = ? AND session_id = ?`,
		serverID, sessionID).Scan(&owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	}
	if !owner.Valid {
		return "", nil
	}
	return owner.String, nil
}

/**
 * ShareSession grants another user or a team access to a session.
 *
 * Only the creator or the super administrator may share, which the caller
 * enforces: this records the grant.
 */
func (s *Store) ShareSession(ctx context.Context, serverID, sessionID, kind, subjectID, sharedBy string) error {
	if kind != ShareWithUser && kind != ShareWithTeam {
		return errors.New("a session can be shared with a user or a team")
	}
	if serverID == "" {
		serverID = "local"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO session_shares (server_id, session_id, subject_kind, subject_id, shared_by, shared_at)
		VALUES (?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(server_id, session_id, subject_kind, subject_id) DO NOTHING`,
		serverID, sessionID, kind, subjectID, sharedBy)
	return err
}

// UnshareSession withdraws a grant.
func (s *Store) UnshareSession(ctx context.Context, serverID, sessionID, kind, subjectID string) error {
	if serverID == "" {
		serverID = "local"
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM session_shares
		 WHERE server_id = ? AND session_id = ? AND subject_kind = ? AND subject_id = ?`,
		serverID, sessionID, kind, subjectID)
	return err
}

// SessionShare is one grant on one session.
type SessionShare struct {
	SessionID   string `json:"sessionId"`
	SubjectKind string `json:"subjectKind"`
	SubjectID   string `json:"subjectId"`
	// SubjectName is the person's or team's name, joined for display.
	SubjectName string `json:"subjectName,omitempty"`
	SharedBy    string `json:"sharedBy,omitempty"`
}

// SessionShares lists who a session has been shared with.
func (s *Store) SessionShares(ctx context.Context, serverID, sessionID string) ([]SessionShare, error) {
	if serverID == "" {
		serverID = "local"
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT sh.session_id, sh.subject_kind, sh.subject_id,
		       COALESCE(u.name, t.name, ''), COALESCE(sh.shared_by, '')
		FROM session_shares sh
		LEFT JOIN users u ON sh.subject_kind = 'user' AND u.id = sh.subject_id
		LEFT JOIN teams t ON sh.subject_kind = 'team' AND t.id = sh.subject_id
		WHERE sh.server_id = ? AND sh.session_id = ?`, serverID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	shares := []SessionShare{}
	for rows.Next() {
		var share SessionShare
		if err := rows.Scan(&share.SessionID, &share.SubjectKind, &share.SubjectID,
			&share.SubjectName, &share.SharedBy); err != nil {
			return nil, err
		}
		shares = append(shares, share)
	}
	return shares, rows.Err()
}
