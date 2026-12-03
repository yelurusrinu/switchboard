package api

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// A reply with nothing in it is refused; a file alone (a screenshot pasted
// into Slack, an attachment on an email) is a message and is not.
func TestInboxReplyFilesAloneAreAMessage(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	const url = "/api/v1/inbox/items/slack-1.1-C1/reply"

	res := do(handler, "POST", url, token, `{"text":"   "}`)
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "Write a message, or attach a file") {
		t.Fatalf("empty: %d %s", res.Code, res.Body.String())
	}
	// A file and no words: past the check (it then fails only because there
	// is no Slack connected in this test, not because it is "empty").
	res = do(handler, "POST", url, token, `{"text":"","files":[{"name":"a.png","mimetype":"image/png","data":"iVBORw0KGgo="}]}`)
	if strings.Contains(res.Body.String(), "Write a message") {
		t.Fatalf("a file alone was refused as empty: %d %s", res.Code, res.Body.String())
	}
}
