package insights

import (
	"context"
	"encoding/json"
	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"os/exec"
	"sync"
	"time"
)

// Provider usage limits.
//
// Limits are not part of protocol v1 and are not per-session: they belong to the
// account behind a provider. `jcode usage --json` is the only source, and it
// calls the provider's usage API, so it must be rate limited by us as well as by
// them. Asking twice in a row already returns HTTP 429 from Anthropic, which is
// why this is cached rather than fetched per request.

// UsageLimit is one window, such as Claude's 5-hour or 7-day allowance.
type UsageLimit struct {
	Name string `json:"name"`
	// UsagePercent is 0-100 as reported by the provider.
	UsagePercent float64    `json:"usagePercent"`
	ResetsAt     *time.Time `json:"resetsAt,omitempty"`
	// ResetIn is the provider's own human phrasing, e.g. "27m".
	ResetIn string `json:"resetIn,omitempty"`
}

// ProviderUsage is one account's limits and any extra facts it reports.
type ProviderUsage struct {
	Provider string       `json:"provider"`
	Limits   []UsageLimit `json:"limits"`
	// Extra holds provider-specific pairs such as plan or balance, kept as
	// key/value because the set differs per provider and jcode may add to it.
	Extra [][2]string `json:"extra,omitempty"`
	// Error is the provider's failure, shown rather than hidden: a rate-limited
	// usage API must not look like a zero allowance.
	Error string `json:"error,omitempty"`
	// StaleSince is set when Limits are the last good reading rather than a
	// fresh one, because this provider failed on the most recent fetch. The UI
	// must say so: numbers presented as current when they are minutes old is
	// the failure mode this whole type exists to avoid.
	StaleSince *time.Time `json:"staleSince,omitempty"`
}

// UsageReport is every configured provider, with the time it was gathered so the
// UI can say how old it is instead of implying it is live.
type UsageReport struct {
	Providers []ProviderUsage `json:"providers"`
	FetchedAt time.Time       `json:"fetchedAt"`
	Stale     bool            `json:"stale"`
}

type rawUsage struct {
	Providers []struct {
		ProviderName string `json:"provider_name"`
		Limits       []struct {
			Name         string  `json:"name"`
			UsagePercent float64 `json:"usage_percent"`
			ResetsAt     *string `json:"resets_at"`
			ResetIn      *string `json:"reset_in"`
		} `json:"limits"`
		ExtraInfo [][]string `json:"extra_info"`
		Error     *string    `json:"error"`
	} `json:"providers"`
}

// UsageFetcher caches `jcode usage` output.
//
// The provider APIs rate limit aggressively, so a cold call is shared by all
// callers and a warm one is served from memory. On failure the last good report
// is returned marked stale, because an outdated percentage is more useful than
// an empty panel.
type UsageFetcher struct {
	// Binary is the jcode executable. Defaults to "jcode" on PATH.
	Binary string
	// TTL is how long a report is considered current.
	TTL time.Duration

	mu       sync.Mutex
	cached   *UsageReport
	fetching bool
	waiters  []chan struct{}
}

// NewUsageFetcher returns a fetcher with a cache period suited to limits that
// move over minutes, not seconds.
func NewUsageFetcher(binary string) *UsageFetcher {
	if binary == "" {
		binary = "jcode"
	}
	return &UsageFetcher{Binary: binary, TTL: 2 * time.Minute}
}

// Get returns the usage report, refreshing it only when the cache has expired.
func (f *UsageFetcher) Get(ctx context.Context) (*UsageReport, error) {
	f.mu.Lock()
	if f.cached != nil && time.Since(f.cached.FetchedAt) < f.TTL {
		report := *f.cached
		f.mu.Unlock()
		return &report, nil
	}
	if f.fetching {
		// Another caller is already paying for the round trip. Wait for it
		// rather than issuing a second call the provider would rate limit.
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
			return &UsageReport{Providers: []ProviderUsage{}, FetchedAt: time.Now().UTC()}, nil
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
		// A provider can fail on its own while the command as a whole succeeds:
		// Anthropic's usage API answers 429 to a second call within a couple of
		// minutes, and jcode reports that per provider. Replacing good numbers
		// with a bare failure line meant the Limits section emptied out for a
		// minute at a time, which reads as "no allowance" rather than "ask
		// again shortly".
		carryForwardLastGood(report, f.cached)
		f.cached = report
	} else if f.cached != nil {
		// Serve the previous answer rather than nothing, but say it is stale.
		stale := *f.cached
		stale.Stale = true
		report = &stale
		err = nil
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

// carryForwardLastGood fills in limits for providers that failed this time but
// answered last time.
//
// Anthropic's usage API returns 429 to a second call within a couple of minutes,
// so a provider that was fine a moment ago reports nothing but an error. The
// numbers do not change quickly, and a two-minute-old percentage is far closer
// to the truth than an empty section, so the previous reading is kept and marked
// with when it was taken.
//
// Only limits are carried. The error stays on the provider, because the reason
// the numbers are old is worth saying.
func carryForwardLastGood(fresh, previous *UsageReport) {
	if fresh == nil || previous == nil {
		return
	}
	last := map[string]ProviderUsage{}
	for _, p := range previous.Providers {
		last[p.Provider] = p
	}
	for i, p := range fresh.Providers {
		if p.Error == "" || len(p.Limits) > 0 {
			continue
		}
		old, ok := last[p.Provider]
		if !ok || len(old.Limits) == 0 {
			continue
		}
		fresh.Providers[i].Limits = old.Limits
		fresh.Providers[i].Extra = old.Extra
		// The age of the reading, not of this fetch: a provider failing
		// repeatedly must not look like it answered a moment ago.
		since := previous.FetchedAt
		if old.StaleSince != nil {
			since = *old.StaleSince
		}
		fresh.Providers[i].StaleSince = &since
	}
}

func (f *UsageFetcher) fetch(ctx context.Context) (*UsageReport, error) {
	// A provider that never answers must not hold the request open.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, jcodeinstall.Resolve(f.Binary), "usage", "--json").Output()
	if err != nil {
		return nil, err
	}
	var raw rawUsage
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}

	report := &UsageReport{Providers: []ProviderUsage{}, FetchedAt: time.Now().UTC()}
	for _, p := range raw.Providers {
		pu := ProviderUsage{Provider: p.ProviderName, Limits: []UsageLimit{}}
		if p.Error != nil {
			pu.Error = *p.Error
		}
		for _, l := range p.Limits {
			lim := UsageLimit{Name: l.Name, UsagePercent: l.UsagePercent}
			if l.ResetIn != nil {
				lim.ResetIn = *l.ResetIn
			}
			if l.ResetsAt != nil {
				if t, err := time.Parse(time.RFC3339, *l.ResetsAt); err == nil {
					t = t.UTC()
					lim.ResetsAt = &t
				}
			}
			pu.Limits = append(pu.Limits, lim)
		}
		for _, kv := range p.ExtraInfo {
			if len(kv) == 2 {
				pu.Extra = append(pu.Extra, [2]string{kv[0], kv[1]})
			}
		}
		report.Providers = append(report.Providers, pu)
	}
	return report, nil
}
