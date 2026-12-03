package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

/**
 * The hub: who may use the hosted Manager as the place Macs get updates and their setup file from.
 *
 * A person who signs in and is not on the list is added as "requested", and an administrator decides. Nothing is granted by
 * signing in, only by an approval, so the list is the whole answer to "who has access". Every login, request, decision and pull
 * is written to hub_audit, which is append only: nothing here updates or deletes a row of it.
 */

// Hub member states.
const (
	HubApproved  = "approved"
	HubRequested = "requested"
	HubDenied    = "denied"
	HubRevoked   = "revoked"
)

// ErrHubNoAccess is returned for a token whose person or device is no longer allowed.
var ErrHubNoAccess = errors.New("no access to the hub")

// HubMember is one person on the list.
type HubMember struct {
	Email       string `json:"email"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	RequestedAt string `json:"requestedAt,omitempty"`
	DecidedBy   string `json:"decidedBy,omitempty"`
	DecidedAt   string `json:"decidedAt,omitempty"`
	LastLoginAt string `json:"lastLoginAt,omitempty"`
	Devices     int    `json:"devices"`
}

// HubDevice is a Mac that signed in.
type HubDevice struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	DeviceName string `json:"deviceName"`
	AppVersion string `json:"appVersion"`
	CreatedAt  string `json:"createdAt"`
	LastSeenAt string `json:"lastSeenAt,omitempty"`
	Revoked    bool   `json:"revoked"`
}

// HubAuditEntry is one line of who did what.
type HubAuditEntry struct {
	ID       int64  `json:"id"`
	At       string `json:"at"`
	Email    string `json:"email"`
	Event    string `json:"event"`
	DeviceID string `json:"deviceId,omitempty"`
	IP       string `json:"ip,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// HubAudit appends a line. Never fails the caller (a log that breaks what it logs is worse than a gap).
func (s *Store) HubAudit(ctx context.Context, e HubAuditEntry) {
	if e.At == "" {
		e.At = nowRFC()
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO hub_audit (at, email, event, device_id, ip, detail) VALUES (?, ?, ?, ?, ?, ?)`,
		e.At, NormalizeEmail(e.Email), e.Event, e.DeviceID, truncateText(e.IP, 80), truncateText(e.Detail, 500))
}

// HubAuditLog lists the newest lines first. email narrows it to one person ("" for everyone).
func (s *Store) HubAuditLog(ctx context.Context, email string, limit int) ([]HubAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q, args := `SELECT id, at, email, event, device_id, ip, detail FROM hub_audit`, []any{}
	if e := NormalizeEmail(email); e != "" {
		q += ` WHERE email = ?`
		args = append(args, e)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HubAuditEntry{}
	for rows.Next() {
		var e HubAuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Email, &e.Event, &e.DeviceID, &e.IP, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// HubSignIn records that this verified person signed in and says where they stand. A person not on the list is added as
// "requested" (so the administrator sees them) and nothing else changes for them. A denied or revoked person stays so: asking
// again does not reopen it, an administrator has to.
func (s *Store) HubSignIn(ctx context.Context, email, name string) (string, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return "", errors.New("no email address")
	}
	name = strings.TrimSpace(name)
	now := nowRFC()
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM hub_members WHERE email = ?`, email).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO hub_members (email, name, status, requested_at, last_login_at) VALUES (?, ?, ?, ?, ?)`,
			email, name, HubRequested, now, now); err != nil {
			return "", err
		}
		return HubRequested, nil
	}
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_members SET last_login_at = ?, name = CASE WHEN ? <> '' THEN ? ELSE name END WHERE email = ?`,
		now, name, name, email); err != nil {
		return "", err
	}
	return status, nil
}

// HubDecide approves, denies or revokes a person. Revoking also ends every Mac they signed in on.
func (s *Store) HubDecide(ctx context.Context, email, status, by string) error {
	email = NormalizeEmail(email)
	switch status {
	case HubApproved, HubDenied, HubRevoked:
	default:
		return errors.New("unknown decision")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE hub_members SET status = ?, decided_by = ?, decided_at = ? WHERE email = ?`, status, by, nowRFC(), email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	if status != HubApproved {
		if _, err := s.db.ExecContext(ctx, `UPDATE hub_devices SET revoked = 1 WHERE email = ?`, email); err != nil {
			return err
		}
	}
	return nil
}

// HubAddMember lets an administrator approve someone ahead of their first sign-in.
func (s *Store) HubAddMember(ctx context.Context, email, by string) error {
	email = NormalizeEmail(email)
	if err := ValidateEmail(email); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO hub_members (email, status, decided_by, decided_at) VALUES (?, 'approved', ?, ?)
		ON CONFLICT(email) DO UPDATE SET status = 'approved', decided_by = excluded.decided_by, decided_at = excluded.decided_at`, email, by, nowRFC())
	return err
}

// HubMembers lists everyone, requests first.
func (s *Store) HubMembers(ctx context.Context) ([]HubMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.email, m.name, m.status, m.requested_at, m.decided_by, m.decided_at, m.last_login_at,
		(SELECT COUNT(1) FROM hub_devices d WHERE d.email = m.email AND d.revoked = 0)
		FROM hub_members m ORDER BY CASE m.status WHEN 'requested' THEN 0 WHEN 'approved' THEN 1 ELSE 2 END, m.email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HubMember{}
	for rows.Next() {
		var m HubMember
		if err := rows.Scan(&m.Email, &m.Name, &m.Status, &m.RequestedAt, &m.DecidedBy, &m.DecidedAt, &m.LastLoginAt, &m.Devices); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// HubNewDevice gives an approved person's Mac a token (shown once, kept as a hash).
func (s *Store) HubNewDevice(ctx context.Context, email, deviceName, appVersion string) (HubDevice, string, error) {
	email = NormalizeEmail(email)
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM hub_members WHERE email = ?`, email).Scan(&status); err != nil || status != HubApproved {
		return HubDevice{}, "", ErrHubNoAccess
	}
	token, err := NewToken()
	if err != nil {
		return HubDevice{}, "", err
	}
	d := HubDevice{ID: newID("hd"), Email: email, DeviceName: truncateText(strings.TrimSpace(deviceName), 80), AppVersion: truncateText(appVersion, 30), CreatedAt: nowRFC()}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO hub_devices (id, email, device_name, app_version, token_hash, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Email, d.DeviceName, d.AppVersion, hashToken(token), d.CreatedAt, d.CreatedAt); err != nil {
		return HubDevice{}, "", err
	}
	return d, token, nil
}

// HubDeviceByToken finds the Mac a token belongs to, and refuses it when the device was ended or the person is no longer approved.
func (s *Store) HubDeviceByToken(ctx context.Context, token string) (HubDevice, error) {
	if strings.TrimSpace(token) == "" {
		return HubDevice{}, ErrHubNoAccess
	}
	var d HubDevice
	var revoked int
	var status sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT d.id, d.email, d.device_name, d.app_version, d.created_at, d.last_seen_at, d.revoked, m.status
		FROM hub_devices d LEFT JOIN hub_members m ON m.email = d.email WHERE d.token_hash = ?`, hashToken(token)).
		Scan(&d.ID, &d.Email, &d.DeviceName, &d.AppVersion, &d.CreatedAt, &d.LastSeenAt, &revoked, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return HubDevice{}, ErrHubNoAccess
	}
	if err != nil {
		return HubDevice{}, err
	}
	d.Revoked = revoked != 0
	if d.Revoked || status.String != HubApproved {
		return HubDevice{}, ErrHubNoAccess
	}
	return d, nil
}

// HubTouchDevice notes a pull (the time, and the app version it runs).
func (s *Store) HubTouchDevice(ctx context.Context, id, appVersion string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE hub_devices SET last_seen_at = ?, app_version = CASE WHEN ? <> '' THEN ? ELSE app_version END WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339Nano), appVersion, appVersion, id)
}

// HubDevices lists the Macs signed in, newest first.
func (s *Store) HubDevices(ctx context.Context) ([]HubDevice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, device_name, app_version, created_at, last_seen_at, revoked FROM hub_devices ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HubDevice{}
	for rows.Next() {
		var d HubDevice
		var r int
		if err := rows.Scan(&d.ID, &d.Email, &d.DeviceName, &d.AppVersion, &d.CreatedAt, &d.LastSeenAt, &r); err != nil {
			return nil, err
		}
		d.Revoked = r != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// HubRevokeDevice ends one Mac.
func (s *Store) HubRevokeDevice(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE hub_devices SET revoked = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// HubSetConfig keeps the setup file the hub serves (sealed).
func (s *Store) HubSetConfig(ctx context.Context, name, body, by string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO hub_config (name, body, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET body = excluded.body, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		name, seal(body), by, nowRFC())
	return err
}

// HubConfig reads it back, with who last changed it and when. ok is false when none has been set.
func (s *Store) HubConfig(ctx context.Context, name string) (body, by, at string, ok bool, err error) {
	var stored string
	err = s.db.QueryRowContext(ctx, `SELECT body, updated_by, updated_at FROM hub_config WHERE name = ?`, name).Scan(&stored, &by, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return open(stored), by, at, true, nil
}
