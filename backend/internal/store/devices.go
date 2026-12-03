package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// Device is a phone paired with this Mac (mobile app).
type Device struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt,omitempty"`
}

// ErrNoDevice: the token is not a paired device's.
var ErrNoDevice = errors.New("no such device")

// AddDevice pairs a device and returns its token, shown once (kept only as a hash).
func (s *Store) AddDevice(ctx context.Context, name string) (*Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Phone"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, "", err
	}
	token := "dev_" + base64.RawURLEncoding.EncodeToString(b)
	d := &Device{ID: newID("dev"), Name: name, CreatedAt: time.Now().UTC()}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO devices (id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		d.ID, d.Name, hashToken(token), d.CreatedAt.Format(time.RFC3339)); err != nil {
		return nil, "", err
	}
	return d, token, nil
}

// DeviceByToken finds the paired device a token belongs to, and notes it was seen.
func (s *Store) DeviceByToken(ctx context.Context, token string) (*Device, error) {
	if !strings.HasPrefix(token, "dev_") {
		return nil, ErrNoDevice
	}
	var d Device
	var created, seen string
	err := s.db.QueryRowContext(ctx, `SELECT id, name, created_at, last_seen_at FROM devices WHERE token_hash = ?`, hashToken(token)).
		Scan(&d.ID, &d.Name, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDevice
	}
	if err != nil {
		return nil, err
	}
	d.CreatedAt, _ = time.Parse(time.RFC3339, created)
	d.LastSeenAt, _ = time.Parse(time.RFC3339, seen)
	if time.Since(d.LastSeenAt) > time.Minute {
		_, _ = s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), d.ID)
	}
	return &d, nil
}

// Devices lists the paired devices, newest first.
func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at, last_seen_at FROM devices ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		var d Device
		var created, seen string
		if err := rows.Scan(&d.ID, &d.Name, &created, &seen); err != nil {
			return nil, err
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339, created)
		d.LastSeenAt, _ = time.Parse(time.RFC3339, seen)
		out = append(out, d)
	}
	return out, rows.Err()
}

// RemoveDevice unpairs a device: its token stops working at once.
func (s *Store) RemoveDevice(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id)
	return err
}
