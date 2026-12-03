package insights

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The real shape of `jcode auth status --json`, trimmed to the fields the
// Manager reads plus a few it must ignore. Taken from a live run, because the
// fields are not documented anywhere the Manager can check.
const authStatusFixture = `{
  "any_available": true,
  "providers": [
    {"id":"claude","display_name":"Anthropic/Claude","status":"available",
     "method":"OAuth (account: ` + "`claude-otter`" + `)","health":"readiness: authenticated",
     "credential_source":"jcode-managed file","auth_kind":"OAuth","recommended":true},
    {"id":"anthropic-api","display_name":"Anthropic API","status":"not_configured",
     "method":"not configured","last_refresh":null,"validation":null,
     "auth_kind":"API key","recommended":false}
  ]
}`

func fakeAuthBinary(t *testing.T, body string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-jcode")
	contents := "#!/bin/sh\ncat <<'JSON'\n" + body + "\nJSON\n"
	if err := os.WriteFile(script, []byte(contents), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestAuthStatusGetReadsProviders(t *testing.T) {
	f := &AuthStatusFetcher{Binary: fakeAuthBinary(t, authStatusFixture), TTL: 0}

	report, err := f.Get(context.Background())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !report.AnyAvailable {
		t.Error("anyAvailable was dropped")
	}
	if len(report.Providers) != 2 {
		t.Fatalf("got %d providers, want 2", len(report.Providers))
	}

	claude := report.Providers[0]
	if claude.ID != "claude" || claude.DisplayName != "Anthropic/Claude" {
		t.Errorf("identity not decoded: %+v", claude)
	}
	if claude.Status != "available" {
		t.Errorf("status = %q, want jcode's own word passed through", claude.Status)
	}
	// AuthKind is what decides whether the Manager can offer to configure a
	// provider at all: it can carry a key and cannot run a browser sign-in.
	if claude.AuthKind != "OAuth" {
		t.Errorf("authKind = %q, want OAuth", claude.AuthKind)
	}
	if !claude.Recommended {
		t.Error("recommended was dropped")
	}
	if report.Providers[1].Status != "not_configured" {
		t.Errorf("second provider status = %q", report.Providers[1].Status)
	}
}

// A failing jcode is an error, not an empty report. An empty provider list
// would read as "no provider is configured", which is a different and much more
// alarming claim than "the question could not be asked".
func TestAuthStatusGetFailsLoudly(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-jcode")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &AuthStatusFetcher{Binary: script, TTL: 0}

	if _, err := f.Get(context.Background()); err == nil {
		t.Fatal("a failing jcode must be reported, not smoothed into an empty report")
	}
}

// The cache has to actually stop the command running, or an onboarding screen
// that polls forks a jcode per poll.
func TestAuthStatusGetCachesWithinTTL(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "calls")
	script := filepath.Join(dir, "fake-jcode")
	body := "#!/bin/sh\nprintf x >> " + counter + "\n" +
		"cat <<'JSON'\n" + authStatusFixture + "\nJSON\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	f := NewAuthStatusFetcher(script)
	ctx := context.Background()
	for range 3 {
		if _, err := f.Get(ctx); err != nil {
			t.Fatalf("get: %v", err)
		}
	}

	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 {
		t.Errorf("jcode ran %d times, want 1 within the TTL", len(data))
	}
}
