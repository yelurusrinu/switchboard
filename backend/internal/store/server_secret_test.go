package store

import (
	"context"
	"strings"
	"testing"
)

func TestServerSecretsAreSealedAndNeedAKey(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = SetContentKey(nil) })
	_ = SetContentKey(nil)
	if err := s.PutServerSecret(ctx, "tokens:freshdesk", "key1"); err == nil {
		t.Fatal("kept without a content key")
	}
	key, _ := NewContentKey()
	_ = SetContentKey(key)
	if err := s.PutServerSecret(ctx, "tokens:freshdesk", "key1"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM server_secret WHERE key = 'tokens:freshdesk'`).Scan(&raw); err != nil || strings.Contains(raw, "key1") || !strings.HasPrefix(raw, sealPrefix) {
		t.Fatalf("on disk: %q %v", raw, err)
	}
	if v, err := s.ServerSecret(ctx, "tokens:freshdesk"); err != nil || v != "key1" {
		t.Fatalf("read: %q %v", v, err)
	}
	// Another key cannot open it: gone, not garbage.
	other, _ := NewContentKey()
	_ = SetContentKey(other)
	if _, err := s.ServerSecret(ctx, "tokens:freshdesk"); err == nil {
		t.Fatal("opened with the wrong key")
	}
	_ = SetContentKey(key)
	_ = s.DeleteServerSecret(ctx, "tokens:freshdesk")
	if _, err := s.ServerSecret(ctx, "tokens:freshdesk"); err == nil {
		t.Fatal("not deleted")
	}
}
