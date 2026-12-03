package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A lookalike sender with a disguised link is flagged through the real
// endpoint; the same thread from the real domain with honest links is not.
func TestInboxSafetyEndToEnd(t *testing.T) {
	from := "Accounts <billing@equa1.in>"
	link := `<a href="https://evil.example/pay">equal.in</a>`
	gmail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		html := base64.URLEncoding.EncodeToString([]byte("<p>Pay now: " + link + "</p>"))
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []any{map[string]any{
			"id": "M1", "threadId": "T1", "labelIds": []string{"INBOX"}, "internalDate": "1790000000000",
			"payload": map[string]any{"mimeType": "text/html", "headers": []any{map[string]string{"name": "From", "value": from}}, "body": map[string]any{"data": html}},
		}}})
	}))
	defer gmail.Close()
	defer inbox.UseGmailAPIForTest(gmail.URL)()

	srv, h := newTestServer(t)
	srv.LocalTrust = true
	sec := inbox.NewMemorySecrets()
	_ = inbox.SaveTokens(sec, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: sec, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})

	get := func() string {
		req := httptest.NewRequest("GET", "/api/v1/inbox/items/gmail-thread-T1/safety", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	body := get()
	if !strings.Contains(body, "looks like equal.in") || !strings.Contains(body, "says equal.in goes to evil.example") {
		t.Fatalf("not flagged: %s", body)
	}
	from = "Accounts <billing@equal.in>"
	link = `<a href="https://www.equal.in/pay">equal.in</a>`
	if body := get(); strings.Contains(body, "Careful") || strings.Contains(body, "looks like") {
		t.Fatalf("honest mail flagged: %s", body)
	}
}
