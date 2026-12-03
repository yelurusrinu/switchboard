package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The one rule: local trust only on loopback.
 *
 * This decides whether a Manager can be used with no password at all, so the
 * interesting cases are the ones where a mistake exposes an unauthenticated
 * server to the network. Each of those is listed explicitly rather than left to
 * a general "anything else is false", because a table you can read is the point.
 */
func TestLoopbackOnly(t *testing.T) {
	local := []struct {
		addr string
		why  string
	}{
		{"127.0.0.1:7777", "what the desktop app actually binds"},
		{"127.0.0.1:0", "port zero: the app asks the kernel for a free one"},
		{"127.0.0.53:7777", "all of 127.0.0.0/8 is loopback, not just .1"},
		{"[::1]:7777", "IPv6 loopback, bracketed as a listen address must be"},
		{"localhost:7777", "the spelling people write by hand"},
		{"127.0.0.1", "no port: still unambiguously this machine"},
		// A bare "::1" is not a listen address anyone writes, but it does parse
		// as loopback and answering true is correct. Listed here rather than
		// among the refusals, where an earlier draft of this test wrongly put
		// it: the test was wrong, not the code.
		{"::1", "bare IPv6 loopback still parses as loopback"},
	}
	for _, c := range local {
		if !LoopbackOnly(c.addr) {
			t.Errorf("LoopbackOnly(%q) = false, want true: %s", c.addr, c.why)
		}
	}

	remote := []struct {
		addr string
		why  string
	}{
		{"0.0.0.0:7777", "every interface: the classic way to expose a local tool"},
		{":7777", "the same thing, and the easiest to mistake for local"},
		{"", "no address at all means every interface"},
		{"[::]:7777", "IPv6 wildcard"},
		{"192.168.1.10:7777", "a LAN address is reachable by the whole network"},
		{"10.0.0.5:7777", "private is not the same as local"},
		{"172.16.0.1:7777", "nor is this"},
		{"203.0.113.10:7777", "a public address"},
		{"example.com:7777", "a hostname would mean trusting DNS for a security decision"},
		{"not an address", "unparseable: refuse rather than guess"},
	}
	for _, c := range remote {
		if LoopbackOnly(c.addr) {
			t.Errorf("LoopbackOnly(%q) = true, want false: %s", c.addr, c.why)
		}
	}
}

/**
 * The failure that matters is asymmetric.
 *
 * Refusing local trust on a loopback bind costs a login screen. Granting it on
 * a routable one puts an unauthenticated Manager on the network, and through it
 * every agent session and working directory on the machine. So anything not
 * provably loopback answers false, and this pins that direction rather than
 * leaving it to the reader of the table above.
 */
func TestLoopbackOnlyRefusesWhatItCannotProve(t *testing.T) {
	unprovable := []string{
		"host with spaces:7777",
		"999.999.999.999:7777",
		"127.0.0.1:not-a-port:extra",
	}
	for _, addr := range unprovable {
		if LoopbackOnly(addr) {
			t.Errorf("LoopbackOnly(%q) = true; an address it cannot parse must not be trusted", addr)
		}
	}
}

/**
 * With local trust, the API answers without a token.
 *
 * This is the whole point of the mode: the desktop app never shows a sign-in
 * screen, so no request it makes carries an Authorization header.
 */
func TestLocalTrustServesWithoutAToken(t *testing.T) {
	server, handler := newTestServer(t)
	server.LocalTrust = true

	res := do(handler, "GET", "/api/v1/me", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /me with no token = %d, want 200, body %s", res.Code, res.Body.String())
	}

	var me struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	// A synthetic identity, never a database row: an account created for this
	// would outlive the mode and could be signed into from the network.
	if me.ID != "local-trust" {
		t.Errorf("local user id = %q, want the obviously-synthetic one", me.ID)
	}
	if me.Name == "" {
		t.Error("the local user has no name; the profile menu would render a blank")
	}
	/**
	 * The owner, not merely an administrator.
	 *
	 * This asserted RoleAdmin until sessions became private. There is one
	 * person here and they own the machine — the database, the provider
	 * credentials and every session file are already theirs — and an ordinary
	 * admin now sees only sessions they created. The desktop app records no
	 * creator, because there is no account to record, so anything less than
	 * super admin means it lists nothing at all.
	 */
	if me.Role != store.RoleSuperAdmin {
		t.Errorf("local role = %q; the person at the machine owns it, and private sessions "+
			"mean a lesser role would hide their own work from them", me.Role)
	}

	if count, err := server.Store.UserCount(t.Context()); err != nil || count != 0 {
		t.Errorf("local trust created %d accounts (err %v); it must leave no user behind", count, err)
	}
}

// A stale header from a previous web session must not turn into a 401 on a
// desktop app that never asks for one, which is why the mode is checked before
// the token rather than as a fallback after it.
func TestLocalTrustIgnoresAnInvalidToken(t *testing.T) {
	server, handler := newTestServer(t)
	server.LocalTrust = true

	res := do(handler, "GET", "/api/v1/me", "not-a-real-token", "")
	if res.Code != http.StatusOK {
		t.Errorf("GET /me with a stale token = %d, want 200", res.Code)
	}
}

// Without the mode, nothing changes: the web deployment still needs a password,
// because there the account boundary is all that stands between a session and
// the network.
func TestWithoutLocalTrustAuthenticationIsStillRequired(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "GET", "/api/v1/me", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Errorf("GET /me with no token = %d, want 401", res.Code)
	}
}

/**
 * The first screen has to know, without guessing.
 *
 * The UI would otherwise probe an authenticated route and read a 200 as
 * permission, which infers the answer instead of asking for it.
 */
func TestBootstrapReportsLocalTrust(t *testing.T) {
	server, handler := newTestServer(t)

	read := func() bool {
		res := do(handler, "GET", "/api/v1/bootstrap", "", "")
		if res.Code != http.StatusOK {
			t.Fatalf("GET /bootstrap = %d", res.Code)
		}
		var body struct {
			LocalTrust bool `json:"localTrust"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.LocalTrust
	}

	if read() {
		t.Error("a plain server reported local trust; the web build must ask for a password")
	}
	server.LocalTrust = true
	if !read() {
		t.Error("a local-trust server did not say so, so the app would show a sign-in screen")
	}
}

/*
The event socket honours local trust too.

It authenticates itself rather than going through the middleware every HTTP
route uses, so when local trust was added this handler was simply not taught
about it. The symptom is not an error anyone would report as an auth problem:
HTTP calls all succeed, the turn runs, events are published, and the transcript
never streams because nothing is listening.

Asserted as "not 401" rather than as a successful upgrade, because httptest's
recorder cannot hijack a connection: reaching the upgrade at all is the part
this is about.
*/
func TestLocalTrustAllowsTheEventSocket(t *testing.T) {
	server, handler := newTestServer(t)
	server.LocalTrust = true

	res := do(handler, "GET", "/ws", "", "")
	if res.Code == http.StatusUnauthorized {
		t.Fatal("the desktop app carries no token, so a 401 here means it can never stream")
	}
}

// And without local trust the socket still demands one.
func TestWithoutLocalTrustTheEventSocketStillNeedsAToken(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "GET", "/ws", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("no token and no local trust = %d, want 401", res.Code)
	}
}
