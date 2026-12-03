package inbox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGoogleAppOverridesStoredGmailCredentials(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "google", Credentials{ClientID: "stored", ClientSecret: "s"})
	_ = SaveCredentials(sec, "slack", Credentials{ClientID: "slack-app", ClientSecret: "s"})
	if c, _ := LoadCredentials(sec, "google"); c.ClientID != "stored" {
		t.Fatalf("unset override changed creds: %+v", c)
	}
	GoogleApp = Credentials{ClientID: "ours", ClientSecret: "placeholder"}
	defer func() { GoogleApp = Credentials{} }()
	if c, _ := CredentialsFor(sec, "google", "gmail"); c.ClientID != "ours" {
		t.Fatalf("gmail creds = %+v, want the env app", c)
	}
	if c, _ := LoadCredentials(sec, "slack"); c.ClientID != "slack-app" {
		t.Fatalf("slack creds changed: %+v", c)
	}
	if c, err := LoadCredentials(NewMemorySecrets(), "google"); err != nil || c.ClientID != "ours" {
		t.Fatalf("env app not used when nothing is stored: %+v %v", c, err)
	}
}

func TestPublicRedirectBaseServesCallbackOnMainServer(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "google", Credentials{ClientID: "c", ClientSecret: "s"})
	o := &OAuth{Secrets: sec, RedirectBase: "https://35-244-49-171.sslip.io/"}
	if o.listens() {
		t.Fatal("a public base must not open a loopback listener")
	}
	consent, err := o.Start("gmail")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(consent)
	if got := u.Query().Get("redirect_uri"); got != "https://35-244-49-171.sslip.io/api/oauth/gmail/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
	if o.pending == nil || o.pending.srv != nil {
		t.Fatal("pending connect should exist without a listener")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/oauth/{source}/callback", o.HandleCallback)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/oauth/gmail/callback?state=wrong&code=x", nil))
	if !strings.Contains(rec.Body.String(), "expired or was used twice") || o.pending == nil {
		t.Fatalf("wrong state: %q, pending kept = %v", rec.Body.String(), o.pending != nil)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/oauth/slack/callback?state=x", nil))
	if !strings.Contains(rec.Body.String(), "no sign-in is in progress") {
		t.Fatalf("other source: %q", rec.Body.String())
	}
	o.mu.Lock()
	o.stopLocked()
	o.mu.Unlock()

	local := &OAuth{RedirectBase: "http://localhost:3001"}
	if !local.listens() || !(&OAuth{}).listens() {
		t.Fatal("loopback bases keep their listener")
	}
}
