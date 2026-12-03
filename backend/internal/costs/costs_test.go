package costs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseClaudeSessions(t *testing.T) {
	out := []byte(`{"sessions":[{"sessionId":"a1","totalCost":2.5,"modelsUsed":["claude-opus-5"]},{"sessionId":"","totalCost":1}],"totals":{}}`)
	got, err := ParseClaudeSessions(out)
	if err != nil || len(got) != 1 || got["a1"].USD != 2.5 || got["a1"].Source != "ccusage" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestParseCodexSessionsKeysByThread(t *testing.T) {
	out := []byte(`{"sessions":[{"sessionFile":"rollout-2026-09-27T15-17-51-01a0e243-8889-7031-8354-f7f0b6736212","costUSD":0.25,"models":{"gpt-5.6-luna":{}}}]}`)
	got, err := ParseCodexSessions(out)
	if err != nil || got["01a0e243-8889-7031-8354-f7f0b6736212"].USD != 0.25 {
		t.Fatalf("%v %+v", err, got)
	}
	if CodexThreadID("junk") != "" {
		t.Fatal("junk must not parse")
	}
}

func TestParseDaily(t *testing.T) {
	out := []byte(`{"daily":[{"period":"2026-09-26","totalCost":1.5,"metadata":{"agents":["codex"]}}],"totals":{}}`)
	days, err := ParseDaily(out)
	if err != nil || len(days) != 1 || days[0].Date != "2026-09-26" || days[0].USD != 1.5 {
		t.Fatalf("%v %+v", err, days)
	}
}

// A failing ccusage is cached as unavailable, not retried on every call.
func TestRunnerCachesFailure(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	stub := filepath.Join(dir, "ccusage")
	_ = os.WriteFile(stub, []byte("#!/bin/sh\necho x >> "+count+"\nexit 1\n"), 0o755)
	r := &Runner{Command: []string{stub}, CacheFor: time.Minute}
	for i := 0; i < 3; i++ {
		if _, err := r.ClaudeSessions(context.Background()); err == nil {
			t.Fatal("expected unavailable")
		}
	}
	data, _ := os.ReadFile(count)
	if len(data) != 2 { // one "x\n"
		t.Fatalf("ran %d times", len(data)/2)
	}
}

func TestPriceCost(t *testing.T) {
	p := Price{Input: 1e-6, Output: 2e-6, CacheRead: 1e-7, CacheWrite: 1.25e-6}
	got := p.Cost(Tokens{Input: 1000, Output: 500, CacheRead: 10000, CacheWrite: 100})
	want := 0.001 + 0.001 + 0.001 + 0.000125
	if got < want-1e-12 || got > want+1e-12 {
		t.Fatalf("cost %v want %v", got, want)
	}
}

func TestJcodeCostPlanVersusPriced(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "sessions"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "sessions", "s_api.json"), []byte(`{"model":"m","messages":[{"token_usage":{"input_tokens":10,"output_tokens":5}}]}`), 0o644)
	routes := map[string]Route{
		"s_plan": {Model: "claude-opus-5", Provider: "anthropic", APIMethod: "claude-oauth"},
		"s_api":  {Model: "no-such-model", Provider: "anthropic", APIMethod: "anthropic-api"},
	}
	plan, ok := JcodeCost(dir, "s_plan", routes)
	if !ok || !plan.Plan || plan.PlanName != "Claude subscription" {
		t.Fatalf("plan: %+v", plan)
	}
	api, ok := JcodeCost(dir, "s_api", routes)
	if !ok || api.Plan || api.Priced {
		t.Fatalf("an unpriced model must say so: %+v", api)
	}
	if _, ok := JcodeCost(dir, "s_missing", routes); ok {
		t.Fatal("a session with no file and no route has no cost")
	}
}
