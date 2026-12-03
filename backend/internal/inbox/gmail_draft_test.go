package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGmailDraftEditKeepsItAReplyAndSaves(t *testing.T) {
	var put map[string]any
	sent := ""
	msg := hdrMsg("dm1", "T1", []string{"DRAFT"}, map[string]string{"To": "Priya <priya@acme.example>", "Cc": "dan@acme.example", "Subject": "Re: SSO?", "In-Reply-To": "<p@acme>", "References": "<p@acme>"})
	msg.Payload.MimeType = "text/plain"
	msg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("Yes, Q4\n"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"drafts":[{"id":"rX","message":{"id":"other","threadId":"T9"}},{"id":"r1","message":{"id":"dm1","threadId":"T1"}}]}`))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": msg})
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &put)
			_, _ = w.Write([]byte(`{"id":"r1","message":{"id":"dm2"}}`))
		case r.URL.Path == "/drafts/send":
			b, _ := io.ReadAll(r.Body)
			sent = string(b)
			_, _ = w.Write([]byte(`{"id":"s"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	d, err := g.Draft(context.Background(), "T1", "dm1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Text != "Yes, Q4" || len(d.To) != 1 || len(d.Cc) != 1 || d.DraftID != "r1" {
		t.Fatalf("draft: %+v", d)
	}
	id, err := g.SaveDraft(context.Background(), "T1", "dm1", "me@equal.in", PlainBody("Yes, Q4. Thanks!"), ReplyRecipients{To: []string{"priya@acme.example"}}, false)
	if err != nil || id != "dm2" {
		t.Fatalf("save: %q %v", id, err)
	}
	m := put["message"].(map[string]any)
	raw, _ := base64.RawURLEncoding.DecodeString(m["raw"].(string))
	for _, want := range []string{"In-Reply-To: <p@acme>", "Subject: Re: SSO?", "To: <priya@acme.example>", "Yes, Q4. Thanks!"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("saved draft lacks %q:\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "dan@") || m["threadId"] != "T1" || sent != "" {
		t.Errorf("dropped Cc kept, thread lost, or sent on save: %s %v %q", raw, m["threadId"], sent)
	}
	if _, err := g.SaveDraft(context.Background(), "T1", "dm1", "me@equal.in", PlainBody("go"), ReplyRecipients{To: []string{"priya@acme.example"}}, true); err != nil || !strings.Contains(sent, `"r1"`) {
		t.Fatalf("send: %v %q", err, sent)
	}
	// A thread with no draft says so plainly. (On a thread with exactly one,
	// an unknown message id follows that draft: see TestGmailDraftWithAStaleMessageID.)
	if _, err := g.Draft(context.Background(), "T7", "gone"); err == nil {
		t.Error("a missing draft should say so")
	}
	// Send as it is: no rebuild (no PUT), just drafts.send.
	put, sent = nil, ""
	if err := g.SendDraftAsIs(context.Background(), "T1", "dm1"); err != nil || !strings.Contains(sent, `"r1"`) || put != nil {
		t.Fatalf("send as is: %v %q put=%v", err, sent, put)
	}
}

// Gmail gives a draft a new message id each time it changes, so a screen that
// is a few minutes old holds an old one. With one draft on the thread, reading,
// saving and discarding follow it; sending never guesses; two drafts are
// ambiguous and refused.
func TestGmailDraftWithAStaleMessageID(t *testing.T) {
	msg := hdrMsg("dm-new", "T1", []string{"DRAFT"}, map[string]string{"To": "Priya <priya@acme.example>", "Subject": "Re: SSO?"})
	msg.Payload.MimeType = "text/plain"
	msg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("Yes\n"))
	drafts := `{"drafts":[{"id":"r1","message":{"id":"dm-new","threadId":"T1"}},{"id":"rX","message":{"id":"zz","threadId":"T9"}}]}`
	var deleted, put, sent bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(drafts))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": msg})
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodPut:
			put = true
			_, _ = w.Write([]byte(`{"id":"r1","message":{"id":"dm-newer"}}`))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodDelete:
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/drafts/send":
			sent = true
			_, _ = w.Write([]byte(`{"id":"s"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	ctx := context.Background()

	d, err := g.Draft(ctx, "T1", "dm-old")
	if err != nil || d.DraftID != "r1" || d.MessageID != "dm-new" {
		t.Fatalf("read with a stale id: %+v %v", d, err)
	}
	if id, err := g.SaveDraft(ctx, "T1", "dm-old", "me@equal.in", PlainBody("Yes!"), ReplyRecipients{To: []string{"priya@acme.example"}}, false); err != nil || id != "dm-newer" || !put {
		t.Fatalf("save with a stale id: %q %v put=%v", id, err, put)
	}
	if err := g.DeleteDraft(ctx, "T1", "dm-old"); err != nil || !deleted {
		t.Fatalf("discard with a stale id: %v deleted=%v", err, deleted)
	}
	// Sending never guesses which version you meant.
	if err := g.SendDraftAsIs(ctx, "T1", "dm-old"); err == nil || sent {
		t.Fatalf("send with a stale id must be refused: %v sent=%v", err, sent)
	}
	put = false
	if _, err := g.SaveDraft(ctx, "T1", "dm-old", "me@equal.in", PlainBody("go"), ReplyRecipients{To: []string{"priya@acme.example"}}, true); err == nil || sent || put {
		t.Fatalf("save-and-send with a stale id must be refused: %v sent=%v put=%v", err, sent, put)
	}
	// Two drafts on the thread: which one is meant is unknown.
	drafts = `{"drafts":[{"id":"r1","message":{"id":"dm-new","threadId":"T1"}},{"id":"r2","message":{"id":"dm-2","threadId":"T1"}}]}`
	if _, err := g.Draft(ctx, "T1", "dm-old"); err == nil {
		t.Fatal("two drafts on a thread must not guess")
	}
	if err := g.DeleteDraft(ctx, "T1", "dm-old"); err == nil {
		t.Fatal("discard must not guess between two drafts")
	}
	// And none on the thread is still plainly gone.
	drafts = `{"drafts":[]}`
	if _, err := g.Draft(ctx, "T1", "dm-old"); err == nil || !strings.Contains(err.Error(), "gone from Gmail") {
		t.Fatalf("no draft: %v", err)
	}
}

// The pet reads a thread's draft without knowing its message id (Gmail gives a draft a new one each time it
// changes). One draft on the thread is found; none, or two that cannot be told apart, is ErrDraftGone.
func TestGmailDraftWithNoMessageIDFindsTheOnlyDraftOnTheThread(t *testing.T) {
	msg := hdrMsg("dm9", "T1", []string{"DRAFT"}, map[string]string{"To": "Priya <priya@acme.example>", "Subject": "Re: SSO?"})
	msg.Payload.MimeType = "text/plain"
	msg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("Yes, Q4\n"))
	drafts := `{"drafts":[{"id":"rX","message":{"id":"other","threadId":"T9"}},{"id":"r1","message":{"id":"dm9","threadId":"T1"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(drafts))
		case r.URL.Path == "/drafts/r1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": msg})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	d, err := g.Draft(context.Background(), "T1", "")
	if err != nil || d.Text != "Yes, Q4" || d.DraftID != "r1" {
		t.Fatalf("the only draft on the thread: %+v %v", d, err)
	}
	// None on this thread.
	if _, err := g.Draft(context.Background(), "T404", ""); !errors.Is(err, ErrDraftGone) {
		t.Fatalf("no draft on the thread: %v", err)
	}
	// Two on the thread: which one is meant cannot be told, so it is not guessed.
	drafts = `{"drafts":[{"id":"r1","message":{"id":"dm9","threadId":"T1"}},{"id":"r2","message":{"id":"dm10","threadId":"T1"}}]}`
	if _, err := g.Draft(context.Background(), "T1", ""); !errors.Is(err, ErrDraftGone) {
		t.Fatalf("two drafts on the thread must not be guessed between: %v", err)
	}
}
