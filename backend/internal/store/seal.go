package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

/**
 * Content encrypted at rest (Inbox v2, Phase A1; privacy rule P3).
 *
 * Message bodies, subjects, previews, summaries, triage notes and held sends
 * are sealed with AES-256-GCM before they reach the database, with a key kept
 * in the macOS keychain. A copy of manager.db on its own (a backup, a stolen
 * disk image, another app reading it) shows senders, ids and times but not
 * what anyone wrote.
 *
 * Column-level, not whole-file: the pure-Go SQLite driver has no page
 * encryption, and the columns that hold content are exactly the ones nothing
 * queries by value, so sealing them costs no lookups.
 *
 * Sealed values start with "enc1:". Anything else is read as it is, which is
 * what lets an existing database be migrated in place, a row at a time.
 */

const sealPrefix = "enc1:"

var (
	sealMu   sync.RWMutex
	sealAEAD cipher.AEAD
	sealKey  []byte
)

// SetContentKey turns sealing on with a 32-byte key. Nil turns it off
// (tests, the shared server, which keeps no mail).
func SetContentKey(key []byte) error {
	sealMu.Lock()
	defer sealMu.Unlock()
	if key == nil {
		sealAEAD = nil
		sealKey = nil
		return nil
	}
	if len(key) != 32 {
		return errors.New("content key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	sealAEAD = aead
	sealKey = append([]byte(nil), key...)
	return nil
}

// blindIndex is a value that can be looked up but not read: the same input always gives the same
// output (unlike seal, which is random each time), and without the content key the output says
// nothing about the input. It is for keys that must be found by equality, such as an email address.
// With sealing off (tests, the shared server) it is the plain value, as with everything else.
func blindIndex(plain string) string {
	sealMu.RLock()
	key := sealKey
	sealMu.RUnlock()
	if key == nil || plain == "" {
		return plain
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("blind-index-v1|"))
	m.Write([]byte(plain))
	return "bi1:" + hex.EncodeToString(m.Sum(nil)[:16])
}

// NewContentKey makes a fresh random key.
func NewContentKey() ([]byte, error) {
	k := make([]byte, 32)
	_, err := rand.Read(k)
	return k, err
}

// Sealing reports whether content is being encrypted.
func Sealing() bool {
	sealMu.RLock()
	defer sealMu.RUnlock()
	return sealAEAD != nil
}

// seal encrypts a value for storage. Empty stays empty (no point hiding it).
func seal(plain string) string {
	sealMu.RLock()
	aead := sealAEAD
	sealMu.RUnlock()
	if aead == nil || plain == "" || strings.HasPrefix(plain, sealPrefix) {
		return plain
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return plain
	}
	out := aead.Seal(nonce, nonce, []byte(plain), nil)
	return sealPrefix + base64.RawStdEncoding.EncodeToString(out)
}

// open decrypts a stored value; a plain one is returned as it is. A value
// that cannot be opened (wrong key) reads as empty rather than as ciphertext.
func open(stored string) string {
	if !strings.HasPrefix(stored, sealPrefix) {
		return stored
	}
	sealMu.RLock()
	aead := sealAEAD
	sealMu.RUnlock()
	if aead == nil {
		return ""
	}
	raw, err := base64.RawStdEncoding.DecodeString(stored[len(sealPrefix):])
	if err != nil || len(raw) < aead.NonceSize() {
		return ""
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// SealExisting encrypts content written before sealing was on, in place,
// in one transaction per table. Safe to run again: sealed values are left
// alone. Returns how many values it sealed.
func (s *Store) SealExisting(ctx context.Context) (int, error) {
	if !Sealing() {
		return 0, nil
	}
	targets := []struct {
		table, key string
		cols       []string
	}{
		{"inbox_items", "id", []string{"title", "summary", "full_content"}},
		{"inbox_summaries", "item_id", []string{"text"}},
		{"inbox_triage", "item_id", []string{"ask", "reason", "correction"}},
		{"inbox_activity", "id", []string{"subject", "note"}},
		{"mcp_approvals", "id", []string{"args", "summary", "result"}},
	}
	total := 0
	for _, t := range targets {
		n, err := s.sealTable(ctx, t.table, t.key, t.cols)
		total += n
		if err != nil {
			return total, fmt.Errorf("sealing %s: %w", t.table, err)
		}
	}
	return total, nil
}

func (s *Store) sealTable(ctx context.Context, table, key string, cols []string) (int, error) {
	var conds []string
	for _, c := range cols {
		conds = append(conds, fmt.Sprintf("(%s <> '' AND %s NOT LIKE '%s%%')", c, c, sealPrefix))
	}
	q := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s", key, strings.Join(cols, ", "), table, strings.Join(conds, " OR "))
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return 0, err
	}
	type row struct {
		key  any
		vals []string
	}
	var todo []row
	for rows.Next() {
		var k any
		vals := make([]string, len(cols))
		dest := []any{&k}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, row{k, vals})
	}
	rows.Close()
	if len(todo) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var sets []string
	for _, c := range cols {
		sets = append(sets, c+" = ?")
	}
	upd := fmt.Sprintf("UPDATE %s SET %s WHERE %s = ?", table, strings.Join(sets, ", "), key)
	n := 0
	for _, r := range todo {
		args := make([]any, 0, len(cols)+1)
		for _, v := range r.vals {
			args = append(args, seal(v))
			if v != "" && !strings.HasPrefix(v, sealPrefix) {
				n++
			}
		}
		args = append(args, r.key)
		if _, err := tx.ExecContext(ctx, upd, args...); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit()
}
