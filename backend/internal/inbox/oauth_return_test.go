package inbox

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Connecting Google, Slack or Teams ends in the browser; in the Mac app the
// last page sends you back to the app (dispatch://inbox), not to a tab.
func TestOAuthDonePageOpensTheApp(t *testing.T) {
	p := &pendingConnect{source: "slack", conn: "slack", state: "st", result: make(chan error, 1)}

	// A failure still says why, with a button back to the app, and does not
	// leave on its own.
	o := &OAuth{After: "http://127.0.0.1:7788/inbox", AppLink: "dispatch://inbox"}
	w := httptest.NewRecorder()
	o.handleCallback(w, httptest.NewRequest(http.MethodGet, "/api/oauth/slack/callback?state=st&error=access_denied&error_description=no", nil), p, Credentials{})
	body := w.Body.String()
	if !strings.Contains(body, `href="dispatch://inbox"`) || strings.Contains(body, "location.href") || strings.Contains(body, "127.0.0.1:7788") {
		t.Fatalf("failure page: %s", body)
	}

	// In a browser (no app): the old link to the web Inbox.
	o = &OAuth{After: "http://127.0.0.1:7788/inbox"}
	w = httptest.NewRecorder()
	p2 := &pendingConnect{source: "slack", conn: "slack", state: "st", result: make(chan error, 1)}
	o.handleCallback(w, httptest.NewRequest(http.MethodGet, "/api/oauth/slack/callback?state=st&error=access_denied", nil), p2, Credentials{})
	if !strings.Contains(w.Body.String(), `href="http://127.0.0.1:7788/inbox"`) || strings.Contains(w.Body.String(), "dispatch://") {
		t.Fatalf("browser page: %s", w.Body.String())
	}
}

// The success page: straight to the app, then the tab closes itself.
func TestOAuthSuccessGoesStraightBack(t *testing.T) {
	o := &OAuth{AppLink: "dispatch://inbox"}
	w := httptest.NewRecorder()
	o.respondDone(w, nil)
	body := w.Body.String()
	if !strings.Contains(body, `location.href="dispatch://inbox"`) || !strings.Contains(body, "window.close") || !strings.Contains(body, "Taking you back to Dispatch") {
		t.Fatalf("success page: %s", body)
	}
}
