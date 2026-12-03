package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

/*
 * Searching a session's files, and reading one back.
 *
 * The request names came from probing the running bridge: "search_text" takes
 * a "query" and needs the session attached first, and the read request is
 * "read_file" -- read_text, list_dir and stat_file do not exist at all. Those
 * facts are covered in the harness package. What matters here is the shape of
 * the answers a client sees, especially the refusals.
 */

// Only jcode has a bridge to ask. Answering an empty result for the other two
// runtimes would claim their working directories hold no matches, rather than
// that nobody looked.
func TestSearchIsRefusedForCodexSessions(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	sessionID := "test-codex-session"
	server.codex().Adopt(sessionID, t.TempDir(), "", time.Now())

	res := do(handler, "GET", "/api/v1/sessions/"+sessionID+"/search?q=anything", token, "")
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %s", res.Code, res.Body.String())
	}
	if code := errorCodeOf(t, res.Body.Bytes()); code != "UNSUPPORTED_CAPABILITY" {
		t.Errorf("code = %q, want UNSUPPORTED_CAPABILITY", code)
	}
}

func TestReadFileIsRefusedForCodexSessions(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	sessionID := "test-codex-session"
	server.codex().Adopt(sessionID, t.TempDir(), "", time.Now())

	res := do(handler, "GET", "/api/v1/sessions/"+sessionID+"/file?path=README.md", token, "")
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %s", res.Code, res.Body.String())
	}
}

/*
 * An empty search box is the client's problem, not jcode's.
 *
 * Forwarded, the bridge answers "query must not be empty", which surfaces as
 * "jcode rejected the request as invalid" -- a message that reads like a bug
 * in the Manager rather than an empty field. Rejected before the session is
 * even opened, so it also cannot fail for the wrong reason on a session that
 * is not running.
 */
func TestSearchRejectsAnEmptyQueryBeforeAskingJcode(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// The second is whitespace, percent-encoded: a raw space in a request line
	// is not a URL at all, and httptest panics on it rather than 400ing.
	for _, query := range []string{"", "%20%20%20"} {
		res := do(handler, "GET", "/api/v1/sessions/no-such-session/search?q="+query, token, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("query %q: status = %d, want 400: %s", query, res.Code, res.Body.String())
		}
		if code := errorCodeOf(t, res.Body.Bytes()); code != "INVALID_INPUT" {
			t.Errorf("query %q: code = %q, want INVALID_INPUT", query, code)
		}
	}
}

func TestReadFileRejectsAnEmptyPath(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// Whitespace too, percent-encoded. A path of spaces is not a file name,
	// and forwarded it becomes an obscure error from the bridge instead.
	for _, path := range []string{"", "%20%20"} {
		res := do(handler, "GET", "/api/v1/sessions/no-such-session/file?path="+path, token, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("path %q: status = %d, want 400: %s", path, res.Code, res.Body.String())
		}
		if code := errorCodeOf(t, res.Body.Bytes()); code != "INVALID_INPUT" {
			t.Errorf("path %q: code = %q, want INVALID_INPUT", path, code)
		}
	}
}

// Read-only data still needs a token: a working directory's contents are not
// public just because nothing is being written.
func TestSearchAndReadRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	for _, path := range []string{
		"/api/v1/sessions/s1/search?q=x",
		"/api/v1/sessions/s1/file?path=README.md",
	} {
		res := do(handler, "GET", path, "", "")
		if res.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, res.Code)
		}
	}
}

func errorCodeOf(t *testing.T, body []byte) string {
	t.Helper()
	var parsed struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, body)
	}
	return parsed.Error.Code
}

/*
 * An endpoint that does not exist must say so.
 *
 * The SPA fallback is registered at "/", which matched anything not routed
 * above it -- including /api/v1/... . An unknown or renamed API route
 * therefore answered 200 with an HTML body, and a client checking the status
 * code read that as success.
 *
 * Found by observation, not by reading: DELETE on a session returned 200 and
 * deleted nothing, which is how 41 Codex sessions accumulated from a script
 * that believed it was cleaning up after itself.
 */
func TestUnknownAPIRouteIsNotTheSinglePageApp(t *testing.T) {
	_, handler := newTestServer(t)

	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		res := do(handler, method, "/api/v1/definitely/not/a/route", "", "")
		if res.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404 (body: %.80s)", method, res.Code, res.Body.String())
		}
		if ct := res.Header().Get("Content-Type"); !strings.Contains(ct, "json") {
			t.Errorf("%s: content-type = %q, want JSON", method, ct)
		}
	}
}

// The method matters as much as the path: a route that exists for GET but not
// for DELETE must not fall through to the app either.
func TestAKnownPathWithTheWrongMethodIsNotTheSinglePageApp(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "DELETE", "/api/v1/sessions/s1", "", "")
	if res.Code == http.StatusOK {
		t.Fatalf("DELETE on a session answered 200: %.100s", res.Body.String())
	}
}

/*
 * The catch-all must not shadow a route that exists.
 *
 * `mux.HandleFunc("/api/", ...)` returns 404 for unrouted API paths, which is
 * the fix for the SPA fallback answering 200 with HTML. Go's ServeMux prefers
 * the more specific pattern, so registered routes still win -- but that is a
 * property of ServeMux rather than something obvious from reading the file,
 * and getting it wrong would 404 the entire API.
 *
 * Verified against the running server across all 78 registered routes before
 * writing this; the test keeps it true.
 */
func TestTheAPICatchAllDoesNotShadowRealRoutes(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	/*
	 * A representative route per shape: no parameter, one parameter, a nested
	 * path, a query string, and one under a runtime prefix.
	 *
	 * Routes that reach the jcode Sessions service are excluded, not because
	 * they matter less but because newTestServer leaves that field nil and
	 * they panic before the routing question is even asked. The shapes below
	 * are the ones ServeMux would resolve differently, and every one of the 78
	 * registered routes was checked against the running server separately.
	 */
	for _, route := range []struct{ method, path string }{
		{"GET", "/api/v1/sessions"},
		{"GET", "/api/v1/groups"},
		{"GET", "/api/v1/users"},
		{"GET", "/api/v1/projects"},
		{"GET", "/api/v1/usage"},
		{"GET", "/api/v1/sessions/probe/search?q=x"},
		{"GET", "/api/v1/sessions/probe/file?path=README.md"},
		{"GET", "/api/v1/claude/sessions/probe/history"},
		// Not /api/v1/codex/sessions/{id}/history: that route does not exist,
		// and asserting it here failed for the right reason. Codex history is
		// served by the shared /sessions/{id}/history, which dispatches on the
		// runtime. Claude Code does have its own prefixed route, which is why
		// the two look asymmetric.
	} {
		res := do(handler, route.method, route.path, token, "")
		// The status varies: an unknown session is a legitimate 404. What must
		// never appear is the catch-all's own message, which would mean the
		// route was never reached at all.
		if strings.Contains(res.Body.String(), "No such endpoint") {
			t.Errorf("%s %s was shadowed by the /api/ catch-all: %s",
				route.method, route.path, res.Body.String())
		}
	}
}

/*
 * A Manager with no jcode connection must answer, not crash.
 *
 * The desktop app starts before the bridge is reachable, and a Manager running
 * only subprocess runtimes never has one at all. Both handlers dereferenced
 * s.Sessions without checking, so either request took the whole process down.
 *
 * Found by a routing test panicking rather than failing: the established guard
 * on the queue and insights handlers had simply not been copied here.
 */
func TestSearchAndReadAnswerWhenJcodeIsUnreachable(t *testing.T) {
	server, handler := newTestServer(t) // Sessions is nil here, as in a Manager with no bridge
	token := adminToken(t, server)

	for _, path := range []string{
		"/api/v1/sessions/probe/search?q=anything",
		"/api/v1/sessions/probe/file?path=README.md",
	} {
		res := do(handler, "GET", path, token, "")
		if res.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503: %.90s", path, res.Code, res.Body.String())
		}
		if code := errorCodeOf(t, res.Body.Bytes()); code != "SERVER_CONNECTION_FAILED" {
			t.Errorf("%s: code = %q, want SERVER_CONNECTION_FAILED", path, code)
		}
	}
}

/*
 * A page may talk to the server that served it.
 *
 * The origin allowlist is built from the addresses the machine can see. On a
 * cloud instance that is the private IP; the public one is NAT'd in and appears
 * nowhere in the interface list. So the Manager served its own UI over a public
 * address and then refused that page's own asset requests with 403 "This origin
 * is not allowed" -- reported from EC2 as a 403 on /assets/index-*.js, on a page
 * that had loaded fine.
 *
 * Comparing Origin against the Host the browser actually used costs nothing in
 * safety: a hostile page has a different origin by definition.
 */
func TestAPageMayTalkToTheServerThatServedIt(t *testing.T) {
	for _, host := range []string{
		"13.234.29.200:7777", // a public IP the server cannot enumerate
		"manager.example.com",
		"172.31.5.20:7777",
	} {
		for _, scheme := range []string{"http://", "https://"} {
			if !sameOrigin(scheme+host, host) {
				t.Errorf("same-origin %s%s to Host %s was refused", scheme, host, host)
			}
		}
	}
}

func TestADifferentOriginIsStillRefused(t *testing.T) {
	const host = "13.234.29.200:7777"
	for _, origin := range []string{
		"http://evil.example.com",
		// The same address on another port is a different origin, and the one
		// most likely to be waved through by a sloppy prefix comparison.
		"http://13.234.29.200:9999",
		"http://13.234.29.200",
		// A prefix match would accept this; it is a different host.
		"http://13.234.29.200:7777.evil.com",
		"",
	} {
		if sameOrigin(origin, host) {
			t.Errorf("origin %q was accepted against Host %s", origin, host)
		}
	}
}

// No Host means nothing to compare against, so nothing may match.
func TestSameOriginNeedsAHost(t *testing.T) {
	if sameOrigin("http://anything", "") {
		t.Error("an empty Host accepted an origin")
	}
}
