package insights

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A provider that is briefly rate limited keeps its last good numbers.
//
// Anthropic's usage API answers 429 to a second call within a couple of
// minutes, and jcode reports that per provider while the command as a whole
// succeeds. Dropping the numbers emptied the Limits section for a minute at a
// time, which reads as "no allowance left" rather than "ask again shortly".
func TestCarryForwardLastGood(t *testing.T) {
	taken := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	previous := &UsageReport{
		FetchedAt: taken,
		Providers: []ProviderUsage{
			{Provider: "Anthropic", Limits: []UsageLimit{{Name: "5-hour window", UsagePercent: 33}}},
			{Provider: "OpenAI", Limits: []UsageLimit{{Name: "5-hour window", UsagePercent: 4}}},
		},
	}
	fresh := &UsageReport{
		FetchedAt: taken.Add(2 * time.Minute),
		Providers: []ProviderUsage{
			{Provider: "Anthropic", Limits: []UsageLimit{}, Error: "429 Too Many Requests"},
			{Provider: "OpenAI", Limits: []UsageLimit{{Name: "5-hour window", UsagePercent: 6}}},
		},
	}

	carryForwardLastGood(fresh, previous)

	anthropic := fresh.Providers[0]
	if len(anthropic.Limits) != 1 || anthropic.Limits[0].UsagePercent != 33 {
		t.Errorf("rate-limited provider lost its numbers: %+v", anthropic.Limits)
	}
	if anthropic.StaleSince == nil || !anthropic.StaleSince.Equal(taken) {
		t.Errorf("staleSince = %v, want the time the reading was actually taken", anthropic.StaleSince)
	}
	// The error stays: the reason the numbers are old is worth saying.
	if anthropic.Error == "" {
		t.Error("the failure must still be reported")
	}
	// A provider that answered must not be touched, or a fresh reading would be
	// replaced by an older one.
	if len(fresh.Providers[1].Limits) != 1 || fresh.Providers[1].Limits[0].UsagePercent != 6 {
		t.Errorf("a healthy provider's fresh numbers were overwritten: %+v", fresh.Providers[1].Limits)
	}
	if fresh.Providers[1].StaleSince != nil {
		t.Error("a healthy provider must not be marked stale")
	}
}

// Repeated failure must not make the reading look fresh: the age is of the
// reading, not of the last attempt.
func TestCarryForwardKeepsTheOriginalAge(t *testing.T) {
	taken := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	first := &UsageReport{
		FetchedAt: taken,
		Providers: []ProviderUsage{
			{Provider: "Anthropic", Limits: []UsageLimit{{Name: "w", UsagePercent: 33}}},
		},
	}
	second := &UsageReport{
		FetchedAt: taken.Add(2 * time.Minute),
		Providers: []ProviderUsage{{Provider: "Anthropic", Error: "429"}},
	}
	carryForwardLastGood(second, first)

	third := &UsageReport{
		FetchedAt: taken.Add(4 * time.Minute),
		Providers: []ProviderUsage{{Provider: "Anthropic", Error: "429"}},
	}
	carryForwardLastGood(third, second)

	if got := third.Providers[0].StaleSince; got == nil || !got.Equal(taken) {
		t.Errorf("staleSince = %v, want the original reading time %v", got, taken)
	}
}

// The carry-forward must actually be wired into Get, not merely exist.
//
// The unit tests above call the helper directly, so they pass even when nothing
// calls it. This drives the real path with a fake jcode that succeeds once and
// then reports a 429, which is exactly what the live binary does.
func TestGetKeepsNumbersAcrossARateLimit(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "called")
	script := filepath.Join(dir, "fake-jcode")

	// First call answers with limits; every later call reports the rate limit.
	body := "#!/bin/sh\n" +
		"if [ -f " + marker + " ]; then\n" +
		`  printf '{"providers":[{"provider_name":"Anthropic","limits":[],"error":"Usage API error (429 Too Many Requests)"}]}'` + "\n" +
		"else\n" +
		"  touch " + marker + "\n" +
		`  printf '{"providers":[{"provider_name":"Anthropic","limits":[{"name":"5-hour window","usage_percent":33}]}]}'` + "\n" +
		"fi\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	// TTL zero so the second Get really re-runs the command.
	f := &UsageFetcher{Binary: script, TTL: 0}
	ctx := context.Background()

	first, err := f.Get(ctx)
	if err != nil {
		t.Fatalf("first get: %v", err)
	}
	if len(first.Providers[0].Limits) != 1 {
		t.Fatalf("fixture did not produce a first good reading: %+v", first.Providers)
	}

	second, err := f.Get(ctx)
	if err != nil {
		t.Fatalf("second get: %v", err)
	}
	p := second.Providers[0]
	if len(p.Limits) != 1 || p.Limits[0].UsagePercent != 33 {
		t.Errorf("the rate-limited fetch dropped the numbers: %+v", p.Limits)
	}
	if p.StaleSince == nil {
		t.Error("carried numbers must be marked with when they were read")
	}
	if p.Error == "" {
		t.Error("the rate limit must still be reported")
	}
}
