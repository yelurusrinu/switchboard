package costs

/**
 * Cost per session (ROADMAP S2), from ccusage.
 *
 * ccusage (github.com/ryoppippi/ccusage) already reads the Claude Code and
 * Codex logs and prices them against LiteLLM's model table, so the Manager
 * asks it rather than keeping a second price list that would drift. It is run
 * as a subprocess and its JSON cached: a run takes about a second and the
 * numbers only move when a turn ends.
 *
 * jcode is not one of the CLIs ccusage reads. Its sessions are priced here
 * from their own token counts, using the price table ccusage has downloaded,
 * unless the session runs on a subscription (a *-oauth route), where a dollar
 * figure would be invented: those report "included in plan" (question 13).
 *
 * Everything degrades to absence: no Node, no network, no ccusage, and the
 * cost simply is not shown.
 */

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SessionCost is what the UI shows for one session.
type SessionCost struct {
	// USD is the estimated cost. Zero with Plan true means subscription.
	USD float64 `json:"usd"`
	// Plan: the session runs on a subscription (Claude Max, ChatGPT), so it
	// has no per-token cost to report.
	Plan bool `json:"plan,omitempty"`
	// PlanName names the subscription route, e.g. "Claude subscription".
	PlanName string `json:"planName,omitempty"`
	// Source says where the figure came from: "ccusage" or "estimate".
	Source string   `json:"source"`
	Models []string `json:"models,omitempty"`
	// Priced is false when a model had no price in the table.
	Priced bool `json:"priced"`
}

// Day is one day's total across Claude Code and Codex, from ccusage.
type Day struct {
	Date   string   `json:"date"`
	USD    float64  `json:"usd"`
	Agents []string `json:"agents,omitempty"`
}

// Runner finds and runs ccusage.
type Runner struct {
	// Command overrides how ccusage is invoked (tests; a pinned install).
	Command []string
	// CacheFor is how long a report is reused. Default 3 minutes.
	CacheFor time.Duration

	mu      sync.Mutex
	claude  cached[map[string]SessionCost]
	codex   cached[map[string]SessionCost]
	daily   cached[[]Day]
	command []string
	lookup  bool
}

type cached[T any] struct {
	at    time.Time
	value T
	err   error
}

// ErrUnavailable means ccusage could not be run on this machine.
var ErrUnavailable = errors.New("ccusage is not available")

/**
 * command finds ccusage: an installed binary first (fastest, works offline),
 * then npx or bunx pinned to the public npm registry. The registry is named
 * because machines with a company registry configured (this one included)
 * otherwise fail with a 401 that has nothing to do with the Manager.
 */
func (r *Runner) resolve() []string {
	if len(r.Command) > 0 {
		return r.Command
	}
	if r.lookup {
		return r.command
	}
	r.lookup = true
	home, _ := os.UserHomeDir()
	for _, name := range []string{"ccusage"} {
		if p, err := exec.LookPath(name); err == nil {
			r.command = []string{p}
			return r.command
		}
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".bun/bin"), filepath.Join(home, ".local/bin")} {
			if p := filepath.Join(dir, name); isExecutable(p) {
				r.command = []string{p}
				return r.command
			}
		}
	}
	for _, npx := range []string{"npx", "/opt/homebrew/bin/npx", "/usr/local/bin/npx"} {
		if p, err := exec.LookPath(npx); err == nil {
			r.command = []string{p, "-y", "--registry=https://registry.npmjs.org", "ccusage@latest"}
			return r.command
		}
	}
	if p := filepath.Join(home, ".bun/bin/bunx"); isExecutable(p) {
		r.command = []string{p, "--registry=https://registry.npmjs.org", "ccusage@latest"}
		return r.command
	}
	return nil
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

func (r *Runner) run(ctx context.Context, args ...string) ([]byte, error) {
	r.mu.Lock()
	base := r.resolve()
	r.mu.Unlock()
	if len(base) == 0 {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, base[0], append(append([]string{}, base[1:]...), args...)...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "CI=1")
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}
	return out, nil
}

func (r *Runner) ttl() time.Duration {
	if r.CacheFor > 0 {
		return r.CacheFor
	}
	return 3 * time.Minute
}

// ClaudeSessions is ccusage's cost per Claude Code session, by session id.
func (r *Runner) ClaudeSessions(ctx context.Context) (map[string]SessionCost, error) {
	return cachedCall(r, &r.claude, func() (map[string]SessionCost, error) {
		out, err := r.run(ctx, "claude", "session", "--json")
		if err != nil {
			return nil, err
		}
		return ParseClaudeSessions(out)
	})
}

// CodexSessions is ccusage's cost per Codex thread, by thread id.
func (r *Runner) CodexSessions(ctx context.Context) (map[string]SessionCost, error) {
	return cachedCall(r, &r.codex, func() (map[string]SessionCost, error) {
		out, err := r.run(ctx, "codex", "session", "--json")
		if err != nil {
			return nil, err
		}
		return ParseCodexSessions(out)
	})
}

// Daily is ccusage's per-day totals since `since` (YYYYMMDD).
func (r *Runner) Daily(ctx context.Context, since string) ([]Day, error) {
	return cachedCall(r, &r.daily, func() ([]Day, error) {
		out, err := r.run(ctx, "daily", "--json", "--since", since)
		if err != nil {
			return nil, err
		}
		return ParseDaily(out)
	})
}

func cachedCall[T any](r *Runner, slot *cached[T], fetch func() (T, error)) (T, error) {
	r.mu.Lock()
	if !slot.at.IsZero() && time.Since(slot.at) < r.ttl() {
		v, err := slot.value, slot.err
		r.mu.Unlock()
		return v, err
	}
	r.mu.Unlock()
	v, err := fetch()
	r.mu.Lock()
	// A failure is cached too, so a machine without ccusage is not re-probed
	// on every panel refresh.
	*slot = cached[T]{at: time.Now(), value: v, err: err}
	r.mu.Unlock()
	return v, err
}

// ParseClaudeSessions reads `ccusage claude session --json`.
func ParseClaudeSessions(out []byte) (map[string]SessionCost, error) {
	var raw struct {
		Sessions []struct {
			SessionID  string   `json:"sessionId"`
			TotalCost  float64  `json:"totalCost"`
			ModelsUsed []string `json:"modelsUsed"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	res := map[string]SessionCost{}
	for _, s := range raw.Sessions {
		if s.SessionID == "" {
			continue
		}
		res[s.SessionID] = SessionCost{USD: s.TotalCost, Source: "ccusage", Models: s.ModelsUsed, Priced: true}
	}
	return res, nil
}

// ParseCodexSessions reads `ccusage codex session --json`, keyed by the
// thread id at the end of each rollout file name.
func ParseCodexSessions(out []byte) (map[string]SessionCost, error) {
	var raw struct {
		Sessions []struct {
			SessionFile string                     `json:"sessionFile"`
			CostUSD     float64                    `json:"costUSD"`
			Models      map[string]json.RawMessage `json:"models"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	res := map[string]SessionCost{}
	for _, s := range raw.Sessions {
		id := CodexThreadID(s.SessionFile)
		if id == "" {
			continue
		}
		models := make([]string, 0, len(s.Models))
		for m := range s.Models {
			models = append(models, m)
		}
		c := res[id]
		c.USD += s.CostUSD
		c.Source, c.Priced = "ccusage", true
		c.Models = append(c.Models, models...)
		res[id] = c
	}
	return res, nil
}

// CodexThreadID pulls the UUID out of "rollout-2026-09-27T15-17-51-<uuid>".
func CodexThreadID(file string) string {
	file = strings.TrimSuffix(filepath.Base(file), ".jsonl")
	if len(file) < 36 {
		return ""
	}
	id := file[len(file)-36:]
	if strings.Count(id, "-") != 4 {
		return ""
	}
	return id
}

// ParseDaily reads `ccusage daily --json`.
func ParseDaily(out []byte) ([]Day, error) {
	var raw struct {
		Daily []struct {
			Period    string  `json:"period"`
			Date      string  `json:"date"`
			TotalCost float64 `json:"totalCost"`
			Metadata  struct {
				Agents []string `json:"agents"`
			} `json:"metadata"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, err
	}
	days := make([]Day, 0, len(raw.Daily))
	for _, d := range raw.Daily {
		date := d.Period
		if date == "" {
			date = d.Date
		}
		days = append(days, Day{Date: date, USD: d.TotalCost, Agents: d.Metadata.Agents})
	}
	return days, nil
}
