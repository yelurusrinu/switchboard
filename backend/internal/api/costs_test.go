package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/costs"
)

// Daily totals come from ccusage; an unavailable ccusage is a quiet absence.
func TestDailyCostsFromCcusage(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stub := filepath.Join(t.TempDir(), "ccusage")
	_ = os.WriteFile(stub, []byte(`#!/bin/sh
echo '{"daily":[{"period":"2026-09-26","totalCost":1.25,"metadata":{"agents":["codex"]}}],"totals":{}}'
`), 0o755)
	srv.CostRunner = &costs.Runner{Command: []string{stub}}
	res := do(handler, "GET", "/api/v1/costs/daily", token, "")
	var out struct {
		Days      []costs.Day
		Available bool
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || !out.Available || len(out.Days) != 1 || out.Days[0].USD != 1.25 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}

	broken := filepath.Join(t.TempDir(), "ccusage")
	_ = os.WriteFile(broken, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	srv.CostRunner = &costs.Runner{Command: []string{broken}}
	res = do(handler, "GET", "/api/v1/costs/daily", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || out.Available {
		t.Fatalf("unavailable ccusage must be a quiet 200: %d %s", res.Code, res.Body.String())
	}
}
