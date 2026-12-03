package insights

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"os/exec"
	"sync"
	"time"
)

// errNoAuthStatus is what a caller that waited on someone else's failed fetch
// gets. The real reason belongs to the caller that ran the command.
var errNoAuthStatus = errors.New("jcode auth status is not available")

// Per-provider authentication status.
//
// The harness socket has no login, auth-status, or list-providers request, so
// this is the one thing the Manager reads through the CLI rather than the
// protocol: `jcode auth status --json`. It is read-only, which is what keeps it
// inside the boundary ADR 002 draws around the documented CLI.
//
// Note that the ids here are the CLI's, and they are not the vocabulary
// set_api_key/clear_api_key accept on the wire: the CLI calls Anthropic's key
// provider `anthropic-api` while the bridge calls it `claude-api`, and the
// bridge knows only six providers against the CLI's fifty. So a provider listed
// here is not necessarily one whose key can be set through the harness.

// ProviderAuth is one provider's credential state.
type ProviderAuth struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// Status is jcode's own word, e.g. "available" or "not_configured". It is
	// passed through rather than normalized: the set is not enumerated upstream,
	// and inventing a Manager vocabulary for it would mean guessing at values
	// this version of jcode has not shown us.
	Status string `json:"status"`
	// AuthKind separates "OAuth" from "API key", which is what decides whether
	// the Manager can offer to configure it at all: it can carry a key, and it
	// cannot run a browser sign-in flow.
	AuthKind string `json:"authKind"`
	// Method is jcode's human phrasing of how this provider is authenticated,
	// e.g. "OAuth (account: `claude-otter`)".
	Method      string `json:"method"`
	Recommended bool   `json:"recommended"`
}

// AuthStatusReport is every provider jcode knows about.
type AuthStatusReport struct {
	Providers    []ProviderAuth `json:"providers"`
	AnyAvailable bool           `json:"anyAvailable"`
}

type rawAuthStatus struct {
	AnyAvailable bool `json:"any_available"`
	Providers    []struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
		Status      string `json:"status"`
		Method      string `json:"method"`
		AuthKind    string `json:"auth_kind"`
		Recommended bool   `json:"recommended"`
	} `json:"providers"`
}

// AuthStatusFetcher caches `jcode auth status --json`.
//
// Unlike UsageFetcher this talks to nothing remote: it reads local credential
// files, so there is no rate limit to respect and no reason to carry a stale
// answer forward on failure. The cache exists only so an onboarding screen that
// polls does not fork a process per poll, and the de-duplication so a burst of
// callers shares one.
type AuthStatusFetcher struct {
	// Binary is the jcode executable. Defaults to "jcode" on PATH.
	Binary string
	// TTL is how long a report is considered current.
	TTL time.Duration

	mu       sync.Mutex
	cached   *AuthStatusReport
	cachedAt time.Time
	fetching bool
	waiters  []chan struct{}
}

// NewAuthStatusFetcher returns a fetcher with a short cache period: signing in
// is something the user does and then immediately looks for the result of, so a
// long TTL would make the UI look broken.
func NewAuthStatusFetcher(binary string) *AuthStatusFetcher {
	if binary == "" {
		binary = "jcode"
	}
	return &AuthStatusFetcher{Binary: binary, TTL: 10 * time.Second}
}

// Get returns the auth report, refreshing it only when the cache has expired.
func (f *AuthStatusFetcher) Get(ctx context.Context) (*AuthStatusReport, error) {
	f.mu.Lock()
	if f.cached != nil && time.Since(f.cachedAt) < f.TTL {
		report := *f.cached
		f.mu.Unlock()
		return &report, nil
	}
	if f.fetching {
		wait := make(chan struct{})
		f.waiters = append(f.waiters, wait)
		f.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.cached == nil {
			// The fetch we waited on failed. Its error belongs to the caller that
			// paid for it; ours only knows there is no answer.
			return nil, errNoAuthStatus
		}
		report := *f.cached
		return &report, nil
	}
	f.fetching = true
	f.mu.Unlock()

	report, err := f.fetch(ctx)

	f.mu.Lock()
	f.fetching = false
	waiters := f.waiters
	f.waiters = nil
	if err == nil {
		f.cached = report
		f.cachedAt = time.Now().UTC()
	}
	f.mu.Unlock()

	for _, w := range waiters {
		close(w)
	}
	if err != nil {
		return nil, err
	}
	out := *report
	return &out, nil
}

func (f *AuthStatusFetcher) fetch(ctx context.Context) (*AuthStatusReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, jcodeinstall.Resolve(f.Binary), "auth", "status", "--json").Output()
	if err != nil {
		return nil, err
	}
	var raw rawAuthStatus
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}

	report := &AuthStatusReport{
		Providers:    make([]ProviderAuth, 0, len(raw.Providers)),
		AnyAvailable: raw.AnyAvailable,
	}
	for _, p := range raw.Providers {
		report.Providers = append(report.Providers, ProviderAuth{
			ID:          p.ID,
			DisplayName: p.DisplayName,
			Status:      p.Status,
			AuthKind:    p.AuthKind,
			Method:      p.Method,
			Recommended: p.Recommended,
		})
	}
	return report, nil
}
