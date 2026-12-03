package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

/**
 * Accounts that belong to a federated identity.
 *
 * Sign-in is Google, through the company's Cognito pool, and nothing else.
 * This file is what turns a verified identity into an account and a bearer
 * token; every authenticated endpoint, the WebSocket and the existing
 * permission checks keep working unchanged, because what they receive is the
 * same token they always did.
 *
 * The identity is the subject, never the address. An email can be reassigned
 * to a new hire after someone leaves, and an account matched on address alone
 * would hand that newcomer the previous holder's sessions and history. `sub`
 * is stable for the life of the identity, which is exactly the promise needed
 * here.
 */

// ErrNotAuthorized is returned when an identity is real but not permitted.
var ErrNotAuthorized = errors.New("that account is not authorized for this Manager")

/**
 * UpsertSSOUser finds or creates the account for a verified identity, and
 * returns a fresh bearer token for it.
 *
 * Three cases, in order:
 *
 *   known subject     the ordinary sign-in. Name and email are refreshed from
 *                     the provider, which is now the source of truth for both.
 *   known email       an account that predates SSO, or one seeded by an
 *                     administrator. It is claimed by this subject, so the
 *                     person keeps their sessions and role instead of starting
 *                     again as a stranger.
 *   neither           a colleague signing in for the first time.
 *
 * The role for a brand-new account is the caller's to decide: the first person
 * into an empty Manager owns it, everyone after that gets what the deployment
 * chose. That policy is not this function's business, so it is a parameter.
 */
func (s *Store) UpsertSSOUser(ctx context.Context, subject, email, name, role string) (*User, string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return nil, "", errors.New("the identity provider returned no subject")
	}
	address := NormalizeEmail(email)
	if address == "" {
		return nil, "", errors.New("the identity provider returned no email address")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		// A display name is cosmetic; the address is not. Falling back to the
		// local part beats an account labelled with an empty string.
		if at := strings.IndexByte(address, '@'); at > 0 {
			name = address[:at]
		} else {
			name = address
		}
	}
	if _, ok := rolePermissions[role]; !ok {
		return nil, "", errors.New("unknown role")
	}

	token, err := NewToken()
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		id        string
		existing  string
		roleFound string
	)
	err = tx.QueryRowContext(ctx,
		`SELECT id, COALESCE(email, ''), role FROM users WHERE sso_subject = ?`, subject).
		Scan(&id, &existing, &roleFound)

	switch {
	case err == nil:
		// Known identity. The provider is the source of truth for the display
		// name and the address, so both are refreshed rather than left to
		// drift after someone changes their name at work.
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET name = ?, email = ?, token_hash = ?, last_seen_at = ? WHERE id = ?`,
			name, address, hashToken(token), now.Format(time.RFC3339), id); err != nil {
			return nil, "", err
		}

	case errors.Is(err, sql.ErrNoRows):
		// No account for this subject. Is there one for the address, from
		// before SSO or seeded by an administrator?
		err = tx.QueryRowContext(ctx,
			`SELECT id, role FROM users WHERE email = ? AND sso_subject IS NULL`, address).
			Scan(&id, &roleFound)
		switch {
		case err == nil:
			// Claim it. The role already on the account wins: an administrator
			// who was granted rights before SSO existed must not be quietly
			// demoted by signing in.
			if _, err := tx.ExecContext(ctx,
				`UPDATE users SET sso_subject = ?, name = ?, token_hash = ?, last_seen_at = ? WHERE id = ?`,
				subject, name, hashToken(token), now.Format(time.RFC3339), id); err != nil {
				return nil, "", err
			}
		case errors.Is(err, sql.ErrNoRows):
			id = newID("usr")
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO users (id, name, email, sso_subject, token_hash, role, created_at, last_seen_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				id, name, address, subject, hashToken(token), role,
				now.Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
				return nil, "", err
			}
			roleFound = role
		default:
			return nil, "", err
		}

	default:
		return nil, "", err
	}

	if err := tx.Commit(); err != nil {
		return nil, "", err
	}

	user, err := s.UserByID(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return user, token, nil
}

// UserByID reads one account.
func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	var (
		u         User
		email     sql.NullString
		lastSeen  sql.NullString
		createdAt string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, COALESCE(email, ''), role, created_at, last_seen_at FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Name, &email, &u.Role, &createdAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Email = email.String
	if t, err := time.Parse(time.RFC3339, createdAt); err == nil {
		u.CreatedAt = t
	}
	if lastSeen.Valid {
		if t, err := time.Parse(time.RFC3339, lastSeen.String); err == nil {
			u.LastSeenAt = &t
		}
	}
	return &u, nil
}

/**
 * SetUserEmail attaches an address to an account that has none.
 *
 * The reason this exists: an administrator can create an account and give it a
 * role before its owner has ever signed in, so that when they do, they land in
 * it rather than arriving as a stranger with default rights. UpsertSSOUser
 * claims such an account by address.
 *
 * Refuses to move an address already attached to a federated identity. Doing so
 * would mean the next sign-in by that identity claims a different account,
 * which is an account takeover performed through an admin screen.
 */
func (s *Store) SetUserEmail(ctx context.Context, userID, email string) error {
	address := NormalizeEmail(email)
	if err := ValidateEmail(address); err != nil {
		return err
	}

	var subject sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT sso_subject FROM users WHERE id = ?`, userID).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	if subject.Valid && subject.String != "" {
		return errors.New("this account's address is managed by the identity provider")
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE users SET email = ? WHERE id = ?`, address, userID); err != nil {
		return err
	}
	return nil
}
