package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// User is a Manager account. The Manager is multi-user from the start so that
// privileged endpoints are never designed as permanently unauthenticated, which
// is what would make remote operation unsafe to enable later.
type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Email is empty for accounts created before password sign-in existed.
	Email      string     `json:"email,omitempty"`
	Role       string     `json:"role"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
	// ViaPhone marks the person at the Mac when the request really came from a paired phone (directly or through
	// the relay). Never stored and never sent: it only narrows what that request may reach (see workspaceFor).
	ViaPhone bool `json:"-"`
}

/**
 * Roles.
 *
 * Three, and the middle one is new. What each is for:
 *
 *   Admin      the instance: accounts, teams, server settings. And, in time,
 *              the audit trail and the server logs.
 *   Developer  the everyday engineer. Creates sessions, clones repositories,
 *              writes files.
 *   Operator   reads. Opens existing sessions in projects assigned to them and
 *              can follow along; cannot create sessions or change files.
 *
 * `operator` is a reused word with a changed meaning, which is the dangerous
 * kind of change: it previously granted write access, and every account
 * carrying that string was granted it deliberately. Silently redefining the
 * word would demote those people without anyone deciding to. Migration 9
 * therefore rewrites existing `operator` rows to `developer`, which is what
 * they were actually given, and the read-only meaning applies only to accounts
 * assigned the role after that point.
 *
 * `viewer` is kept as an alias of Operator rather than deleted. Rows may
 * already carry it, and an unknown role resolves to no permissions at all,
 * which would lock those accounts out with a confusing "your role does not
 * allow this" on every screen.
 */
const (
	/**
	 * RoleSuperAdmin owns the instance.
	 *
	 * Two privileges are its alone, and both are deliberate separations from
	 * ordinary administration:
	 *
	 *   VIEW_ALL_SESSIONS, because sessions are private to whoever made them.
	 *   Managing accounts does not require reading colleagues' transcripts, so
	 *   an admin who can add people cannot also read their work.
	 *
	 *   MANAGE_SERVER, because those routes install software with `npm install
	 *   -g` and write provider API keys. Anyone holding them can run arbitrary
	 *   code as the service user and spend the company's model quota, which is
	 *   the strongest privilege in the product and should be held by one
	 *   person on purpose.
	 */
	RoleSuperAdmin = "super_admin"
	RoleAdmin      = "admin"
	RoleDeveloper  = "developer"
	RoleOperator   = "operator"

	// RoleViewer is the old name for what Operator now means. Retained so
	// existing rows keep working; not offered for new assignments.
	RoleViewer = "viewer"
)

// Permissions, checked at the API boundary.
const (
	PermReadServer     = "READ_SERVER"
	PermReadSession    = "READ_SESSION"
	PermSendMessage    = "SEND_MESSAGE"
	PermInterrupt      = "INTERRUPT_SESSION"
	PermManageServer   = "MANAGE_SERVER"
	PermManageProject  = "MANAGE_PROJECT"
	PermManageMetadata = "MANAGE_METADATA"
	PermManageSettings = "MANAGE_SETTINGS"
	PermManageUsers    = "MANAGE_USERS"
	PermArchiveSession = "ARCHIVE_SESSION"
	/**
	 * PermViewAllSessions sees other people's sessions.
	 *
	 * Sessions belong to whoever created them. Without this permission a
	 * request for someone else's session is answered as though it does not
	 * exist, which is the point: an id in a pasted link must not be a way in.
	 */
	PermViewAllSessions = "VIEW_ALL_SESSIONS"
)

var rolePermissions = map[string]map[string]bool{
	// Everything, including the two privileges no other role holds.
	RoleSuperAdmin: {
		PermReadServer: true, PermReadSession: true, PermSendMessage: true,
		PermInterrupt: true, PermManageServer: true, PermManageProject: true,
		PermManageMetadata: true, PermManageSettings: true, PermManageUsers: true,
		PermArchiveSession: true, PermViewAllSessions: true,
	},

	/**
	 * Administration of people, not of the machine or of other people's work.
	 *
	 * No MANAGE_SERVER: installing a runtime runs `npm install -g` as the
	 * service user, and the provider routes write API keys. No
	 * VIEW_ALL_SESSIONS: adding someone to a team is not a reason to read
	 * their transcripts.
	 */
	RoleAdmin: {
		PermReadServer: true, PermReadSession: true, PermSendMessage: true,
		PermInterrupt: true, PermManageProject: true,
		PermManageMetadata: true, PermManageSettings: true, PermManageUsers: true,
		PermArchiveSession: true,
	},
	/**
	 * The everyday engineer. Everything an admin has except the instance
	 * itself: no accounts, no teams, no server settings.
	 */
	RoleDeveloper: {
		PermReadServer: true, PermReadSession: true, PermSendMessage: true,
		PermInterrupt: true, PermManageProject: true, PermManageMetadata: true,
		PermArchiveSession: true,
	},

	/**
	 * Read-only.
	 *
	 * No SEND_MESSAGE, which is the permission that matters: a message to an
	 * agent is how files get written, so granting it would make "read-only" a
	 * label rather than a rule. INTERRUPT is granted deliberately, because
	 * stopping a runaway agent is a safety action rather than an edit, and
	 * someone watching a session is exactly who notices.
	 *
	 * This is enforced at the API and is not yet a filesystem boundary: every
	 * agent still runs as one unix user. ADR 011 covers what makes it real.
	 */
	RoleOperator: {
		PermReadServer: true, PermReadSession: true, PermInterrupt: true,
	},

	// The old name for Operator. Same grants, so a stored `viewer` keeps
	// working rather than resolving to nothing.
	RoleViewer: {
		PermReadServer: true, PermReadSession: true, PermInterrupt: true,
	},
}

// Can reports whether a role grants a permission.
func Can(role, permission string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[permission]
}

// ErrUserNotFound means no user matched.
var ErrUserNotFound = errors.New("user not found")

/*
 * ErrLastAdmin is returned rather than silently allowing the delete.
 *
 * An install with no administrators cannot be repaired from inside the
 * product: managing users needs MANAGE_USERS, only admins hold it, and making
 * a new admin needs it too. So this is refused at the point of the change
 * instead of being something to discover afterwards.
 */
var ErrLastAdmin = errors.New("cannot remove the last administrator")

/*
 * SetUserRole changes one account's role.
 *
 * The same atomic shape as DeleteUser, and for the same reason: demoting the
 * last administrator empties the role exactly as removing them would, and an
 * install with no administrators cannot be repaired from inside the product.
 * Two admins demoting each other at the same moment would otherwise both read
 * "one other remains" and both succeed.
 *
 * A no-op change is allowed through rather than special-cased. Setting someone
 * to the role they already hold is not an error, and treating it as one would
 * make an idempotent retry fail.
 */
func (s *Store) SetUserRole(ctx context.Context, id, role string) error {
	if _, ok := rolePermissions[role]; !ok {
		return ErrUnknownRole
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var current string
	if err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, id).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}

	// Leaving a privileged role is the risky direction; entering one is not.
	// Checked only when the role actually changes, so re-setting an admin to
	// admin is not mistaken for a demotion.
	if current != role && (current == RoleAdmin || current == RoleSuperAdmin) {
		var remaining int
		if err := tx.QueryRowContext(
			ctx, `SELECT COUNT(1) FROM users WHERE role = ?`, current,
		).Scan(&remaining); err != nil {
			return err
		}
		if remaining <= 1 {
			return ErrLastAdmin
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, id); err != nil {
		return err
	}
	return tx.Commit()
}

/*
 * ErrUnknownRole is returned rather than storing whatever was sent.
 *
 * A role with no entry in rolePermissions grants nothing at all, because Can()
 * fails closed on an unknown name. Writing one would lock the account out of
 * everything while looking like a successful change.
 */
var ErrUnknownRole = errors.New("unknown role")

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return prefix + "_" + fmt.Sprint(time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// NewToken mints a URL-safe bearer token. Only its hash is stored, so a database
// leak does not hand over working credentials.
func NewToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// CreateUser adds a user and returns the account with its plaintext token. The
// token is shown once and never recoverable afterwards.
func (s *Store) CreateUser(ctx context.Context, name, role string) (*User, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", errors.New("user name is required")
	}
	if _, ok := rolePermissions[role]; !ok {
		return nil, "", fmt.Errorf("unknown role %q", role)
	}

	token, err := NewToken()
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()
	u := &User{ID: newID("usr"), Name: name, Role: role, CreatedAt: now}

	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, name, token_hash, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		u.ID, u.Name, hashToken(token), u.Role, now.Format(time.RFC3339)); err != nil {
		return nil, "", err
	}
	return u, token, nil
}

// UserByToken authenticates a bearer token in constant time with respect to the
// stored hash.
func (s *Store) UserByToken(ctx context.Context, token string) (*User, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrUserNotFound
	}
	want := hashToken(token)

	u := &User{}
	var created string
	var lastSeen, email sql.NullString
	var storedHash string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, email, role, token_hash, created_at, last_seen_at FROM users WHERE token_hash = ?`, want,
	).Scan(&u.ID, &u.Name, &email, &u.Role, &storedHash, &created, &lastSeen)
	if err == sql.ErrNoRows {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(want)) != 1 {
		return nil, ErrUserNotFound
	}
	if email.Valid {
		u.Email = email.String
	}
	if t, perr := time.Parse(time.RFC3339, created); perr == nil {
		u.CreatedAt = t
	}
	if lastSeen.Valid {
		if t, perr := time.Parse(time.RFC3339, lastSeen.String); perr == nil {
			u.LastSeenAt = &t
		}
	}
	return u, nil
}

// TouchUser records activity. Failure is not fatal to a request.
func (s *Store) TouchUser(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_seen_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)
	return err
}

// RotateToken issues a new token for an existing account and returns it once.
//
// A token is stored only as a hash, so a lost one cannot be recovered. Without
// this the only remedy was deleting the database, which also throws away every
// group, display name, and tag the user has built up. Replacing the token keeps
// all of that and invalidates exactly one thing.
//
// Matched by name because that is what a person actually knows about their own
// account; the id is an internal detail.
func (s *Store) RotateToken(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("account name is required")
	}

	token, err := NewToken()
	if err != nil {
		return "", err
	}
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET token_hash = ? WHERE name = ?`, hashToken(token), name)
	if err != nil {
		return "", err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if affected == 0 {
		return "", ErrUserNotFound
	}
	return token, nil
}

// Users lists accounts. Token hashes are never returned.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, email, role, created_at, last_seen_at FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []User{}
	for rows.Next() {
		var u User
		var created string
		var lastSeen, email sql.NullString
		if err := rows.Scan(&u.ID, &u.Name, &email, &u.Role, &created, &lastSeen); err != nil {
			return nil, err
		}
		if email.Valid {
			u.Email = email.String
		}
		if t, perr := time.Parse(time.RFC3339, created); perr == nil {
			u.CreatedAt = t
		}
		if lastSeen.Valid {
			if t, perr := time.Parse(time.RFC3339, lastSeen.String); perr == nil {
				u.LastSeenAt = &t
			}
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserCount reports how many accounts exist, so first launch can bootstrap one.
func (s *Store) UserCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&count)
	return count, err
}

/*
 * DeleteUser removes an account, unless it is the last administrator.
 *
 * The API already refuses to let anyone delete their own account, which covers
 * the obvious mistake. It does not cover this one: two administrators can
 * remove each other down to one, and that one can then be removed by any other
 * administrator who exists — or, on an install that has only ever had one,
 * cannot be removed at all but also cannot be replaced. An install with zero
 * administrators has no way back: managing users needs MANAGE_USERS, only
 * admins hold it, and creating an admin needs it too.
 *
 * Enforced here rather than in the handler because it is a fact about the
 * data, not about one route, and because the check and the delete have to be
 * one atomic act: two administrators removing each other at the same moment
 * would otherwise both see "one other admin remains" and both succeed.
 */
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var role string
	if err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, id).Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}

	/**
	 * The last holder of a role that can restore the others cannot be removed.
	 *
	 * Checked per role rather than "any administrator", because the two are
	 * not interchangeable any more. A super administrator is the only account
	 * that can see unowned sessions and manage runtimes and provider keys, so
	 * an install with none of them has lost those abilities with no way back:
	 * granting the role needs MANAGE_USERS, and an ordinary admin holding that
	 * cannot grant a privilege they do not have.
	 *
	 * Refused here rather than left to be discovered, which is the same
	 * reasoning as the original guard on administrators.
	 */
	if role == RoleAdmin || role == RoleSuperAdmin {
		var remaining int
		if err := tx.QueryRowContext(
			ctx, `SELECT COUNT(1) FROM users WHERE role = ?`, role,
		).Scan(&remaining); err != nil {
			return err
		}
		if remaining <= 1 {
			return ErrLastAdmin
		}
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return ErrUserNotFound
	}
	return tx.Commit()
}
