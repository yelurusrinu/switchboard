package costs

/**
 * jcode sessions: plan or priced.
 *
 * jcode records the route each turn took in model-usage-v1.sqlite3
 * (turn_id "<session>:<message>", model, provider, api_method). A session
 * whose turns went through a subscription (api_method ending "-oauth") has no
 * per-token cost; one on an API key is priced from its own token counts with
 * the LiteLLM table ccusage caches. Both are read-only and best effort.
 */

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Route is how a jcode session reached its model.
type Route struct {
	Model     string
	Provider  string
	APIMethod string
}

// Plan reports whether the route is a subscription (no per-token cost).
func (r Route) Plan() bool { return strings.HasSuffix(r.APIMethod, "-oauth") }

// PlanName names the subscription for the UI.
func (r Route) PlanName() string {
	switch {
	case strings.HasPrefix(r.APIMethod, "claude"):
		return "Claude subscription"
	case strings.HasPrefix(r.APIMethod, "openai"):
		return "ChatGPT subscription"
	case strings.HasPrefix(r.APIMethod, "gemini"), strings.HasPrefix(r.APIMethod, "google"):
		return "Google subscription"
	}
	return "subscription"
}

// JcodeRoutes reads each session's most recent route from jcode's usage db.
func JcodeRoutes(jcodeDir string) map[string]Route {
	out := map[string]Route{}
	path := filepath.Join(jcodeDir, "model-usage-v1.sqlite3")
	if _, err := os.Stat(path); err != nil {
		return out
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return out
	}
	defer db.Close()
	rows, err := db.Query(`SELECT turn_id, model, provider, api_method FROM turns ORDER BY last_used ASC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var turn string
		var r Route
		if rows.Scan(&turn, &r.Model, &r.Provider, &r.APIMethod) != nil {
			continue
		}
		session, _, ok := strings.Cut(turn, ":")
		if !ok || session == "" {
			continue
		}
		out[session] = r // ascending, so the latest route wins
	}
	return out
}

// Price is LiteLLM's per-token price for one model.
type Price struct {
	Input      float64 `json:"input_cost_per_token"`
	Output     float64 `json:"output_cost_per_token"`
	CacheRead  float64 `json:"cache_read_input_token_cost"`
	CacheWrite float64 `json:"cache_creation_input_token_cost"`
	// MaxInput is the context window, used by the context warning (S3).
	MaxInput int64 `json:"max_input_tokens"`
}

var priceCache struct {
	sync.Mutex
	at    time.Time
	table map[string]Price
}

/**
 * Prices reads the LiteLLM table ccusage last downloaded into its HTTP cache
 * (~/.cache/ccusage/http-cache/...litellm...model_prices...). The file is the
 * HTTP body after an ETag line, so decoding starts at the first brace.
 */
func Prices() map[string]Price {
	priceCache.Lock()
	defer priceCache.Unlock()
	if priceCache.table != nil && time.Since(priceCache.at) < 10*time.Minute {
		return priceCache.table
	}
	home, _ := os.UserHomeDir()
	matches, _ := filepath.Glob(filepath.Join(home, ".cache", "ccusage", "http-cache", "*litellm*model_prices*"))
	table := map[string]Price{}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if i := bytes.IndexByte(data, '{'); i >= 0 {
			var raw map[string]json.RawMessage
			if json.Unmarshal(data[i:], &raw) == nil {
				for name, entry := range raw {
					var p Price
					if json.Unmarshal(entry, &p) == nil && (p.Input > 0 || p.Output > 0 || p.MaxInput > 0) {
						table[name] = p
					}
				}
			}
		}
	}
	priceCache.table, priceCache.at = table, time.Now()
	return table
}

// Lookup finds a model's price, trying provider-prefixed names too.
func Lookup(table map[string]Price, model, provider string) (Price, bool) {
	for _, name := range []string{model, provider + "/" + model, strings.TrimPrefix(model, provider+"/")} {
		if p, ok := table[name]; ok {
			return p, true
		}
	}
	return Price{}, false
}

// Tokens is a session's total usage, summed over every turn.
type Tokens struct {
	Input, Output, CacheRead, CacheWrite int64
}

// Cost prices a token total.
func (p Price) Cost(t Tokens) float64 {
	return float64(t.Input)*p.Input + float64(t.Output)*p.Output +
		float64(t.CacheRead)*p.CacheRead + float64(t.CacheWrite)*p.CacheWrite
}

// JcodeSessionTokens sums every turn's token usage in a jcode session file.
func JcodeSessionTokens(jcodeDir, sessionID string) (Tokens, string, bool) {
	if strings.ContainsAny(sessionID, "/\\.") {
		return Tokens{}, "", false
	}
	data, err := os.ReadFile(filepath.Join(jcodeDir, "sessions", sessionID+".json"))
	if err != nil {
		return Tokens{}, "", false
	}
	var file struct {
		Model    string `json:"model"`
		Messages []struct {
			TokenUsage *struct {
				Input      int64 `json:"input_tokens"`
				Output     int64 `json:"output_tokens"`
				CacheRead  int64 `json:"cache_read_input_tokens"`
				CacheWrite int64 `json:"cache_creation_input_tokens"`
			} `json:"token_usage"`
		} `json:"messages"`
	}
	if json.Unmarshal(data, &file) != nil {
		return Tokens{}, "", false
	}
	var t Tokens
	for _, m := range file.Messages {
		if u := m.TokenUsage; u != nil {
			t.Input += u.Input
			t.Output += u.Output
			t.CacheRead += u.CacheRead
			t.CacheWrite += u.CacheWrite
		}
	}
	return t, file.Model, true
}

/**
 * JcodeCost is the cost line for a jcode session: "included in plan" on a
 * subscription route, else an estimate from its tokens and the price table.
 */
func JcodeCost(jcodeDir, sessionID string, routes map[string]Route) (*SessionCost, bool) {
	route, known := routes[sessionID]
	if known && route.Plan() {
		return &SessionCost{Plan: true, PlanName: route.PlanName(), Source: "jcode", Models: []string{route.Model}, Priced: true}, true
	}
	tokens, model, ok := JcodeSessionTokens(jcodeDir, sessionID)
	if !ok || (tokens == Tokens{}) {
		return nil, false
	}
	if known && route.Model != "" {
		model = route.Model
	}
	price, found := Lookup(Prices(), model, route.Provider)
	if !found {
		return &SessionCost{Source: "estimate", Models: []string{model}, Priced: false}, true
	}
	return &SessionCost{USD: price.Cost(tokens), Source: "estimate", Models: []string{model}, Priced: true}, true
}
