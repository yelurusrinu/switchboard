package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

const flowA = "flow-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// hubSignIn runs a Mac's sign-in through the fake provider as the given person, and returns the poll response.
func hubSignIn(t *testing.T, srv *Server, h http.Handler, idp *fakeIdP, email, flow string) map[string]any {
	t.Helper()
	idp.overrideClaims = func(c map[string]any) { c["email"] = email; c["sub"] = "sub-" + email }
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/hub/login?flow="+flow+"&device="+url.QueryEscape("Asha's Mac")+"&v=0.1.240", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	idp.nonce = loc.Query().Get("nonce")
	cb := callback(h, loc.Query().Get("state"), "code")
	if cb.Code != http.StatusOK {
		t.Fatalf("callback: %d %s", cb.Code, cb.Body.String())
	}
	return hubPoll(t, h, flow)
}

func hubPoll(t *testing.T, h http.Handler, flow string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/hub/poll", strings.NewReader(`{"flow":"`+flow+`"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func hubGet(h http.Handler, path, token string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-Real-IP", "203.0.113.9")
	req.RemoteAddr = "127.0.0.1:5555"
	h.ServeHTTP(rec, req)
	return rec
}

func hubServer(t *testing.T) (*Server, http.Handler, *fakeIdP) {
	idp := newFakeIdP(t)
	srv, h := ssoServer(t, idp)
	srv.HubDir = t.TempDir()
	srv.HubPublishKey = "publish-key"
	return srv, h, idp
}

func TestHubStrangerAsksAndGetsNothingUntilApproved(t *testing.T) {
	srv, h, idp := hubServer(t)
	// Not on the company domain at all: still only a request, never a token.
	got := hubSignIn(t, srv, h, idp, "stranger@gmail.com", flowA)
	if got["status"] != "requested" || got["token"] != nil {
		t.Fatalf("a stranger: %+v", got)
	}
	if again := hubPoll(t, h, flowA); again["token"] != nil {
		t.Fatalf("polling again gave a token: %+v", again)
	}
	// The request is on the list and in the audit.
	ms, _ := srv.Store.HubMembers(t.Context())
	if len(ms) == 0 || ms[0].Email != "stranger@gmail.com" || ms[0].Status != "requested" {
		t.Fatalf("members: %+v", ms)
	}
	au, _ := srv.Store.HubAuditLog(t.Context(), "stranger@gmail.com", 10)
	var kinds []string
	for _, e := range au {
		kinds = append(kinds, e.Event)
	}
	if !strings.Contains(strings.Join(kinds, ","), "access.requested") || !strings.Contains(strings.Join(kinds, ","), "login") {
		t.Fatalf("audit: %v", kinds)
	}
	// An administrator approves, and the Mac that was waiting is let in on its next poll.
	if err := srv.Store.HubDecide(t.Context(), "stranger@gmail.com", store.HubApproved, "boss@equal.in"); err != nil {
		t.Fatal(err)
	}
	ok := hubPoll(t, h, flowA)
	if ok["status"] != "approved" || ok["token"] == nil || ok["token"] == "" {
		t.Fatalf("after approval: %+v", ok)
	}
	// And the token is given once.
	if third := hubPoll(t, h, flowA); third["token"] != nil {
		t.Fatalf("the token was given twice: %+v", third)
	}
}

func TestHubPullsConfigAndAuditsWhoAndFrom(t *testing.T) {
	srv, h, idp := hubServer(t)
	_ = srv.Store.HubAddMember(t.Context(), "asha@equal.in", "boss")
	got := hubSignIn(t, srv, h, idp, "asha@equal.in", flowA)
	tok, _ := got["token"].(string)
	if tok == "" {
		t.Fatalf("approved person got no token: %+v", got)
	}
	// Nothing published yet.
	if r := hubGet(h, "/api/v1/hub/config", tok); r.Code != http.StatusNotFound {
		t.Fatalf("before publishing: %d", r.Code)
	}
	body := `{"format":"dispatch-setup/1","apps":{"google":{"clientId":"id","clientSecret":"SECRET-VALUE"}}}`
	if err := srv.Store.HubSetConfig(t.Context(), "setup", body, "boss@equal.in"); err != nil {
		t.Fatal(err)
	}
	r := hubGet(h, "/api/v1/hub/config", tok)
	if r.Code != 200 || r.Body.String() != body || r.Header().Get("X-Config-Version") == "" {
		t.Fatalf("pull: %d %q", r.Code, r.Body.String())
	}
	// No token, a wrong token: refused, and the refusal is written down.
	for _, bad := range []string{"", "nope"} {
		if r := hubGet(h, "/api/v1/hub/config", bad); r.Code != http.StatusForbidden {
			t.Fatalf("token %q: %d", bad, r.Code)
		}
	}
	au, _ := srv.Store.HubAuditLog(t.Context(), "asha@equal.in", 20)
	found := false
	for _, e := range au {
		if e.Event == "config.pull" && e.IP == "203.0.113.9" && strings.Contains(e.Detail, "version") && e.DeviceID != "" {
			found = true
		}
		if strings.Contains(e.Detail, "SECRET-VALUE") {
			t.Fatalf("the secret reached the audit log: %+v", e)
		}
	}
	if !found {
		t.Fatalf("no config.pull row with who, address and version: %+v", au)
	}
	// Removing the person ends the Mac: the same token is refused at once.
	_ = srv.Store.HubDecide(t.Context(), "asha@equal.in", store.HubRevoked, "boss@equal.in")
	if r := hubGet(h, "/api/v1/hub/config", tok); r.Code != http.StatusForbidden {
		t.Fatalf("after revoke: %d", r.Code)
	}
}

func TestHubPublishAndUpdateDownload(t *testing.T) {
	srv, h, idp := hubServer(t)
	_ = srv.Store.HubAddMember(t.Context(), "asha@equal.in", "boss")
	tok, _ := hubSignIn(t, srv, h, idp, "asha@equal.in", flowA)["token"].(string)
	put := func(name, key, body string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/v1/hub/publish/"+name, bytes.NewReader([]byte(body)))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := put("Work.Manager_1.tar.gz", "wrong", "x"); c != http.StatusForbidden {
		t.Fatalf("wrong key: %d", c)
	}
	if c := put("Work.Manager_1.tar.gz", "", "x"); c != http.StatusForbidden {
		t.Fatalf("no key: %d", c)
	}
	if c := put("..%2Fescape", "publish-key", "x"); c == http.StatusOK {
		t.Fatalf("path escape accepted")
	}
	if c := put("latest.json", "publish-key", "not json"); c != http.StatusBadRequest {
		t.Fatalf("a bad manifest was accepted: %d", c)
	}
	if c := put("Work.Manager_1.tar.gz", "publish-key", "PACKAGE-BYTES"); c != 200 {
		t.Fatalf("publish: %d", c)
	}
	if c := put("latest.json", "publish-key", `{"version":"1.0.0","platforms":{"darwin-aarch64":{"signature":"s","url":"u"}}}`); c != 200 {
		t.Fatalf("manifest: %d", c)
	}
	if r := hubGet(h, "/api/v1/hub/download/Work.Manager_1.tar.gz", ""); r.Code != http.StatusForbidden {
		t.Fatalf("download without a token: %d", r.Code)
	}
	if r := hubGet(h, "/api/v1/hub/download/Work.Manager_1.tar.gz", tok); r.Code != 200 || r.Body.String() != "PACKAGE-BYTES" {
		t.Fatalf("download: %d %q", r.Code, r.Body.String())
	}
	if r := hubGet(h, "/api/v1/hub/latest.json", tok); r.Code != 200 || !strings.Contains(r.Body.String(), "1.0.0") {
		t.Fatalf("latest.json: %d", r.Code)
	}
	au, _ := srv.Store.HubAuditLog(t.Context(), "", 50)
	var kinds []string
	for _, e := range au {
		kinds = append(kinds, e.Event)
	}
	all := strings.Join(kinds, ",")
	for _, want := range []string{"publish", "publish.refused", "update.download", "update.check"} {
		if !strings.Contains(all, want) {
			t.Errorf("audit lacks %q: %s", want, all)
		}
	}
}

func TestHubIsAbsentOnAMac(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	h := srv.Routes(nil)
	for _, p := range []string{"/api/v1/hub/config", "/api/v1/hub/latest.json"} {
		if r := hubGet(h, p, "x"); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, r.Code)
		}
	}
}

func TestHubFlowIDMustBeLongAndPlain(t *testing.T) {
	_, h, _ := hubServer(t)
	for _, f := range []string{"short", "has space aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "../../etc/passwd/aaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/hub/login?flow="+url.QueryEscape(f), nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q: %d", f, rec.Code)
		}
	}
}
