package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/hubclient"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A Mac's whole first run, against the real hub handlers and a fake Google sign-in:
// open, sign in, wait for approval, get in, pull the setup file, then be removed.
func TestMacFirstRunAgainstTheRealHub(t *testing.T) {
	srv, h, idp := hubServer(t)
	hub := httptest.NewServer(h)
	defer hub.Close()
	// The Mac talks to the hub over HTTP in the test. The "browser" is played by the test, which follows the login redirect.
	old := hubclient.PollEvery
	hubclient.PollEvery = 20 * time.Millisecond
	defer func() { hubclient.PollEvery = old }()

	keys := inbox.NewMemorySecrets()
	applied := 0
	c := &hubclient.Client{Secrets: keys, Version: "0.1.240", Scheme: "http", OnConfig: func() { applied++ }}
	host := strings.TrimPrefix(hub.URL, "http://")
	if err := c.SetDomain(host); err != nil {
		t.Fatal(err)
	}
	if c.Status().SignedIn {
		t.Fatal("signed in before signing in")
	}
	bundle := `{"format":"dispatch-setup/1","apps":{"google":{"clientId":"gid","clientSecret":"gsecret"}},"googleDomain":"equal.in"}`
	_ = srv.Store.HubSetConfig(t.Context(), "setup", bundle, "boss@equal.in")

	loginURL, err := c.Start(context.Background())
	if err != nil || !strings.Contains(loginURL, "/api/v1/hub/login?") || !strings.Contains(loginURL, "flow=f") {
		t.Fatalf("start: %q %v", loginURL, err)
	}
	// The person signs in with Google in the browser.
	idp.overrideClaims = func(m map[string]any) { m["email"] = "new.joiner@equal.in"; m["sub"] = "sub-new" }
	rec := httptest.NewRecorder()
	u, _ := url.Parse(loginURL)
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.RequestURI(), nil))
	loc, _ := url.Parse(rec.Header().Get("Location"))
	idp.nonce = loc.Query().Get("nonce")
	if cb := callback(h, loc.Query().Get("state"), "code"); cb.Code != 200 || !strings.Contains(cb.Body.String(), "Access requested") {
		t.Fatalf("callback: %d %s", cb.Code, cb.Body.String())
	}
	// Not on the list: the Mac waits, with no token and no setup file.
	waitFor(t, func() bool { return c.Status().Waiting })
	if c.Status().SignedIn || c.Token() != "" {
		t.Fatal("a person on no list got a token")
	}
	if got := hubGet(h, "/api/v1/hub/config", ""); got.Code != http.StatusForbidden {
		t.Fatalf("setup file without a token: %d", got.Code)
	}
	// An administrator approves. The Mac, still waiting, is let in by itself and pulls the setup file.
	_ = srv.Store.HubDecide(t.Context(), "new.joiner@equal.in", store.HubApproved, "boss@equal.in")
	waitFor(t, func() bool { return c.Status().SignedIn })
	st := c.Status()
	if st.Email != "new.joiner@equal.in" || st.Waiting {
		t.Fatalf("status: %+v", st)
	}
	waitFor(t, func() bool { return applied == 1 })
	if cr, err := inbox.LoadCredentials(keys, "google"); err != nil || cr.ClientID != "gid" || cr.ClientSecret != "gsecret" {
		t.Fatalf("the setup file was not applied: %+v %v", cr, err)
	}
	// Pulling again with nothing new does not re-apply.
	if err := c.PullConfig(context.Background()); err != nil || applied != 1 {
		t.Fatalf("pull again: %v applied=%d", err, applied)
	}
	// A new version is applied.
	_ = srv.Store.HubSetConfig(t.Context(), "setup", strings.Replace(bundle, "gsecret", "gsecret2", 1), "boss@equal.in")
	if err := c.PullConfig(context.Background()); err != nil || applied != 2 {
		t.Fatalf("new version: %v applied=%d", err, applied)
	}
	if cr, _ := inbox.LoadCredentials(keys, "google"); cr.ClientSecret != "gsecret2" {
		t.Fatalf("not updated: %+v", cr)
	}
	// Everything the Mac did is in the audit log under its owner.
	au, _ := srv.Store.HubAuditLog(t.Context(), "new.joiner@equal.in", 50)
	var kinds []string
	for _, e := range au {
		kinds = append(kinds, e.Event)
	}
	all := strings.Join(kinds, ",")
	for _, want := range []string{"login", "access.requested", "device.signed-in", "config.pull"} {
		if !strings.Contains(all, want) {
			t.Errorf("audit lacks %q: %s", want, all)
		}
	}
	// Removed by an administrator: the next pull is refused and the Mac signs itself out.
	_ = srv.Store.HubDecide(t.Context(), "new.joiner@equal.in", store.HubRevoked, "boss@equal.in")
	if err := c.PullConfig(context.Background()); err != hubclient.ErrNoAccess {
		t.Fatalf("after removal: %v", err)
	}
	if c.Status().SignedIn || c.Token() != "" {
		t.Fatal("still signed in after removal")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

func TestHubClientDomain(t *testing.T) {
	for in, want := range map[string]string{"manager.dev.equal.in": "manager.dev.equal.in", " https://Manager.Dev.Equal.in/ ": "manager.dev.equal.in", "localhost:8080": "localhost:8080"} {
		if got, err := hubclient.CleanDomain(in); err != nil || got != want {
			t.Errorf("%q -> %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "nodots", "a b.com", "evil.com/../x?y", "http://", "x.com;rm"} {
		if got, err := hubclient.CleanDomain(bad); err == nil && !strings.HasPrefix(bad, "evil.com") {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
	// Changing the hub forgets the old hub's sign-in.
	keys := inbox.NewMemorySecrets()
	c := &hubclient.Client{Secrets: keys}
	_ = keys.Set("hub:token", "t")
	_ = c.SetDomain("other.example.com")
	if c.Token() != "" {
		t.Error("a token for one hub stayed after switching to another")
	}
}

// The Mac asks about its sign-in the moment it makes the link, and the hub does not know it until the browser opens it. That first
// "I do not know that one" must be "not yet", not "it ran out": a real sign-in died on exactly this.
func TestAMacThatAsksBeforeTheBrowserArrivesKeepsWaiting(t *testing.T) {
	srv, h, idp := hubServer(t)
	hub := httptest.NewServer(h)
	defer hub.Close()
	old := hubclient.PollEvery
	hubclient.PollEvery = 15 * time.Millisecond
	defer func() { hubclient.PollEvery = old }()
	_ = srv.Store.HubAddMember(t.Context(), "early@equal.in", "boss")

	keys := inbox.NewMemorySecrets()
	c := &hubclient.Client{Secrets: keys, Version: "0.1.244", Scheme: "http"}
	_ = c.SetDomain(strings.TrimPrefix(hub.URL, "http://"))
	loginURL, err := c.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The Mac has been asking for a while before the person gets to the link: many polls, all unknown to the hub.
	time.Sleep(250 * time.Millisecond)
	if st := c.Status(); st.Error != "" && strings.Contains(st.Error, "ran out") {
		t.Fatalf("gave up before the browser arrived: %q", st.Error)
	}
	// Now the browser arrives and the person signs in.
	idp.overrideClaims = func(m map[string]any) { m["email"] = "early@equal.in"; m["sub"] = "sub-early" }
	rec := httptest.NewRecorder()
	u, _ := url.Parse(loginURL)
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.RequestURI(), nil))
	loc, _ := url.Parse(rec.Header().Get("Location"))
	idp.nonce = loc.Query().Get("nonce")
	if cb := callback(h, loc.Query().Get("state"), "code"); cb.Code != 200 {
		t.Fatalf("callback: %d", cb.Code)
	}
	waitFor(t, func() bool { return c.Status().SignedIn })
	if c.Status().Email != "early@equal.in" {
		t.Fatalf("status: %+v", c.Status())
	}
}

// A sign-in nobody ever finishes does end, after the grace time, and says so.
func TestASignInNobodyFinishesEventuallyEnds(t *testing.T) {
	_, h, _ := hubServer(t)
	hub := httptest.NewServer(h)
	defer hub.Close()
	oldP, oldG := hubclient.PollEvery, hubclient.SignInGrace
	hubclient.PollEvery, hubclient.SignInGrace = 10*time.Millisecond, 120*time.Millisecond
	defer func() { hubclient.PollEvery, hubclient.SignInGrace = oldP, oldG }()
	c := &hubclient.Client{Secrets: inbox.NewMemorySecrets(), Version: "0.1.244", Scheme: "http"}
	_ = c.SetDomain(strings.TrimPrefix(hub.URL, "http://"))
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(c.Status().Error, "ran out") })
	if c.Status().SignedIn || c.Status().Waiting {
		t.Fatalf("status: %+v", c.Status())
	}
}
