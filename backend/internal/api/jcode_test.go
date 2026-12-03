package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func operatorToken(t *testing.T, server *Server) string {
	t.Helper()
	_, token, err := server.Store.CreateUser(t.Context(), "operator", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// These endpoints are the onboarding screen's foundation, so they are tested
// against a Server with no Sessions at all: that is precisely the state the
// Manager is in when jcode is missing and this is the only thing the UI can ask.

func TestJcodeEndpointsRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/jcode/status"},
		{"POST", "/api/v1/jcode/recheck"},
		{"GET", "/api/v1/jcode/auth"},
		{"POST", "/api/v1/jcode/providers/openrouter/api-key"},
		{"DELETE", "/api/v1/jcode/providers/openrouter/api-key"},
	} {
		res := do(handler, c.method, c.path, "", "")
		if res.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", c.method, c.path, res.Code)
		}
	}
}

// Without jcode the Manager still answers, because the screen that explains a
// missing jcode is served by this process. Exiting instead made the one state
// the UI most needed to show the one state it could never reach.
func TestJcodeStatusAnswersWithoutJcode(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "GET", "/api/v1/jcode/status", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body jcodeStatus
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ConnectionState != "DISCONNECTED" {
		t.Errorf("connectionState = %q, want DISCONNECTED", body.ConnectionState)
	}
	if body.Version != "" {
		t.Errorf("version = %q, want it omitted when nothing is known", body.Version)
	}
}

func TestJcodeAuthReportsProviders(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	script := filepath.Join(t.TempDir(), "fake-jcode")
	body := "#!/bin/sh\ncat <<'JSON'\n" +
		`{"any_available":true,"providers":[` +
		`{"id":"claude","display_name":"Anthropic/Claude","status":"available","method":"OAuth","auth_kind":"OAuth","recommended":true},` +
		`{"id":"anthropic-api","display_name":"Anthropic API","status":"not_configured","method":"not configured","auth_kind":"API key","recommended":false}` +
		`]}` + "\nJSON\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	server.AuthStatus = insights.NewAuthStatusFetcher(script)

	res := do(handler, "GET", "/api/v1/jcode/auth", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var report insights.AuthStatusReport
	if err := json.Unmarshal(res.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.AnyAvailable || len(report.Providers) != 2 {
		t.Fatalf("report = %+v", report)
	}
	if report.Providers[1].Status != "not_configured" {
		t.Errorf("second provider = %+v", report.Providers[1])
	}
}

// A jcode that cannot answer must not look like an account with no providers
// configured, which is a different and more alarming claim.
func TestJcodeAuthSaysWhenItCannotAsk(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	server.AuthStatus = insights.NewAuthStatusFetcher("definitely-not-a-real-binary-xyz")

	res := do(handler, "GET", "/api/v1/jcode/auth", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with an explanation", res.Code)
	}
	var body struct {
		Providers    []insights.ProviderAuth `json:"providers"`
		AnyAvailable bool                    `json:"anyAvailable"`
		Error        string                  `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Providers) != 0 || body.AnyAvailable {
		t.Errorf("body = %+v, want an explicitly empty report", body)
	}
	if body.Error == "" {
		t.Error("the reason the list is empty must be stated")
	}
}

// Managing credentials is an administrator's job: an operator can send messages
// but must not be able to replace the account's provider keys.
func TestProviderKeysNeedManageServer(t *testing.T) {
	server, handler := newTestServer(t)
	token := operatorToken(t, server)

	res := do(handler, "POST", "/api/v1/jcode/providers/openrouter/api-key", token, `{"apiKey":"sk-test"}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("POST as operator = %d, want 403", res.Code)
	}
	res = do(handler, "DELETE", "/api/v1/jcode/providers/openrouter/api-key", token, "")
	if res.Code != http.StatusForbidden {
		t.Errorf("DELETE as operator = %d, want 403", res.Code)
	}
}

// An empty key is refused before any harness connection is made, so the failure
// says what is wrong instead of surfacing the bridge's own validation message.
func TestSetProviderKeyRejectsAnEmptyKey(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/jcode/providers/openrouter/api-key", token, `{"apiKey":"   "}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
}
