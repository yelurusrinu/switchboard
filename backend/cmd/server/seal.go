package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

const contentKeyName = "store:content-key"

// enableContentSealing loads (or makes) the content key from the keychain
// and seals anything still in plain text. A keychain that cannot keep the
// key leaves sealing off rather than encrypting with a key that would be lost.
func enableContentSealing(ctx context.Context, db *store.Store, log *slog.Logger) error {
	sec := inbox.NewSecrets()
	if !sec.Durable() {
		return errors.New("no keychain to keep the key in")
	}
	var key []byte
	if raw, err := sec.Get(contentKeyName); err == nil {
		key, err = base64.StdEncoding.DecodeString(raw)
		if err != nil || len(key) != 32 {
			return errors.New("the content key in the keychain is damaged; not touching the data")
		}
	} else {
		k, err := store.NewContentKey()
		if err != nil {
			return err
		}
		if err := sec.Set(contentKeyName, base64.StdEncoding.EncodeToString(k)); err != nil {
			return err
		}
		// Read back: only seal with a key the keychain really holds.
		raw, err := sec.Get(contentKeyName)
		if err != nil || raw != base64.StdEncoding.EncodeToString(k) {
			return errors.New("the keychain did not keep the new key")
		}
		key = k
	}
	if err := store.SetContentKey(key); err != nil {
		return err
	}
	started := time.Now()
	n, err := db.SealExisting(ctx)
	if n > 0 || err != nil {
		log.Info("content encryption: sealed existing content", "values", n, "took", time.Since(started).Round(time.Millisecond), "error", err)
	}
	return err
}

// contentKeyEnv holds the hosted Manager's content key: 32 bytes, base64
// (`openssl rand -base64 32`), in the root-only environment file.
const contentKeyEnv = "JCM_CONTENT_KEY"

// enableServerSealing turns on sealing on the hosted Manager when a key is
// set, which is what the shared Inbox needs: its connector keys and ticket
// text are kept sealed. No key: false, the Inbox stays off.
func enableServerSealing(ctx context.Context, db *store.Store, log *slog.Logger) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(contentKeyEnv))
	if raw == "" {
		return false, nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != 32 {
		return false, errors.New(contentKeyEnv + " must be 32 bytes, base64 (openssl rand -base64 32)")
	}
	if err := store.SetContentKey(key); err != nil {
		return false, err
	}
	if n, err := db.SealExisting(ctx); n > 0 || err != nil {
		log.Info("content encryption: sealed existing content", "values", n, "error", err)
	}
	return true, nil
}
