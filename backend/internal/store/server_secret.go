package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrNoServerSecret means nothing is stored under the key.
var ErrNoServerSecret = errors.New("no secret stored")

// ErrNotSealing: a secret is never written in plain text.
var ErrNotSealing = errors.New("no content key: secrets cannot be kept")

// ServerSecret reads a sealed secret.
func (s *Store) ServerSecret(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM server_secret WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoServerSecret
	}
	if err != nil {
		return "", err
	}
	// Only sealed values count: one that cannot be opened (another key) is gone.
	if !strings.HasPrefix(v, sealPrefix) {
		return "", ErrNoServerSecret
	}
	plain := open(v)
	if plain == "" {
		return "", ErrNoServerSecret
	}
	return plain, nil
}

// PutServerSecret seals and stores a secret. Refuses without a content key.
func (s *Store) PutServerSecret(ctx context.Context, key, value string) error {
	if !Sealing() {
		return ErrNotSealing
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO server_secret (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, seal(value), time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// DeleteServerSecret forgets a secret.
func (s *Store) DeleteServerSecret(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM server_secret WHERE key = ?`, key)
	return err
}
