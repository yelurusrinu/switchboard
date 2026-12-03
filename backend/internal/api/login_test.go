package api

import (
	"net/http"
	"strings"
	"testing"
)

/*
 * Signing a provider in from the browser.
 *
 * The setup screen used to say "Run `jcode login claude` in a terminal, then
 * recheck above", which on a server means an SSH session for the last step
 * that could not be finished from a browser. These cover the parsing and the
 * refusals; the flow itself needs a real provider and a real person.
 */

/*
 * The authorize link has to be picked out of a page of other output.
 *
 * jcode prints the URL, then an explanation, a completion hint that also
 * contains a URL-ish string, an expiry, and a QR code drawn in block
 * characters. Taking the last https line, or assuming the URL is alone, both
 * pick up the wrong thing.
 */
func TestTheAuthURLIsFoundAmongTheRest(t *testing.T) {
	const real = "https://claude.com/cai/oauth/authorize?code=true&client_id=9d1c&state=abc"
	output := real + `
Auth URL printed to stdout.
Complete this login later with ` + "`jcode login --provider claude --callback-url '<url>'`" + `.
This pending login expires at 1788969874210 ms since epoch.
Pending login state saved at /Users/someone/.jcode/pending-login/claude.json
Scan this QR on another device to sign in:

      █▀▀▀▀▀█  ▄▄█▀▀▄█ ▄▄▄█▄█▀█▄ ▄▄▀▄█  ▀▄▄▀▄ █▀██▀ ███
`
	if got := firstAuthURL(output); got != real {
		t.Errorf("firstAuthURL = %q, want the authorize URL", got)
	}
}

// No link means the caller must report a failure, not hand the browser an
// empty address.
func TestNoAuthURLIsReportedAsNone(t *testing.T) {
	for _, output := range []string{
		"",
		"error: provider not recognised",
		// A URL inside prose is not the link: it has neighbours on its line.
		"see https://example.com/docs for help",
	} {
		if got := firstAuthURL(output); got != "" {
			t.Errorf("firstAuthURL(%q) = %q, want empty", output, got)
		}
	}
}

// The provider comes from a fixed list, so nothing from the request can name a
// command. Same rule as the installer.
func TestOnlyKnownProvidersCanBeSignedIn(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	for _, provider := range []string{"bash", "anthropic-api", "..%2fetc", "claude;id", ""} {
		res := do(handler, "POST", "/api/v1/jcode/providers/"+provider+"/login", token, "")
		if res.Code == http.StatusOK {
			t.Errorf("provider %q was accepted", provider)
		}
	}
}

// The list is the allowlist, so it is worth pinning: these are the two
// subscription sign-ins. Everything else takes an API key through the existing
// endpoint, and adding a third here should be a deliberate act.
func TestTheLoginProviderListIsTheTwoSubscriptions(t *testing.T) {
	if len(loginProviders) != 2 {
		t.Fatalf("loginProviders has %d entries, want 2: %v", len(loginProviders), loginProviders)
	}
	for _, want := range []string{"claude", "openai"} {
		if _, ok := loginProviders[want]; !ok {
			t.Errorf("%s is missing", want)
		}
	}
}

// Completing needs something to complete with, and saying which is more use
// than "invalid request".
func TestCompletingNeedsACallbackOrACode(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/jcode/providers/claude/login/complete", token, `{}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "redirected") {
		t.Errorf("the message does not say what to paste: %s", res.Body.String())
	}
}

// Signing a provider in is an administrator's act on the whole machine.
func TestProviderLoginNeedsAToken(t *testing.T) {
	_, handler := newTestServer(t)

	for _, path := range []string{
		"/api/v1/jcode/providers/claude/login",
		"/api/v1/jcode/providers/claude/login/complete",
	} {
		res := do(handler, "POST", path, "", "")
		if res.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, res.Code)
		}
	}
}
