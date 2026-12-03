// Package dispatch signs this app in to a Dispatch workspace (ADR 014).
//
// Cognito's hosted page with PKCE, as a public client: nothing secret is on
// the laptop. The refresh token is kept in the keychain; the identity it
// proves (email, name, workspace, role) is re-read on every refresh, so an
// owner who disables a member signs them out within one refresh interval.
//
// Off unless configured and signed in: the rest of the app does not depend
// on it, and works as before without it.
package dispatch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
)

// Config is where to sign in. Read from a file or the environment, never
// compiled in.
type Config struct {
	Issuer      string `json:"issuer"`
	Domain      string `json:"domain"`
	ClientID    string `json:"clientId"`
	RedirectURL string `json:"redirectUrl"`
	// Label names the workspace pool in the UI ("Dispatch stage").
	Label string `json:"label"`
}

// Enabled reports whether sign-in is configured.
func (c Config) Enabled() bool {
	return c.Issuer != "" && c.Domain != "" && c.ClientID != "" && c.RedirectURL != ""
}

// LoadConfig reads the config file, then lets DISPATCH_* variables override.
// A missing file is not an error: sign-in is simply off.
func LoadConfig(path string) Config {
	var c Config
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &c)
	}
	for env, field := range map[string]*string{
		"DISPATCH_ISSUER": &c.Issuer, "DISPATCH_DOMAIN": &c.Domain,
		"DISPATCH_CLIENT_ID": &c.ClientID, "DISPATCH_REDIRECT_URL": &c.RedirectURL,
	} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			*field = v
		}
	}
	c.Issuer = strings.TrimSuffix(strings.TrimSpace(c.Issuer), "/")
	c.Domain = strings.TrimPrefix(strings.TrimSpace(c.Domain), "https://")
	return c
}

// Secrets is the keychain (inbox.Secrets satisfies it).
type Secrets interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

const (
	refreshKey  = "dispatch:refresh"
	identityKey = "dispatch:identity"
)

// Identity is who this app is signed in as.
type Identity struct {
	Subject     string    `json:"sub"`
	Email       string    `json:"email"`
	Name        string    `json:"name,omitempty"`
	WorkspaceID string    `json:"workspaceId,omitempty"`
	Role        string    `json:"role,omitempty"`
	SignedInAt  time.Time `json:"signedInAt"`
	CheckedAt   time.Time `json:"checkedAt"`
}

// Status is what the Account page shows.
type Status struct {
	Configured bool      `json:"configured"`
	Label      string    `json:"label,omitempty"`
	SignedIn   bool      `json:"signedIn"`
	Identity   *Identity `json:"identity,omitempty"`
	// Why the last sign-in or check failed, in plain words.
	Error string `json:"error,omitempty"`
}

// Service runs sign-in, refresh and sign-out.
type Service struct {
	Config  Config
	Secrets Secrets
	HTTP    *http.Client
	Log     *slog.Logger
	// After is where the browser goes once signed in.
	After string

	mu       sync.Mutex
	flows    map[string]flow
	lastErr  string
	verifier *oidc.Verifier
}

type flow struct {
	verifier, nonce string
	created         time.Time
}

const flowTTL = 10 * time.Minute

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (s *Service) oidcVerifier() *oidc.Verifier {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verifier == nil {
		s.verifier = oidc.NewVerifier(s.Config.Issuer, s.Config.ClientID)
	}
	return s.verifier
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Start returns the hosted sign-in URL for a new flow.
func (s *Service) Start() (string, error) {
	if !s.Config.Enabled() {
		return "", errors.New("Dispatch sign-in is not set up on this Mac")
	}
	state, nonce, verifier := random(32), random(32), random(48)
	s.mu.Lock()
	if s.flows == nil {
		s.flows = map[string]flow{}
	}
	for k, f := range s.flows {
		if time.Since(f.created) > flowTTL {
			delete(s.flows, k)
		}
	}
	s.flows[state] = flow{verifier: verifier, nonce: nonce, created: time.Now()}
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.Config.ClientID},
		"redirect_uri":          {s.Config.RedirectURL},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	return "https://" + s.Config.Domain + "/oauth2/authorize?" + q.Encode(), nil
}

type tokenResponse struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	Error        string `json:"error"`
}

func (s *Service) token(ctx context.Context, form url.Values) (tokenResponse, error) {
	form.Set("client_id", s.Config.ClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+s.Config.Domain+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client().Do(req)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("could not reach the sign-in service: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out tokenResponse
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode != http.StatusOK {
		if out.Error == "" {
			out.Error = res.Status
		}
		return out, errors.New(out.Error)
	}
	return out, nil
}

// identityFrom verifies an ID token and reads who it names. Cognito's custom
// attributes are read from the same verified payload.
func (s *Service) identityFrom(ctx context.Context, idToken, nonce string) (*Identity, error) {
	claims, err := s.oidcVerifier().Verify(ctx, idToken, nonce)
	if err != nil {
		return nil, err
	}
	var extra struct {
		Workspace string `json:"custom:workspace_id"`
		Role      string `json:"custom:role"`
	}
	if parts := strings.Split(idToken, "."); len(parts) == 3 {
		if b, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(b, &extra)
		}
	}
	now := time.Now().UTC()
	return &Identity{Subject: claims.Subject, Email: claims.Email, Name: claims.Name,
		WorkspaceID: extra.Workspace, Role: extra.Role, SignedInAt: now, CheckedAt: now}, nil
}

// Finish completes a sign-in from the callback's state and code.
func (s *Service) Finish(ctx context.Context, state, code string) (*Identity, error) {
	s.mu.Lock()
	f, ok := s.flows[state]
	delete(s.flows, state)
	s.mu.Unlock()
	if !ok || time.Since(f.created) > flowTTL {
		return nil, s.fail(errors.New("that sign-in expired; start again from Dispatch"))
	}
	tok, err := s.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {s.Config.RedirectURL}, "code_verifier": {f.verifier}})
	if err != nil {
		return nil, s.fail(fmt.Errorf("could not complete sign-in (%v)", err))
	}
	id, err := s.identityFrom(ctx, tok.IDToken, f.nonce)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("dispatch: rejected an ID token", "error", err)
		}
		return nil, s.fail(errors.New("could not verify that sign-in"))
	}
	if tok.RefreshToken == "" {
		return nil, s.fail(errors.New("the sign-in service sent no refresh token"))
	}
	if err := s.Secrets.Set(refreshKey, tok.RefreshToken); err != nil {
		return nil, s.fail(err)
	}
	s.saveIdentity(id)
	s.setErr("")
	return id, nil
}

func (s *Service) saveIdentity(id *Identity) {
	raw, _ := json.Marshal(id)
	_ = s.Secrets.Set(identityKey, string(raw))
}

func (s *Service) fail(err error) error { s.setErr(err.Error()); return err }

func (s *Service) setErr(msg string) {
	s.mu.Lock()
	s.lastErr = msg
	s.mu.Unlock()
}

// Status reports the current sign-in without contacting anyone.
func (s *Service) Status() Status {
	st := Status{Configured: s.Config.Enabled(), Label: s.Config.Label}
	s.mu.Lock()
	st.Error = s.lastErr
	s.mu.Unlock()
	if raw, err := s.Secrets.Get(identityKey); err == nil {
		var id Identity
		if json.Unmarshal([]byte(raw), &id) == nil && id.Subject != "" {
			if _, err := s.Secrets.Get(refreshKey); err == nil {
				st.SignedIn, st.Identity = true, &id
			}
		}
	}
	return st
}

// Check refreshes the sign-in: the identity is re-read, and a refused refresh
// (member disabled or removed, token revoked) signs this app out.
func (s *Service) Check(ctx context.Context) error {
	if !s.Config.Enabled() {
		return nil
	}
	refresh, err := s.Secrets.Get(refreshKey)
	if err != nil {
		return nil // not signed in
	}
	tok, err := s.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	if err != nil {
		if strings.Contains(err.Error(), "invalid_grant") {
			s.clear()
			return s.fail(errors.New("signed out: this account no longer has access to the workspace"))
		}
		return err // offline or the service is down: keep the sign-in
	}
	// Refresh-issued ID tokens carry no nonce.
	id, err := s.identityFrom(ctx, tok.IDToken, "")
	if err != nil {
		return err
	}
	if prev := s.Status().Identity; prev != nil {
		id.SignedInAt = prev.SignedInAt
	}
	s.saveIdentity(id)
	s.setErr("")
	return nil
}

// SignOut revokes the refresh token and forgets the sign-in.
func (s *Service) SignOut(ctx context.Context) {
	if refresh, err := s.Secrets.Get(refreshKey); err == nil && s.Config.Enabled() {
		form := url.Values{"token": {refresh}, "client_id": {s.Config.ClientID}}
		if req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+s.Config.Domain+"/oauth2/revoke", strings.NewReader(form.Encode())); err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if res, err := s.client().Do(req); err == nil {
				res.Body.Close()
			}
		}
	}
	s.clear()
	s.setErr("")
}

// SignOutQuiet records why a sign-in did not happen, changing nothing else.
func (s *Service) SignOutQuiet(reason string) { s.setErr(reason) }

func (s *Service) clear() {
	_ = s.Secrets.Delete(refreshKey)
	_ = s.Secrets.Delete(identityKey)
}

// Run re-checks the sign-in every interval until ctx ends.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	if !s.Config.Enabled() {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Check(ctx); err != nil && s.Log != nil {
			s.Log.Warn("dispatch: sign-in check", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
