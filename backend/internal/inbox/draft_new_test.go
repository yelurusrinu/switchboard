package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Outlook: a reply kept as a draft is Graph's own reply-all draft with only our text in it
// (never the quoted thread, which made long threads too long to save), and is NEVER sent. A new email is a plain draft message.
func TestOutlookReplyDraftIsSavedNeverSent(t *testing.T) {
	var calls []string
	var patch map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages":
			_, _ = w.Write([]byte(`{"value":[{"id":"m1","subject":"KYC","receivedDateTime":"2026-10-01T10:00:00Z","from":{"emailAddress":{"name":"Ravi","address":"ravi@hdfc.bank.in"}},"toRecipients":[{"emailAddress":{"address":"me@moneyone.in"}}]}]}`))
		case r.URL.Path == "/me/messages/m1/createReplyAll":
			_, _ = w.Write([]byte(`{"id":"D1","body":{"content":"<div>quoted thread</div>"},"toRecipients":[{"emailAddress":{"name":"Ravi","address":"ravi@hdfc.bank.in"}}]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/me/messages/D1":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &patch)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@moneyone.in", Token: func(context.Context) (string, error) { return "t", nil }}
	to, err := m.OutlookSaveReplyDraft(context.Background(), "C1", MailBody{Text: "Done.\nWill share the file."})
	if err != nil || len(to) != 1 || !strings.Contains(to[0], "ravi@hdfc.bank.in") {
		t.Fatalf("%v %v", to, err)
	}
	content := patch["body"].(map[string]any)["content"].(string)
	if content != "Done.<br>Will share the file." {
		t.Fatalf("the saved draft must hold only our text, not the quoted thread: %q", content)
	}
	if strings.Contains(content, "quoted thread") {
		t.Fatalf("the quoted thread was kept: %q", content)
	}
	for _, c := range calls {
		if strings.Contains(c, "/send") || strings.HasSuffix(c, "/replyAll") || strings.Contains(c, "sendMail") {
			t.Fatalf("a draft must never send: %v", calls)
		}
	}
}

// A draft that cannot be completed is deleted, not left half-made in Drafts.
func TestOutlookReplyDraftIsRemovedIfItCannotBeCompleted(t *testing.T) {
	var deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages":
			_, _ = w.Write([]byte(`{"value":[{"id":"m1","subject":"KYC","receivedDateTime":"2026-10-01T10:00:00Z","from":{"emailAddress":{"address":"ravi@hdfc.bank.in"}}}]}`))
		case r.URL.Path == "/me/messages/m1/createReplyAll":
			_, _ = w.Write([]byte(`{"id":"D1","body":{"content":"x"}}`))
		case r.Method == http.MethodPatch:
			w.WriteHeader(http.StatusInternalServerError)
		case r.Method == http.MethodDelete && r.URL.Path == "/me/messages/D1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@moneyone.in", Token: func(context.Context) (string, error) { return "t", nil }}
	if _, err := m.OutlookSaveReplyDraft(context.Background(), "C1", MailBody{Text: "hi"}); err == nil || !deleted {
		t.Fatalf("err=%v deleted=%v: the half-made draft should be removed", err, deleted)
	}
}

// Without Mail.ReadWrite, Outlook refuses; the person is told what to do, not shown a raw 403.
func TestDraftScopeErrorExplainsTheMissingPermission(t *testing.T) {
	err := draftScopeError(errForbidden)
	if err == nil || !strings.Contains(err.Error(), "Mail.ReadWrite") || !strings.Contains(err.Error(), "send it instead") {
		t.Fatalf("%v", err)
	}
	other := errors.New("boom")
	if draftScopeError(other) != other {
		t.Error("other errors pass through unchanged")
	}
	if draftScopeError(nil) != nil {
		t.Error("no error stays no error")
	}
}
