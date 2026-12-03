// Package authdb is the Postgres record of who may sign in and of every sign-in attempt.
package authdb

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const opTimeout = 5 * time.Second

// ErrUnavailable wraps every database failure, so callers can fail closed on one error.
var ErrUnavailable = errors.New("sign-in database unavailable")

type SignInEvent struct {
	GoogleSub string
	Email     string
	Name      string
	OK        bool
	Reason    string
	IP        string
}

type conn interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type DB struct {
	conn  conn
	pool  *pgxpool.Pool
	seed  []string
	mu    sync.Mutex
	ready bool
}

// Open builds a lazy pool; nothing connects until Init or the first query, so a
// database that is down at startup leaves the rest of the server running.
func Open(dsn string, seed []string) (*DB, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// Not wrapped: the parse error can quote the DSN, which carries the password.
		return nil, errors.New("SWITCHBOARD_DATABASE_URL is not a valid Postgres connection string")
	}
	config.ConnConfig.ConnectTimeout = opTimeout
	config.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return &DB{conn: pool, pool: pool, seed: ParseEmailList(strings.Join(seed, ","))}, nil
}

func newWithConn(c conn, seed []string) *DB {
	return &DB{conn: c, seed: ParseEmailList(strings.Join(seed, ","))}
}

func (d *DB) Close() {
	if d.pool != nil {
		d.pool.Close()
	}
}

// Init applies the migrations and seeds the allowlist. Retried on every call until it succeeds once.
func (d *DB) Init(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return d.ensure(ctx)
}

func (d *DB) ensure(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ready {
		return nil
	}
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := migrationFiles.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := d.conn.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("%w: migration %s: %v", ErrUnavailable, name, err)
		}
	}
	for _, email := range d.seed {
		if _, err := d.conn.Exec(ctx,
			`INSERT INTO allowed_emails (email) VALUES ($1) ON CONFLICT (email) DO NOTHING`, email); err != nil {
			return fmt.Errorf("%w: seeding allowlist: %v", ErrUnavailable, err)
		}
	}
	d.ready = true
	return nil
}

func (d *DB) IsAllowed(ctx context.Context, email string) (bool, error) {
	address := normalizeEmail(email)
	if address == "" {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if err := d.ensure(ctx); err != nil {
		return false, err
	}
	var allowed bool
	if err := d.conn.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM allowed_emails WHERE email = $1)`, address).Scan(&allowed); err != nil {
		return false, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return allowed, nil
}

const recordRefusal = `INSERT INTO sign_in_events (google_sub, email, ok, reason, ip) VALUES ($1, $2, $3, $4, $5)`

const recordSuccess = `WITH event AS (
	INSERT INTO sign_in_events (google_sub, email, ok, reason, ip) VALUES ($1, $2, true, $4, $5)
)
INSERT INTO accounts (google_sub, email, name, first_seen, last_seen, sign_ins)
VALUES ($1, $2, $3, now(), now(), 1)
ON CONFLICT (google_sub) DO UPDATE
SET email = EXCLUDED.email, name = EXCLUDED.name, last_seen = now(), sign_ins = accounts.sign_ins + 1`

// RecordSignIn stores one attempt; a successful one also upserts the account in the same statement.
func (d *DB) RecordSignIn(ctx context.Context, event SignInEvent) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if err := d.ensure(ctx); err != nil {
		return err
	}
	sub := clip(event.GoogleSub, 255)
	email := clip(normalizeEmail(event.Email), 320)
	reason := clip(event.Reason, 500)
	ip := clip(event.IP, 64)
	var err error
	if event.OK && sub != "" {
		_, err = d.conn.Exec(ctx, recordSuccess, sub, email, clip(event.Name, 200), reason, ip)
	} else {
		_, err = d.conn.Exec(ctx, recordRefusal, sub, email, event.OK, reason, ip)
	}
	if err != nil {
		return fmt.Errorf("%w: recording sign-in: %v", ErrUnavailable, err)
	}
	return nil
}

// ParseEmailList reads a comma-separated list into trimmed, lowercased, de-duplicated addresses.
func ParseEmailList(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		address := normalizeEmail(part)
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		out = append(out, address)
	}
	return out
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func clip(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}
