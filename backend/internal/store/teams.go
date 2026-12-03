package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

/**
 * Teams: sets of people, and the projects they work on.
 *
 * Deliberately not `session_groups`. A group is a folder in the sidebar for
 * arranging sessions; a team is a set of people with roles and projects. They
 * would share a word and nothing else, and every later query would have to say
 * which kind it meant.
 *
 * The role lives on the membership, not the account, which is the whole point:
 * the same person is a developer on one team and an operator on another. The
 * role on `users` becomes a floor rather than the answer. See EffectiveRole.
 */

// Team is a set of people and the projects they work on.
type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	/**
	 * WorkspacePath is where this team's projects live on disk.
	 *
	 * Empty until phase 2 provisions it. Recorded now so the column does not
	 * have to be added later to a table with rows in it.
	 */
	WorkspacePath string    `json:"workspacePath,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	// MemberCount is filled by Teams(), not stored.
	MemberCount int `json:"memberCount"`
}

// TeamMember is one person's place in one team.
type TeamMember struct {
	TeamID  string    `json:"teamId"`
	UserID  string    `json:"userId"`
	Name    string    `json:"name,omitempty"`
	Email   string    `json:"email,omitempty"`
	Role    string    `json:"role"`
	AddedAt time.Time `json:"addedAt"`
}

// TeamMembership is one of the teams a person belongs to, with their role in it.
type TeamMembership struct {
	TeamID string `json:"teamId"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Role   string `json:"role"`
}

// Access levels a team can hold on a project.
const (
	AccessRead  = "read"
	AccessWrite = "write"
)

var (
	ErrTeamNotFound = errors.New("team not found")
	ErrTeamExists   = errors.New("a team with that name already exists")
	ErrNotAMember   = errors.New("that account is not a member of this team")
)

// slugPattern is what a slug may contain.
//
// Narrow on purpose: in phase 2 this names a directory and a unix group, so a
// slug that is merely "unique" is not enough. It must also be a safe path
// component and a legal group name, which rules out dots, slashes and spaces.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}[a-z0-9]$`)

/**
 * Slugify turns a team name into a safe identifier.
 *
 * Lower-cased, non-alphanumerics collapsed to single hyphens, trimmed. The
 * result is validated rather than trusted: a name of "..." or "///" produces
 * an empty string, and returning that as a directory name is how a path like
 * `/srv/teams/` gets created and then removed recursively.
 */
func Slugify(name string) (string, error) {
	lowered := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastHyphen := false
	for _, r := range lowered {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastHyphen = false
		default:
			if !lastHyphen && b.Len() > 0 {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("%q does not make a usable team identifier: use letters and numbers", name)
	}
	return slug, nil
}

// CreateTeam adds a team.
func (s *Store) CreateTeam(ctx context.Context, name, description string) (*Team, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("a team name is required")
	}
	slug, err := Slugify(name)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	team := &Team{
		ID:          newID("team"),
		Name:        name,
		Slug:        slug,
		Description: strings.TrimSpace(description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO teams (id, name, slug, description, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		team.ID, team.Name, team.Slug, team.Description,
		now.Format(time.RFC3339), now.Format(time.RFC3339))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrTeamExists
		}
		return nil, err
	}
	return team, nil
}

// Teams lists every team, with how many people are in each.
func (s *Store) Teams(ctx context.Context) ([]Team, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.name, t.slug, t.description, COALESCE(t.workspace_path, ''),
		        t.created_at, t.updated_at, COUNT(m.user_id)
		 FROM teams t
		 LEFT JOIN team_members m ON m.team_id = t.id
		 GROUP BY t.id
		 ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	teams := []Team{}
	for rows.Next() {
		var (
			t                    Team
			createdAt, updatedAt string
		)
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Description, &t.WorkspacePath,
			&createdAt, &updatedAt, &t.MemberCount); err != nil {
			return nil, err
		}
		t.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
		t.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

// Team reads one team.
func (s *Store) Team(ctx context.Context, id string) (*Team, error) {
	var (
		t                    Team
		createdAt, updatedAt string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, slug, description, COALESCE(workspace_path, ''), created_at, updated_at
		 FROM teams WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Slug, &t.Description, &t.WorkspacePath, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	t.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return &t, nil
}

// DeleteTeam removes a team. Memberships and project links go with it.
func (s *Store) DeleteTeam(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM teams WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrTeamNotFound
	}
	return nil
}

/**
 * AddTeamMember puts a person in a team with a role.
 *
 * Upserts, so changing someone's role is the same call rather than a delete
 * and an insert that could leave them in neither state if it failed halfway.
 */
func (s *Store) AddTeamMember(ctx context.Context, teamID, userID, role string) error {
	if _, ok := rolePermissions[role]; !ok {
		return fmt.Errorf("unknown role %q", role)
	}
	// Checked rather than left to the foreign key, so the caller gets "no such
	// team" instead of a constraint error naming a column.
	if _, err := s.Team(ctx, teamID); err != nil {
		return err
	}
	if _, err := s.UserByID(ctx, userID); err != nil {
		return err
	}

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO team_members (team_id, user_id, role, added_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(team_id, user_id) DO UPDATE SET role = excluded.role`,
		teamID, userID, role, time.Now().UTC().Format(time.RFC3339))
	return err
}

// RemoveTeamMember takes a person out of a team.
func (s *Store) RemoveTeamMember(ctx context.Context, teamID, userID string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotAMember
	}
	return nil
}

// TeamMembers lists who is in a team.
func (s *Store) TeamMembers(ctx context.Context, teamID string) ([]TeamMember, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.team_id, m.user_id, u.name, COALESCE(u.email, ''), m.role, m.added_at
		 FROM team_members m
		 JOIN users u ON u.id = m.user_id
		 WHERE m.team_id = ?
		 ORDER BY u.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := []TeamMember{}
	for rows.Next() {
		var (
			m       TeamMember
			addedAt string
		)
		if err := rows.Scan(&m.TeamID, &m.UserID, &m.Name, &m.Email, &m.Role, &addedAt); err != nil {
			return nil, err
		}
		m.AddedAt, _ = time.Parse(time.RFC3339, addedAt)
		members = append(members, m)
	}
	return members, rows.Err()
}

// TeamsForUser lists the teams someone belongs to, with their role in each.
func (s *Store) TeamsForUser(ctx context.Context, userID string) ([]TeamMembership, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.name, t.slug, m.role
		 FROM team_members m
		 JOIN teams t ON t.id = m.team_id
		 WHERE m.user_id = ?
		 ORDER BY t.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	memberships := []TeamMembership{}
	for rows.Next() {
		var m TeamMembership
		if err := rows.Scan(&m.TeamID, &m.Name, &m.Slug, &m.Role); err != nil {
			return nil, err
		}
		memberships = append(memberships, m)
	}
	return memberships, rows.Err()
}

/**
 * EffectiveRole is the role a person actually has in a team.
 *
 * Two rules, and the order matters:
 *
 *   An admin is an admin everywhere. Instance administration is not something
 *   a team membership can take away, and the alternative is an admin who
 *   cannot fix a team they are not in.
 *
 *   Otherwise the team membership decides, because per-team roles are the
 *   point. The account's own role is a floor for people with no membership,
 *   not a ceiling on the team's grant.
 *
 * Someone who is not a member gets their account role, which for a developer
 * means their own sessions and nothing of this team's.
 */
func (s *Store) EffectiveRole(ctx context.Context, userID, teamID string) (string, error) {
	user, err := s.UserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if user.Role == RoleAdmin {
		return RoleAdmin, nil
	}
	if teamID == "" {
		return user.Role, nil
	}

	var role string
	err = s.db.QueryRowContext(ctx,
		`SELECT role FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID).
		Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return user.Role, nil
	}
	if err != nil {
		return "", err
	}
	return role, nil
}

/**
 * CanInTeam answers whether someone may do a thing in a team.
 *
 * The single call an API handler should make. Resolving the role and then
 * checking a permission is two steps that are easy to get half-right.
 */
func (s *Store) CanInTeam(ctx context.Context, userID, teamID, permission string) (bool, error) {
	role, err := s.EffectiveRole(ctx, userID, teamID)
	if err != nil {
		return false, err
	}
	return Can(role, permission), nil
}

// SetTeamProject links a project to a team with an access level.
func (s *Store) SetTeamProject(ctx context.Context, teamID, projectID, access string) error {
	if access != AccessRead && access != AccessWrite {
		return fmt.Errorf("unknown access level %q", access)
	}
	if _, err := s.Team(ctx, teamID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO team_projects (team_id, project_id, access, added_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(team_id, project_id) DO UPDATE SET access = excluded.access`,
		teamID, projectID, access, time.Now().UTC().Format(time.RFC3339))
	return err
}

// RemoveTeamProject unlinks a project from a team.
func (s *Store) RemoveTeamProject(ctx context.Context, teamID, projectID string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM team_projects WHERE team_id = ? AND project_id = ?`, teamID, projectID)
	return err
}

// TeamProjectIDs lists the projects a team works on.
func (s *Store) TeamProjectIDs(ctx context.Context, teamID string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT project_id, access FROM team_projects WHERE team_id = ?`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	access := map[string]string{}
	for rows.Next() {
		var id, level string
		if err := rows.Scan(&id, &level); err != nil {
			return nil, err
		}
		access[id] = level
	}
	return access, rows.Err()
}

/**
 * SetSessionOwner records who created a session and for which team.
 *
 * Written when the session is created rather than derived later. There is no
 * way to work out afterwards who made a session: the runtimes do not record it
 * and the Manager, until now, did not either.
 */
func (s *Store) SetSessionOwner(ctx context.Context, serverID, sessionID, userID, teamID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if serverID == "" {
		serverID = "local"
	}
	var team any
	if teamID != "" {
		team = teamID
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO session_metadata (session_id, server_id, created_by, team_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(server_id, session_id) DO UPDATE SET
		   created_by = COALESCE(session_metadata.created_by, excluded.created_by),
		   team_id = COALESCE(session_metadata.team_id, excluded.team_id),
		   updated_at = excluded.updated_at`,
		sessionID, serverID, userID, team, now, now)
	return err
}

/**
 * SessionOwners maps session ids to the account that created them.
 *
 * One query for the whole list rather than one per session: the list endpoint
 * is the busiest in the app, and a per-row lookup there is how a sidebar
 * becomes slow at a few hundred sessions.
 *
 * Sessions created before ownership existed are absent from the map rather
 * than present with an empty owner. "Nobody recorded this" and "owned by
 * nobody" are different facts and the caller has to be able to tell them
 * apart.
 */
func (s *Store) SessionOwners(ctx context.Context, serverID string) (map[string]string, error) {
	if serverID == "" {
		serverID = "local"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, created_by FROM session_metadata
		 WHERE server_id = ? AND created_by IS NOT NULL AND created_by != ''`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	owners := map[string]string{}
	for rows.Next() {
		var sessionID, owner string
		if err := rows.Scan(&sessionID, &owner); err != nil {
			return nil, err
		}
		owners[sessionID] = owner
	}
	return owners, rows.Err()
}

// SetUserWorkspace records where a person's own workspace lives.
func (s *Store) SetUserWorkspace(ctx context.Context, userID, path string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET workspace_path = ? WHERE id = ?`, path, userID)
	return err
}

// SetTeamWorkspace records where a team's workspace lives.
func (s *Store) SetTeamWorkspace(ctx context.Context, teamID, path string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE teams SET workspace_path = ?, updated_at = ? WHERE id = ?`,
		path, time.Now().UTC().Format(time.RFC3339), teamID)
	return err
}

/**
 * UnownedSessionCount reports how many sessions have no recorded creator.
 *
 * These predate ownership, or were started outside the Manager. Once sessions
 * are private they belong to nobody, which means nobody can open them, so this
 * is what `cmd/claim` shows before offering to assign them.
 */
func (s *Store) UnownedSessionCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM session_metadata WHERE created_by IS NULL OR created_by = ''`).Scan(&n)
	return n, err
}

// OwnedSessionCount reports how many sessions have a recorded creator.
func (s *Store) OwnedSessionCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM session_metadata WHERE created_by IS NOT NULL AND created_by != ''`).Scan(&n)
	return n, err
}

/**
 * ClaimSessions assigns sessions to an account, and returns how many changed.
 *
 * `includeOwned` reassigns rows that already have a creator, which is not the
 * ordinary case and is why it is a separate argument rather than a default:
 * taking someone's sessions away from them should require saying so.
 */
func (s *Store) ClaimSessions(ctx context.Context, userID string, includeOwned bool) (int, error) {
	if _, err := s.UserByID(ctx, userID); err != nil {
		return 0, err
	}
	query := `UPDATE session_metadata SET created_by = ? WHERE created_by IS NULL OR created_by = ''`
	if includeOwned {
		query = `UPDATE session_metadata SET created_by = ?`
	}
	result, err := s.db.ExecContext(ctx, query, userID)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	return int(n), err
}
