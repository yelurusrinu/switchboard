package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The Drafts list: every unsent draft from the mail accounts, newest first,
// read from Gmail's DRAFT label; each row marked as a draft and kept so it
// opens like any thread.
func TestInboxDraftsListsEveryDraftNewestFirst(t *testing.T) {
	srv, h := mcpTestServer(t)
	var asked []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/threads":
			_, _ = w.Write([]byte(`{"threads":[{"id":"old","historyId":"1"},{"id":"new","historyId":"2"}]}`))
		case strings.HasPrefix(r.URL.Path, "/threads/"):
			id := strings.TrimPrefix(r.URL.Path, "/threads/")
			at := map[string]string{"old": "1790000000000", "new": "1790500000000"}[id]
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{{
				"id": "m-" + id, "threadId": id, "labelIds": []string{"DRAFT"}, "internalDate": at, "snippet": "Hi Simon, " + id,
				"payload": map[string]any{"headers": []map[string]string{{"name": "Subject", "value": "Re: pendency " + id}, {"name": "From", "value": "me@equal.in"}, {"name": "To", "value": "Simon <simon@equal.in>"}}},
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	inbox.SetGmailBaseForTest(fake.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = srv.Store.PutInboxIntegration(t.Context(), store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})

	// A read made earlier for the "new" thread (the thread must be kept first, so list once).
	_ = do(h, http.MethodGet, "/api/v1/inbox/drafts", "", "")
	if err := srv.Store.PutInboxTriage(t.Context(), store.InboxTriage{ItemID: "gmail-thread-new", Covers: "x", Ask: "Reply to Simon", Urgency: "normal", ForMe: true, Suggestion: "reply"}); err != nil {
		t.Fatal(err)
	}
	res := do(h, http.MethodGet, "/api/v1/inbox/drafts", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("drafts: %d %s", res.Code, res.Body.String())
	}
	var out struct {
		Items  []store.InboxItem  `json:"items"`
		Errors map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if len(out.Items) != 2 || out.Items[0].ID != "gmail-thread-new" || out.Items[1].ID != "gmail-thread-old" {
		t.Fatalf("want new then old, got %+v", out.Items)
	}
	if out.Items[0].Triage == nil || out.Items[0].Triage.Ask != "Reply to Simon" {
		t.Fatalf("the earlier AI read did not travel with the draft: %+v", out.Items[0].Triage)
	}
	if out.Items[1].Triage != nil {
		t.Fatalf("a thread with no read should carry none: %+v", out.Items[1].Triage)
	}
	for _, it := range out.Items {
		if !it.HasDraft {
			t.Fatalf("%s not marked as a draft", it.ID)
		}
		if _, err := srv.Store.InboxItem(t.Context(), it.ID); err != nil {
			t.Fatalf("%s not kept: %v", it.ID, err)
		}
	}
	if !strings.Contains(strings.Join(asked, "\n"), "labelIds=DRAFT") {
		t.Fatalf("did not read the DRAFT label:\n%s", strings.Join(asked, "\n"))
	}
	if len(out.Errors) != 0 {
		t.Fatalf("errors: %v", out.Errors)
	}
}

// An account that cannot be read is named; the list still answers.
func TestInboxDraftsNamesAnAccountItCannotRead(t *testing.T) {
	srv, h := mcpTestServer(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fake.Close()
	inbox.SetGmailBaseForTest(fake.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = srv.Store.PutInboxIntegration(t.Context(), store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	res := do(h, http.MethodGet, "/api/v1/inbox/drafts", "", "")
	var out struct {
		Items  []store.InboxItem  `json:"items"`
		Errors map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || out.Items == nil || len(out.Items) != 0 || out.Errors["gmail"] == "" {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
}
