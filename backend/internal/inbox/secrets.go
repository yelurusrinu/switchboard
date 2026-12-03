// Package inbox pulls "what needs a reply" from connected sources (ROADMAP I1).
//
// The connector logic is ported from equal-focus (apps/api/src/services/
// gmail.ts, slack.ts, token-store.ts, routes/oauth-*.ts): the same OAuth
// apps and scopes, the same pull strategies and the same reply-detection
// rules, so the two inboxes agree. Only the storage differs: SQLite in the
// Manager's own database for items, the OS keychain for tokens.
package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Secrets: OAuth tokens and client credentials, kept out of the database.
 *
 * equal-focus's local build keeps tokens in the macOS keychain (keytar,
 * service "in.equal.focus"); this does the same through the `security`
 * tool, with its own service name so the two apps never overwrite each
 * other. Elsewhere (Linux, a test) it falls back to memory: tokens then
 * last until restart, and the caller says so rather than pretending.
 */
type Secrets interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
	// Durable reports whether values survive a restart.
	Durable() bool
}

const keychainService = "work-manager.inbox"

// ErrNoSecret means nothing is stored under the key.
var ErrNoSecret = errors.New("no secret stored")

// NewSecrets picks the keychain on macOS, DPAPI on Windows and memory elsewhere.
func NewSecrets() Secrets {
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("security"); err == nil {
			return keychain{}
		}
	}
	if runtime.GOOS == "windows" {
		if d := newDPAPISecrets(); d != nil {
			return d
		}
	}
	return NewMemorySecrets()
}

type keychain struct{}

func (keychain) Durable() bool { return true }

func (keychain) Get(key string) (string, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", key, "-w").Output()
	if err != nil {
		return "", ErrNoSecret
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func (keychain) Set(key, value string) error {
	// -U updates an existing item. The value goes as an argument, which is
	// visible to `ps` for the instant the command runs; `security` has no
	// stdin form for -w on older macOS, and equal-focus's keytar path has
	// the same exposure through the Security framework's caller.
	if out, err := exec.Command("security", "add-generic-password", "-U", "-s", keychainService, "-a", key, "-w", value).CombinedOutput(); err != nil {
		return fmt.Errorf("keychain write: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (keychain) Delete(key string) error {
	_ = exec.Command("security", "delete-generic-password", "-s", keychainService, "-a", key).Run()
	return nil
}

// MemorySecrets keeps secrets in memory only.
type MemorySecrets struct {
	mu sync.Mutex
	m  map[string]string
}

// NewMemorySecrets returns an empty in-memory store.
func NewMemorySecrets() *MemorySecrets { return &MemorySecrets{m: map[string]string{}} }

func (s *MemorySecrets) Durable() bool { return false }

func (s *MemorySecrets) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return "", ErrNoSecret
	}
	return v, nil
}

func (s *MemorySecrets) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

func (s *MemorySecrets) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// Tokens are one source's OAuth tokens, stored as one JSON secret.
type Tokens struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	// ExpiresAt is RFC 3339; empty for tokens that do not expire (Slack).
	ExpiresAt string `json:"expiresAt,omitempty"`
	// BotToken is Slack's xoxb, kept beside the user's xoxp.
	BotToken string `json:"botToken,omitempty"`
}

func tokenKey(source string) string { return "tokens:" + source }

// LoadTokens reads a source's tokens.
func LoadTokens(s Secrets, source string) (Tokens, error) {
	raw, err := s.Get(tokenKey(source))
	if err != nil {
		return Tokens{}, err
	}
	var t Tokens
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return Tokens{}, err
	}
	return t, nil
}

// SaveTokens writes a source's tokens.
func SaveTokens(s Secrets, source string, t Tokens) error {
	raw, _ := json.Marshal(t)
	return s.Set(tokenKey(source), string(raw))
}

// Credentials are an OAuth app's client id and secret.
type Credentials struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	// Tenant is the Azure tenant, for Microsoft's single-tenant app.
	Tenant string `json:"tenant,omitempty"`
}

func credKey(provider string) string { return "client:" + provider }

// LoadCredentials reads an OAuth app's credentials.
// GoogleApp, when set from SWITCHBOARD_GOOGLE_CLIENT_ID/SECRET, is the "google"
// (Gmail) app and wins over any stored one.
var GoogleApp Credentials

func LoadCredentials(s Secrets, provider string) (Credentials, error) {
	if provider == "google" && GoogleApp.ClientID != "" && GoogleApp.ClientSecret != "" {
		return GoogleApp, nil
	}
	raw, err := s.Get(credKey(provider))
	if err != nil {
		return Credentials{}, err
	}
	var c Credentials
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.ClientID == "" {
		return Credentials{}, ErrNoSecret
	}
	return c, nil
}

// CredentialsFor is a connection's own OAuth app (a Microsoft account in
// another organisation brings its tenant's app), else the provider's shared
// one.
func CredentialsFor(s Secrets, provider, conn string) (Credentials, error) {
	if conn != "" && conn != provider {
		if c, err := LoadCredentials(s, conn); err == nil {
			return c, nil
		}
	}
	return LoadCredentials(s, provider)
}

// SaveCredentials writes an OAuth app's credentials.
func SaveCredentials(s Secrets, provider string, c Credentials) error {
	raw, _ := json.Marshal(c)
	return s.Set(credKey(provider), string(raw))
}

// DBSecrets keeps secrets sealed in the Manager's database: the hosted
// Manager's store, which has no keychain. Durable only with a content key
// (JCM_CONTENT_KEY); without one every write is refused rather than kept in
// plain text.
type DBSecrets struct {
	Store *store.Store
}

func (d *DBSecrets) Durable() bool { return store.Sealing() }

func (d *DBSecrets) Get(key string) (string, error) {
	v, err := d.Store.ServerSecret(context.Background(), key)
	if err != nil {
		return "", ErrNoSecret
	}
	return v, nil
}

func (d *DBSecrets) Set(key, value string) error {
	return d.Store.PutServerSecret(context.Background(), key, value)
}

func (d *DBSecrets) Delete(key string) error {
	return d.Store.DeleteServerSecret(context.Background(), key)
}
