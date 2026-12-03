package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// next waits for the next event of a type on a subscription.
func nextEvent(t *testing.T, sub *events.Subscriber, typ string, wait time.Duration) (*events.Envelope, bool) {
	t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case e := <-sub.Events():
			if e.Type == typ {
				return e, true
			}
		case <-deadline:
			return nil, false
		}
	}
}

// A draft the pet (or an agent) saves is made by a tool that runs on the server, not in the page, so the page
// was never told and its lists showed the draft only at their next scheduled refresh (up to 5 minutes). The
// server now says "inbox.changed" after an Inbox tool succeeds, and the page refetches on it.
func TestInboxToolsAnnounceTheChangeAndOthersDoNot(t *testing.T) {
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{{"id": "m1", "threadId": "T1", "labelIds": []string{"INBOX"}, "internalDate": "1790000000000",
				"payload": map[string]any{"headers": []map[string]string{{"name": "From", "value": "Mamta <m@hdfc.bank.in>"}, {"name": "To", "value": "me@x.in"}, {"name": "Subject", "value": "Kit"}, {"name": "Message-ID", "value": "<a@x>"}}}}}})
		default:
			_, _ = io.Copy(io.Discard, r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "draft1"})
		}
	}))
	defer gm.Close()
	inbox.SetGmailBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit", Sender: "Mamta", ExternalID: "m1", SourceTime: time.Now()}}, true)

	sub := srv.Bus.Subscribe(64)
	defer sub.Close()
	// A draft saved by the tool.
	res := do(h, "POST", "/api/v1/tools/inbox_reply_draft", "", `{"args":{"id":"gmail-thread-T1","text":"Dear Mamta, thanks."}}`)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	e, ok := nextEvent(t, sub, "inbox.changed", 2*time.Second)
	if !ok {
		t.Fatal("no inbox.changed after the draft was saved: the page would not refresh")
	}
	if !strings.Contains(string(e.Payload), "inbox_reply_draft") {
		t.Fatalf("payload: %s", e.Payload)
	}
	// A tool that does not touch the Inbox says nothing.
	_ = do(h, "POST", "/api/v1/tools/inbox_list", "", `{"args":{}}`)
	if _, ok := nextEvent(t, sub, "inbox.changed", 300*time.Millisecond); ok {
		t.Fatal("a read-only tool announced a change")
	}
	// A tool that fails says nothing either.
	_ = do(h, "POST", "/api/v1/tools/inbox_reply_draft", "", `{"args":{"id":"gmail-thread-NOPE","text":"x"}}`)
	if _, ok := nextEvent(t, sub, "inbox.changed", 300*time.Millisecond); ok {
		t.Fatal("a failed tool announced a change")
	}
}

// Saving a draft from a tool also reads the account again, so the list's own "Draft" flag follows without
// waiting for the next scheduled sync (the reply route, and a new email's).
func TestSavingADraftSyncsTheAccountAtOnce(t *testing.T) {
	var threadReads atomic.Int32
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/threads" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"threads":[{"id":"T1","historyId":"` + time.Now().Format("150405.000000") + `"}]}`))
		case strings.Contains(r.URL.Path, "/threads/T1"):
			threadReads.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{{"id": "m1", "threadId": "T1", "labelIds": []string{"INBOX"}, "internalDate": "1790000000000",
				"payload": map[string]any{"headers": []map[string]string{{"name": "From", "value": "Mamta <m@hdfc.bank.in>"}, {"name": "To", "value": "me@x.in"}, {"name": "Subject", "value": "Kit"}, {"name": "Message-ID", "value": "<a@x>"}}}}}})
		default:
			_, _ = io.Copy(io.Discard, r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "draft1"})
		}
	}))
	defer gm.Close()
	inbox.SetGmailBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit", Sender: "Mamta", ExternalID: "m1", SourceTime: time.Now()}}, true)
	before := threadReads.Load()

	if res := do(h, "POST", "/api/v1/tools/inbox_reply_draft", "", `{"args":{"id":"gmail-thread-T1","text":"Dear Mamta, thanks."}}`); res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	// The sync runs in the background right after the save: the account is read again promptly.
	deadline := time.Now().Add(15 * time.Second)
	for threadReads.Load() < before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	// One read is the plan for the reply itself; a second is the sync.
	if threadReads.Load() < before+2 {
		t.Fatalf("the account was not read again after the draft was saved (%d reads)", threadReads.Load()-before)
	}
}

// Done from the pet's own window is a plain PATCH on the item, not a tool. The main window was never told, so it kept
// showing the message as waiting until its next read (30 seconds; refocusing does not read). Changing the status now
// says "inbox.changed"; reading a message, or a change that fails, says nothing.
func TestMarkingDoneFromAnotherWindowAnnouncesTheChange(t *testing.T) {
	srv, h := mcpTestServer(t)
	sub := srv.Bus.Subscribe(64)
	defer sub.Close()
	res := do(h, "PATCH", "/api/v1/inbox/items/gmail-thread-t9", "", `{"status":"done"}`)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if _, ok := nextEvent(t, sub, "inbox.changed", 2*time.Second); !ok {
		t.Fatal("no inbox.changed after Done: the main window would keep showing the message as waiting")
	}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	_ = do(h, "PATCH", "/api/v1/inbox/items/gmail-thread-t9", "", `{"status":"snoozed","snoozeUntil":"`+until+`"}`)
	if _, ok := nextEvent(t, sub, "inbox.changed", 2*time.Second); !ok {
		t.Fatal("no inbox.changed after Snooze")
	}
	// Reading it is not a change to what is waiting (and the page that read it already knows).
	_ = do(h, "PATCH", "/api/v1/inbox/items/gmail-thread-t9", "", `{"read":true}`)
	if _, ok := nextEvent(t, sub, "inbox.changed", 300*time.Millisecond); ok {
		t.Fatal("marking read announced a change")
	}
	// A change that fails says nothing.
	_ = do(h, "PATCH", "/api/v1/inbox/items/gmail-thread-NOPE", "", `{"status":"done"}`)
	if _, ok := nextEvent(t, sub, "inbox.changed", 300*time.Millisecond); ok {
		t.Fatal("a failed change announced itself")
	}
}

// The drafts the pet and agents save were plain text: no HTML, so no signature and no logo. Through the real tools, against a fake
// Gmail, a new email and a reply now reach Gmail with an HTML part that carries the account's own signature and its hosted logo.
func TestSavedDraftsReachGmailWithTheSignatureAsHTML(t *testing.T) {
	const sig = `Regards,<br><b>Bhargava</b><br><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4x" width="120">`
	var raws []string
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/settings/sendAs":
			_ = json.NewEncoder(w).Encode(map[string]any{"sendAs": []map[string]any{{"sendAsEmail": "me@x.in", "isDefault": true, "signature": sig}}})
		case strings.Contains(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]any{{"id": "m1", "threadId": "T1", "labelIds": []string{"INBOX"}, "internalDate": "1790000000000",
				"payload": map[string]any{"headers": []map[string]string{{"name": "From", "value": "Mamta <m@hdfc.bank.in>"}, {"name": "To", "value": "me@x.in"}, {"name": "Subject", "value": "Kit"}, {"name": "Message-ID", "value": "<a@x>"}}}}}})
		case r.Method == http.MethodPost && r.URL.Path == "/drafts":
			var b struct {
				Message struct {
					Raw string `json:"raw"`
				} `json:"message"`
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &b)
			dec, _ := base64.RawURLEncoding.DecodeString(b.Message.Raw)
			raws = append(raws, string(dec))
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "draft1"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer gm.Close()
	inbox.SetGmailBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit", Sender: "Mamta", ExternalID: "m1", SourceTime: time.Now()}}, true)

	if res := do(h, "POST", "/api/v1/tools/inbox_reply_draft", "", `{"args":{"id":"gmail-thread-T1","text":"Dear Mamta, thanks."}}`); res.Code != 200 {
		t.Fatalf("reply draft: %d %s", res.Code, res.Body.String())
	}
	if res := do(h, "POST", "/api/v1/tools/mail_draft", "", `{"args":{"from":"gmail","to":["a@b.in"],"subject":"Hello","text":"New note."}}`); res.Code != 200 {
		t.Fatalf("mail draft: %d %s", res.Code, res.Body.String())
	}
	if len(raws) != 2 {
		t.Fatalf("expected two drafts saved, got %d", len(raws))
	}
	for i, raw := range raws {
		if !strings.Contains(raw, "multipart/alternative") || !strings.Contains(raw, "text/html") {
			t.Errorf("draft %d is plain text, no HTML part:\n%s", i, raw)
		}
		// The HTML part is base64: read it back.
		_, after, _ := strings.Cut(raw, "Content-Type: text/html")
		_, enc, _ := strings.Cut(after, "\r\n\r\n")
		enc, _, _ = strings.Cut(enc, "--wm-")
		htmlBytes, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(enc), ""))
		if !strings.Contains(string(htmlBytes), "ci3.googleusercontent.com/mail-sig/AIorK4x") || !strings.Contains(string(htmlBytes), "gmail_signature") {
			t.Errorf("draft %d: the signature and its logo are not in the HTML: %s", i, htmlBytes)
		}
	}
}
