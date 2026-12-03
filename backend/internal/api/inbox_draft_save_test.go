package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A fake Gmail that records what it is asked, and answers drafts.create.
func fakeGmailForDrafts(t *testing.T) (srv *Server, h http.Handler, posts *[]string, drafts *[]map[string]any) {
	t.Helper()
	var p []string
	var d []map[string]any
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p = append(p, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/drafts" && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			d = append(d, m)
			_, _ = w.Write([]byte(`{"id":"r9","message":{"id":"m9","threadId":"T1"}}`))
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "T1", "messages": []map[string]any{{
				"id": "m1", "threadId": "T1", "labelIds": []string{"INBOX"},
				"payload": map[string]any{"headers": []map[string]string{{"name": "Subject", "value": "SSO?"}, {"name": "From", "value": "Priya <priya@acme.example>"}, {"name": "To", "value": "me@equal.in"}, {"name": "Message-ID", "value": "<p1@acme>"}}},
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)
	inbox.SetGmailBaseForTest(fake.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	s, handler := mcpTestServer(t)
	_ = inbox.SaveTokens(s.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_ = s.Store.PutInboxIntegration(t.Context(), store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	return s, handler, &p, &d
}

func rawOf(t *testing.T, d map[string]any) string {
	t.Helper()
	m := d["message"].(map[string]any)
	b, err := base64.RawURLEncoding.DecodeString(m["raw"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A new email saved as a draft: it goes to drafts.create, and NEVER to send.
func TestComposeSaveKeepsANewEmailAsAGmailDraftAndSendsNothing(t *testing.T) {
	_, h, posts, drafts := fakeGmailForDrafts(t)
	res := do(h, "POST", "/api/v1/inbox/compose-save", "", `{"from":"gmail","to":["priya@acme.example"],"cc":["dan@acme.example"],"subject":"Renewal","text":"Hi Priya, can we talk Friday?"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"saved":true`) || !strings.Contains(res.Body.String(), `"account":"me@equal.in"`) {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(*drafts) != 1 {
		t.Fatalf("expected one draft, got %d (%v)", len(*drafts), *posts)
	}
	raw := rawOf(t, (*drafts)[0])
	for _, want := range []string{"To: <priya@acme.example>", "Cc: <dan@acme.example>", "Subject: Renewal", "can we talk Friday?"} {
		if !strings.Contains(raw, want) {
			t.Errorf("draft lacks %q:\n%s", want, raw)
		}
	}
	assertNothingSent(t, *posts)
}

// A reply saved as a draft lands IN the thread, addressed to the sender, and sends nothing.
func TestReplySaveKeepsAReplyAsADraftInTheThread(t *testing.T) {
	_, h, posts, drafts := fakeGmailForDrafts(t)
	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/reply-save", "", `{"text":"Yes, Q4 works."}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(*drafts) != 1 {
		t.Fatalf("expected one draft, got %d (%v)", len(*drafts), *posts)
	}
	m := (*drafts)[0]["message"].(map[string]any)
	raw := rawOf(t, (*drafts)[0])
	if m["threadId"] != "T1" || !strings.Contains(raw, "In-Reply-To: <p1@acme>") || !strings.Contains(raw, "priya@acme.example") || !strings.Contains(raw, "Yes, Q4 works.") {
		t.Fatalf("not a reply draft in the thread: %v\n%s", m["threadId"], raw)
	}
	assertNothingSent(t, *posts)
}

// Empty things and chat items are refused rather than saved as junk.
func TestDraftSaveRefusesEmptyAndNonEmailItems(t *testing.T) {
	_, h, _, drafts := fakeGmailForDrafts(t)
	if r := do(h, "POST", "/api/v1/inbox/compose-save", "", `{"from":"gmail","to":["a@b.example"],"subject":"","text":""}`); r.Code != http.StatusBadGateway {
		t.Errorf("an empty email: %d", r.Code)
	}
	if r := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/reply-save", "", `{"text":"  "}`); r.Code != http.StatusBadGateway {
		t.Errorf("an empty reply: %d", r.Code)
	}
	if r := do(h, "POST", "/api/v1/inbox/items/slack-dm-D1/reply-save", "", `{"text":"hello"}`); r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "not an email") {
		t.Errorf("a Slack item: %d %s", r.Code, r.Body.String())
	}
	if r := do(h, "POST", "/api/v1/inbox/compose-save", "", `{"from":"slack","to":["a@b.example"],"subject":"x","text":"y"}`); r.Code != http.StatusBadGateway {
		t.Errorf("a chat account: %d", r.Code)
	}
	if len(*drafts) != 0 {
		t.Errorf("nothing should have been saved: %d", len(*drafts))
	}
}

// The tools: Change risk (not Send, so no "sent to someone" confusion), with a clear confirmation.
func TestDraftToolsAreChangesAndSaySoPlainly(t *testing.T) {
	srv, h, _, drafts := fakeGmailForDrafts(t)
	for _, name := range []string{"mail_draft", "inbox_reply_draft"} {
		tool, ok := srv.appTools().Get(name)
		if !ok || tool.Risk != "change" {
			t.Fatalf("%s: found=%v risk=%v", name, ok, tool.Risk)
		}
	}
	res := do(h, "POST", "/api/v1/tools/mail_draft", "", `{"args":{"from":"gmail","to":["priya@acme.example"],"subject":"Renewal","text":"Hi Priya"}}`)
	if !strings.Contains(res.Body.String(), "Saved as a draft in Gmail (me@equal.in). Nothing was sent.") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	res = do(h, "POST", "/api/v1/tools/inbox_reply_draft", "", `{"args":{"id":"gmail-thread-T1","text":"Yes"}}`)
	if !strings.Contains(res.Body.String(), "saved as a draft in Gmail (me@equal.in). Nothing was sent.") || !strings.Contains(res.Body.String(), "priya@acme.example") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(*drafts) != 2 {
		t.Fatalf("two drafts expected, got %d", len(*drafts))
	}
}

// Nothing was sent: no call to a send endpoint. Reading the account's send-as SETTINGS (to find its signature) is not a send,
// though its path contains the word, so the check is on what is called, not on a substring.
func assertNothingSent(t *testing.T, calls []string) {
	t.Helper()
	for _, c := range calls {
		method, path, _ := strings.Cut(c, " ")
		if method != http.MethodGet && (strings.HasSuffix(path, "/send") || strings.Contains(path, "/messages/send") || strings.Contains(path, "/drafts/send")) {
			t.Fatalf("a draft must never send: %v", calls)
		}
		if strings.Contains(path, "send") && !strings.HasPrefix(path, "/settings/sendAs") && !strings.HasSuffix(path, "/send") {
			t.Fatalf("an unexpected send-like call: %v", calls)
		}
	}
}
