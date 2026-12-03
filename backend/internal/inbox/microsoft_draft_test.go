package inbox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOutlookDraftOpenSaveSendDiscard(t *testing.T) {
	var calls []string
	var patch map[string]any
	var attached []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages/D1":
			if strings.Contains(r.Header.Get("Prefer"), "text") {
				_, _ = w.Write([]byte(`{"id":"D1","isDraft":true,"body":{"contentType":"text","content":"Hello plain"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"D1","subject":"Re: KYC","isDraft":true,"toRecipients":[{"emailAddress":{"name":"Ravi","address":"ravi@hdfc.bank.in"}}],"ccRecipients":[{"emailAddress":{"address":"ops@hdfc.bank.in"}}],"body":{"contentType":"html","content":"<p>Hello <b>html</b></p>"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages/RECEIVED":
			_, _ = w.Write([]byte(`{"id":"RECEIVED","isDraft":false,"body":{"contentType":"text","content":"hi"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages/GONE":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"ErrorItemNotFound","message":"The specified object was not found in the store."}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages/D1/attachments":
			_, _ = w.Write([]byte(`{"value":[{"@odata.type":"#microsoft.graph.fileAttachment","id":"A1","name":"old.pdf","contentType":"application/pdf","size":4},{"@odata.type":"#microsoft.graph.fileAttachment","id":"A2","name":"keep.pdf","contentType":"application/pdf","size":4}]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/me/messages/D1":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &patch)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/me/messages/D1/attachments/A1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/me/messages/D1/attachments":
			var a map[string]any
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &a)
			attached = append(attached, a)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && r.URL.Path == "/me/messages/D1/send":
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodDelete && r.URL.Path == "/me/messages/D1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@moneyone.in", Token: func(context.Context) (string, error) { return "t", nil }}
	ctx := context.Background()

	d, err := m.OutlookDraft(ctx, "D1")
	if err != nil || d.Subject != "Re: KYC" || strings.Join(d.To, "|") != "Ravi <ravi@hdfc.bank.in>" || strings.Join(d.Cc, "|") != "ops@hdfc.bank.in" || d.Text != "Hello plain" || !strings.Contains(d.HTML, "<b>html</b>") || len(d.Files) != 2 {
		t.Fatalf("draft %+v %v", d, err)
	}

	calls = nil
	body := MailBody{Text: "New text", HTML: "<p>New <i>text</i></p>", Keep: []string{"keep.pdf"}, Files: []MailFile{{Name: "new.pdf", Mimetype: "application/pdf", Data: []byte("%PDF")}}}
	if err := m.OutlookSaveDraft(ctx, "D1", body, ReplyRecipients{To: []string{"ravi@hdfc.bank.in"}}, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(calls, ","), "/send") {
		t.Errorf("a save must not send: %v", calls)
	}
	if c := patch["body"].(map[string]any)["content"].(string); c != "<p>New <i>text</i></p>" {
		t.Errorf("body %q", c)
	}
	if !strings.Contains(strings.Join(calls, ","), "DELETE /me/messages/D1/attachments/A1") || strings.Contains(strings.Join(calls, ","), "attachments/A2") {
		t.Errorf("dropped file removed, kept file left: %v", calls)
	}
	if len(attached) != 1 || attached[0]["name"] != "new.pdf" {
		t.Errorf("attached %v", attached)
	}

	calls = nil
	if err := m.OutlookSaveDraft(ctx, "D1", MailBody{Text: "x", Keep: []string{"keep.pdf", "old.pdf"}}, ReplyRecipients{To: []string{"a@b.in"}}, true); err != nil {
		t.Fatal(err)
	}
	if calls[len(calls)-1] != "POST /me/messages/D1/send" {
		t.Errorf("save and send: %v", calls)
	}
	if err := m.OutlookSaveDraft(ctx, "D1", MailBody{Text: "x"}, ReplyRecipients{}, true); err == nil || !strings.Contains(err.Error(), "recipient") {
		t.Errorf("send with nobody: %v", err)
	}

	calls = nil
	if err := m.OutlookSendDraft(ctx, "D1"); err != nil || calls[len(calls)-1] != "POST /me/messages/D1/send" {
		t.Fatalf("send %v %v", calls, err)
	}
	calls = nil
	if err := m.OutlookDeleteDraft(ctx, "D1"); err != nil || calls[len(calls)-1] != "DELETE /me/messages/D1" {
		t.Fatalf("delete %v %v", calls, err)
	}

	// A received message is never deleted or sent through the draft routes; a gone draft says so.
	calls = nil
	for _, f := range []func() error{
		func() error { return m.OutlookDeleteDraft(ctx, "RECEIVED") },
		func() error { return m.OutlookSendDraft(ctx, "RECEIVED") },
		func() error {
			return m.OutlookSaveDraft(ctx, "RECEIVED", MailBody{Text: "x"}, ReplyRecipients{To: []string{"a@b.in"}}, true)
		},
	} {
		if err := f(); err != ErrNotOutlookDraft {
			t.Errorf("received message: %v", err)
		}
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("a non-draft was changed: %v", calls)
		}
	}
	if err := m.OutlookDeleteDraft(ctx, "GONE"); err != ErrNotOutlookDraft {
		t.Errorf("gone: %v", err)
	}
}
