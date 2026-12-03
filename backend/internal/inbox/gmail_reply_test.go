package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hdrMsg(id, thread string, labels []string, headers map[string]string) gmailMessage {
	m := gmailMessage{ID: id, ThreadID: thread, LabelIDs: labels}
	for k, v := range headers {
		m.Payload.Headers = append(m.Payload.Headers, gmailHeader{Name: k, Value: v})
	}
	return m
}

func TestPlanGmailReplyIsThreadedReplyAllWithoutMe(t *testing.T) {
	msgs := []gmailMessage{
		hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Rajvi <rajvi@hdfc.bank.in>", "To": "Me <me@equal.in>, Support <support@equal.in>", "Cc": "Sunil <sunil@hdfc.bank.in>", "Subject": "PAN failed", "Message-ID": "<a@hdfc>"}),
		hdrMsg("m2", "T1", []string{"SENT"}, map[string]string{"From": "Me <me@equal.in>", "To": "rajvi@hdfc.bank.in", "Subject": "Re: PAN failed", "Message-ID": "<b@equal>", "References": "<a@hdfc>"}),
		hdrMsg("m3", "T1", []string{"INBOX"}, map[string]string{"From": "Sunil <sunil@hdfc.bank.in>", "To": "Me <me@equal.in>", "Cc": "Rajvi <rajvi@hdfc.bank.in>, support@equal.in", "Subject": "Re: PAN failed", "Message-ID": "<c@hdfc>", "References": "<a@hdfc> <b@equal>"}),
	}
	p, err := planGmailReply(msgs, "ME@equal.in")
	if err != nil {
		t.Fatal(err)
	}
	// Answers the newest message from someone else (Sunil), to all but me.
	if p.InReplyTo != "<c@hdfc>" || p.References != "<a@hdfc> <b@equal> <c@hdfc>" || p.ThreadID != "T1" {
		t.Fatalf("threading: %+v", p)
	}
	all := strings.Join(append(append([]string{}, p.To...), p.Cc...), " ")
	if strings.Contains(strings.ToLower(all), "me@equal.in") {
		t.Errorf("replied to myself: %s", all)
	}
	if len(p.To) != 1 || !strings.Contains(p.To[0], "sunil@hdfc.bank.in") || !strings.Contains(all, "rajvi@hdfc.bank.in") || !strings.Contains(all, "support@equal.in") {
		t.Errorf("recipients: to=%v cc=%v", p.To, p.Cc)
	}
	if p.Subject != "Re: PAN failed" {
		t.Errorf("subject: %q", p.Subject)
	}
}

func TestGmailReplySendsRawOnTheThread(t *testing.T) {
	var sent map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{
				hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "me@equal.in", "Subject": "SSO?", "Message-ID": "<p@acme>"}),
			}})
		case r.URL.Path == "/messages/send" && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &sent)
			_, _ = w.Write([]byte(`{"id":"new","threadId":"T1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", PlainBody("Yes, Q4.\nThanks")); err != nil {
		t.Fatal(err)
	}
	if sent["threadId"] != "T1" {
		t.Fatalf("threadId: %v", sent)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sent["raw"])
	msg := string(raw)
	for _, want := range []string{"To: \"Priya\" <priya@acme.example>", "In-Reply-To: <p@acme>", "Subject: Re: SSO?", "From: me@equal.in", "\r\n\r\nYes, Q4.\r\nThanks"} {
		if !strings.Contains(msg, want) {
			t.Errorf("raw message lacks %q:\n%s", want, msg)
		}
	}
}

func TestGmailReplyToEditedRecipients(t *testing.T) {
	var sent map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{
				hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "me@equal.in", "Cc": "Dan <dan@acme.example>", "Subject": "SSO?", "Message-ID": "<p@acme>"}),
			}})
		case r.URL.Path == "/messages/send":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &sent)
			_, _ = w.Write([]byte(`{"id":"n"}`))
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	plan, _ := g.PlanReply(context.Background(), "T1", "me@equal.in")
	if len(plan.To) != 1 || len(plan.Cc) != 1 {
		t.Fatalf("default plan: %+v", plan)
	}
	// Drop Dan, add Venkat on Cc, a duplicate and junk are ignored.
	p, err := g.Reply(context.Background(), "T1", "me@equal.in", PlainBody("ok"), ReplyRecipients{To: []string{"Priya <priya@acme.example>", "priya@acme.example"}, Cc: []string{"venkat@equal.in", "not an address"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sent["raw"])
	msg := string(raw)
	if strings.Contains(msg, "dan@acme.example") || !strings.Contains(msg, "Cc: <venkat@equal.in>") || !strings.Contains(msg, "In-Reply-To: <p@acme>") || len(p.To) != 1 {
		t.Errorf("edited recipients not honoured:\n%s\nplan %+v", msg, p)
	}
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", PlainBody("ok"), ReplyRecipients{}); err == nil {
		t.Error("an empty list must be refused")
	}
}

func TestGmailReplyCarriesChosenThreadFiles(t *testing.T) {
	var sent map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{
				hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "me@equal.in", "Subject": "Contract", "Message-ID": "<p@acme>"}),
			}})
		case r.URL.Path == "/messages/m1/attachments/A1":
			_ = json.NewEncoder(w).Encode(map[string]string{"data": base64.URLEncoding.EncodeToString([]byte("%PDF-contract"))})
		case r.URL.Path == "/settings/sendAs":
			_, _ = w.Write([]byte(`{"sendAs":[{"sendAsEmail":"me@equal.in","isDefault":true,"displayName":"Me Myself"}]}`))
		case r.URL.Path == "/messages/send":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &sent)
			_, _ = w.Write([]byte(`{"id":"n"}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	body := PlainBody("Adding legal, with the contract.")
	body.FromThread = []ThreadFile{{MessageID: "m1", AttachmentID: "A1", Name: "contract.pdf", Mimetype: "application/pdf"}}
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", body, ReplyRecipients{To: []string{"priya@acme.example", "legal@acme.example"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sent["raw"])
	msg := string(raw)
	if !strings.Contains(msg, `filename="contract.pdf"`) || !strings.Contains(msg, base64.StdEncoding.EncodeToString([]byte("%PDF-contract"))) || !strings.Contains(msg, "legal@acme.example") {
		t.Fatalf("reply lacks the thread's file or the new recipient:\n%s", msg)
	}
}

// ── the earlier emails under a reply ──

func textMsg(id, thread string, labels []string, headers map[string]string, text string) gmailMessage {
	m := hdrMsg(id, thread, labels, headers)
	m.Payload.MimeType = "text/plain"
	m.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte(text))
	return m
}

func trailThread() []gmailMessage {
	return []gmailMessage{
		textMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "me@equal.in", "Subject": "SSO?", "Message-ID": "<p1@acme>", "Date": "Mon, 26 Oct 2026 17:30:45 +0530"}, "Can you do SSO for 400 seats?\nWe need Okta."),
		textMsg("m2", "T1", []string{"SENT"}, map[string]string{"From": "me@equal.in", "To": "priya@acme.example", "Subject": "Re: SSO?", "Message-ID": "<m2@equal>", "Date": "Tue, 27 Oct 2026 09:10:00 +0530", "References": "<p1@acme>"}, "Yes, in Q4."),
		textMsg("m3", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "me@equal.in", "Subject": "Re: SSO?", "Message-ID": "<p3@acme>", "Date": "Wed, 28 Oct 2026 11:00:00 +0530", "References": "<p1@acme> <m2@equal>"}, "Great. What will it cost?"),
		// Your own unsent draft on the thread is not part of what was said.
		textMsg("m4", "T1", []string{"DRAFT"}, map[string]string{"From": "me@equal.in", "To": "priya@acme.example", "Subject": "Re: SSO?", "Date": "Wed, 28 Oct 2026 11:30:00 +0530"}, "DRAFT TEXT NOT SENT YET"),
	}
}

func replyServer(t *testing.T, msgs []gmailMessage, sent *map[string]string) *Gmail {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs})
		case (r.URL.Path == "/messages/send" || r.URL.Path == "/drafts") && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			var req map[string]any
			_ = json.Unmarshal(b, &req)
			out := map[string]string{}
			if m, ok := req["message"].(map[string]any); ok {
				for k, v := range m {
					out[k], _ = v.(string)
				}
			} else {
				for k, v := range req {
					out[k], _ = v.(string)
				}
			}
			*sent = out
			_, _ = w.Write([]byte(`{"id":"new","threadId":"T1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
}

func rawOf(t *testing.T, sent map[string]string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(sent["raw"])
	if err != nil {
		t.Fatalf("raw: %v (%v)", err, sent)
	}
	return string(raw)
}

// A reply used to carry only the new text: the people on the thread got one email with none of the trail.
func TestGmailReplyCarriesTheEarlierEmailsUnderTheNewText(t *testing.T) {
	var sent map[string]string
	g := replyServer(t, trailThread(), &sent)
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", PlainBody("About 4 lakh a year.")); err != nil {
		t.Fatal(err)
	}
	msg := rawOf(t, sent)
	// The new text first, then the trail.
	i := strings.Index(msg, "About 4 lakh a year.")
	if i < 0 {
		t.Fatalf("the new text is missing:\n%s", msg)
	}
	rest := msg[i:]
	for _, want := range []string{"wrote:", "> Great. What will it cost?", "> Yes, in Q4.", "> Can you do SSO for 400 seats?", "> We need Okta.", "Priya <priya@acme.example>"} {
		if !strings.Contains(rest, want) {
			t.Errorf("the trail lacks %q:\n%s", want, rest)
		}
	}
	// Newest first: the message being answered is nearest the new text.
	a, b, c := strings.Index(rest, "What will it cost?"), strings.Index(rest, "Yes, in Q4."), strings.Index(rest, "400 seats")
	if !(a < b && b < c) {
		t.Errorf("the trail is not newest first (%d %d %d):\n%s", a, b, c, rest)
	}
	// An unsent draft is not part of what was said.
	if strings.Contains(msg, "DRAFT TEXT NOT SENT YET") {
		t.Errorf("an unsent draft was quoted:\n%s", msg)
	}
	// It is still the same reply on the same thread.
	for _, want := range []string{"In-Reply-To: <p3@acme>", "Subject: Re: SSO?"} {
		if !strings.Contains(msg, want) {
			t.Errorf("lost %q:\n%s", want, msg)
		}
	}
}

func TestGmailReplyWithFormattingQuotesInTheHTMLToo(t *testing.T) {
	var sent map[string]string
	g := replyServer(t, trailThread(), &sent)
	body := MailBody{Text: "About 4 lakh.", HTML: "<div>About <b>4 lakh</b>.</div>"}
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", body); err != nil {
		t.Fatal(err)
	}
	msg := rawOf(t, sent)
	// The HTML part is base64: read it back.
	idx := strings.Index(msg, "Content-Type: text/html")
	if idx < 0 {
		t.Fatalf("no HTML part:\n%s", msg)
	}
	_, enc, _ := strings.Cut(msg[idx:], "\r\n\r\n")
	enc, _, _ = strings.Cut(enc, "--")
	dec, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(enc), ""))
	if err != nil {
		t.Fatalf("html part: %v", err)
	}
	h := string(dec)
	if !strings.Contains(h, "<b>4 lakh</b>") || !strings.Contains(h, `class="gmail_quote"`) || !strings.Contains(h, "What will it cost?") || !strings.Contains(h, "Can you do SSO for 400 seats?") {
		t.Errorf("the HTML lacks the new text or the quoted trail:\n%s", h)
	}
	if strings.Index(h, "<b>4 lakh</b>") > strings.Index(h, "What will it cost?") {
		t.Errorf("the quoted trail is above the new text:\n%s", h)
	}
}

// What an earlier message says is untrusted text: it is shown, never run.
func TestQuotedTrailIsEscapedInTheHTML(t *testing.T) {
	msgs := []gmailMessage{textMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Evil <e@x.example>", "Date": "Mon, 26 Oct 2026 17:30:45 +0530"}, `<script>alert(1)</script> & <img src=x onerror=alert(2)>`)}
	got := withQuotedThread(MailBody{Text: "hi", HTML: "<p>hi</p>"}, msgs)
	if strings.Contains(got.HTML, "<script>") || strings.Contains(got.HTML, "<img") {
		t.Errorf("a quoted message injected markup:\n%s", got.HTML)
	}
	if !strings.Contains(got.HTML, "&lt;script&gt;") {
		t.Errorf("the quoted text is not shown escaped:\n%s", got.HTML)
	}
}

// A long thread must not make the email too large: the newest messages are kept.
func TestQuotedTrailIsCappedAndKeepsTheNewest(t *testing.T) {
	var msgs []gmailMessage
	for i := 0; i < 40; i++ {
		msgs = append(msgs, textMsg(fmt.Sprintf("m%d", i), "T1", []string{"INBOX"}, map[string]string{"From": "P <p@x.example>", "Date": "Mon, 26 Oct 2026 17:30:45 +0530"}, fmt.Sprintf("message number %02d ", i)+strings.Repeat("x", 4000)))
	}
	got := withQuotedThread(MailBody{Text: "hi"}, msgs)
	if len(got.Text) > quoteMaxBytes+quoteMaxBytes/4 {
		t.Errorf("the trail is %d bytes, over the cap of %d", len(got.Text), quoteMaxBytes)
	}
	if !strings.Contains(got.Text, "message number 39") {
		t.Error("the newest message was dropped")
	}
	if strings.Contains(got.Text, "message number 00") {
		t.Error("the oldest message was kept ahead of newer ones")
	}
}

// A message quoted inside the one being answered goes one level deeper, as in Gmail.
func TestQuotedTrailNestsAMessagesOwnQuoting(t *testing.T) {
	msgs := []gmailMessage{textMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "P <p@x.example>", "Date": "Mon, 26 Oct 2026 17:30:45 +0530"}, "My answer\n> what you asked")}
	got := withQuotedThread(MailBody{Text: "hi"}, msgs)
	if !strings.Contains(got.Text, "> My answer") || !strings.Contains(got.Text, ">> what you asked") {
		t.Errorf("nesting:\n%s", got.Text)
	}
}

// Nothing to quote, or a thread that cannot be read: the reply goes as it was, never refused for want of a trail.
func TestReplyWithNoTrailGoesAsItWas(t *testing.T) {
	if got := withQuotedThread(MailBody{Text: "hi"}, nil); got.Text != "hi" {
		t.Errorf("%q", got.Text)
	}
	only := []gmailMessage{textMsg("m1", "T1", []string{"DRAFT"}, map[string]string{"From": "me@equal.in"}, "just my draft")}
	if got := withQuotedThread(MailBody{Text: "hi"}, only); got.Text != "hi" {
		t.Errorf("a thread of only drafts was quoted: %q", got.Text)
	}
	g := &Gmail{Base: "http://127.0.0.1:1", Token: func(context.Context) (string, error) { return "tok", nil }}
	if got := g.quotedReplyBody(context.Background(), "T1", MailBody{Text: "hi"}); got.Text != "hi" {
		t.Errorf("an unreadable thread changed the reply: %q", got.Text)
	}
}

// A reply kept as a draft carries only the new text, never the earlier emails: pasting the whole trail made long
// threads too long to save or edit. It is still a reply in the thread (threadId, In-Reply-To), and a reply that is
// SENT still carries the trail (TestSendCarriesTheTrail above). Through the real save, not a hand-built message.
func TestSavedReplyDraftCarriesOnlyTheNewText(t *testing.T) {
	var sent map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": trailThread()})
		case r.URL.Path == "/drafts" && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			var req struct {
				Message map[string]string `json:"message"`
			}
			_ = json.Unmarshal(b, &req)
			sent = req.Message
			_, _ = w.Write([]byte(`{"id":"d1"}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_ = db.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "gmail", Account: "me@equal.in"})
	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "gmail", Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	s := &Service{Store: db, Secrets: sec, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	setGmailAPIOverride(srv.URL)
	t.Cleanup(func() { setGmailAPIOverride(""); forgetThread("gmail", "T1") })
	if _, err := s.SaveReplyMailDraft(context.Background(), "gmail-thread-T1", PlainBody("Draft reply.")); err != nil {
		t.Fatal(err)
	}
	msg := rawOf(t, sent)
	if !strings.Contains(msg, "Draft reply.") {
		t.Errorf("the saved draft lost its text:\n%s", msg)
	}
	if strings.Contains(msg, "What will it cost?") || strings.Contains(msg, "Can you do SSO") || strings.Contains(msg, "wrote:") {
		t.Errorf("the saved draft carries the earlier emails:\n%s", msg)
	}
	if sent["threadId"] != "T1" || !strings.Contains(msg, "In-Reply-To:") {
		t.Errorf("the draft is no longer a reply in the thread: %v\n%s", sent["threadId"], msg)
	}
}

/**
 * A draft is saved without the earlier emails (they made long threads too long to edit), so the trail has to be
 * added when the draft is SENT. Sending a draft from the app is SaveDraft with send, or SendDraftAsIs; neither did,
 * so the person's reply went out as one message with none of the conversation under it.
 */
func draftTrailServer(t *testing.T, putBody, sendBody *string) *Gmail {
	t.Helper()
	draftMsg := hdrMsg("dm1", "T1", []string{"DRAFT"}, map[string]string{
		"To": "Priya <priya@acme.example>", "Subject": "Re: SSO?", "In-Reply-To": "<p3@acme>", "References": "<p@acme> <p3@acme>",
	})
	draftMsg.Payload.MimeType = "text/plain"
	draftMsg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("Only about 4 lakh a year.\n"))
	thread := append(trailThread(), draftMsg)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": thread})
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"drafts":[{"id":"r1","message":{"id":"dm1","threadId":"T1"}}]}`))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": draftMsg})
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			*putBody = string(b)
			_, _ = w.Write([]byte(`{"id":"r1","message":{"id":"dm2"}}`))
		case r.URL.Path == "/drafts/send":
			b, _ := io.ReadAll(r.Body)
			*sendBody = string(b)
			_, _ = w.Write([]byte(`{"id":"s"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
}

func rawFromPut(t *testing.T, put string) string {
	t.Helper()
	var req struct {
		Message map[string]string `json:"message"`
	}
	if err := json.Unmarshal([]byte(put), &req); err != nil {
		t.Fatal(err)
	}
	return rawOf(t, req.Message)
}

func TestSendingASavedDraftCarriesTheTrail(t *testing.T) {
	var put, send string
	g := draftTrailServer(t, &put, &send)
	if _, err := g.SaveDraft(context.Background(), "T1", "dm1", "me@equal.in", PlainBody("Only about 4 lakh a year."), ReplyRecipients{To: []string{"priya@acme.example"}}, true); err != nil {
		t.Fatal(err)
	}
	msg := rawFromPut(t, put)
	for _, want := range []string{"Only about 4 lakh a year.", "wrote:", "> Great. What will it cost?", "> Can you do SSO for 400 seats?", "In-Reply-To: <p3@acme>"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the sent draft lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "DRAFT TEXT NOT SENT YET") || strings.Contains(msg, "> Only about 4 lakh") {
		t.Errorf("the draft itself was quoted:\n%s", msg)
	}
	if !strings.Contains(send, `"r1"`) {
		t.Errorf("not sent: %q", send)
	}
}

func TestSavingADraftStillKeepsItShort(t *testing.T) {
	var put, send string
	g := draftTrailServer(t, &put, &send)
	if _, err := g.SaveDraft(context.Background(), "T1", "dm1", "me@equal.in", PlainBody("Only about 4 lakh a year."), ReplyRecipients{To: []string{"priya@acme.example"}}, false); err != nil {
		t.Fatal(err)
	}
	msg := rawFromPut(t, put)
	if strings.Contains(msg, "wrote:") || strings.Contains(msg, "What will it cost?") {
		t.Errorf("a saved (unsent) draft must not carry the trail:\n%s", msg)
	}
	if send != "" {
		t.Errorf("saving sent it: %q", send)
	}
}

func TestSendingADraftAsItIsCarriesTheTrail(t *testing.T) {
	var put, send string
	g := draftTrailServer(t, &put, &send)
	if err := g.SendDraftAsIs(context.Background(), "T1", "dm1"); err != nil {
		t.Fatal(err)
	}
	if put == "" {
		t.Fatalf("the draft went out exactly as saved, with no trail under it (send=%q)", send)
	}
	msg := rawFromPut(t, put)
	for _, want := range []string{"Only about 4 lakh a year.", "wrote:", "> Great. What will it cost?"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the draft sent as is lacks %q:\n%s", want, msg)
		}
	}
	if !strings.Contains(send, `"r1"`) {
		t.Errorf("not sent: %q", send)
	}
}

func TestDraftSentAsItIsKeepsItsFormattingAndAddsTheTrailOnce(t *testing.T) {
	var put, send string
	draftMsg := hdrMsg("dm1", "T1", []string{"DRAFT"}, map[string]string{
		"From": "Bhargava <me@equal.in>", "To": "Priya <priya@acme.example>", "Subject": "Re: SSO?", "In-Reply-To": "<p3@acme>", "References": "<p@acme> <p3@acme>",
	})
	draftMsg.Payload.MimeType = "text/html"
	draftMsg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("<div><b>Only</b> about 4 lakh a year.</div>"))
	thread := append(trailThread(), draftMsg)
	serve := func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": thread})
		case r.URL.Path == "/drafts" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"drafts":[{"id":"r1","message":{"id":"dm1","threadId":"T1"}}]}`))
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "r1", "message": draftMsg})
		case r.URL.Path == "/drafts/r1" && r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			put = string(b)
			_, _ = w.Write([]byte(`{"id":"r1","message":{"id":"dm2"}}`))
		case r.URL.Path == "/drafts/send":
			b, _ := io.ReadAll(r.Body)
			send = string(b)
			_, _ = w.Write([]byte(`{"id":"s"}`))
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(serve))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	if err := g.SendDraftAsIs(context.Background(), "T1", "dm1"); err != nil {
		t.Fatal(err)
	}
	msg := decodedMIME(t, rawFromPut(t, put))
	for _, want := range []string{"<b>Only</b> about 4 lakh a year.", "gmail_quote", "From: Bhargava <me@equal.in>", "priya@acme.example", "In-Reply-To: <p3@acme>", "Subject: Re: SSO?"} {
		if !strings.Contains(msg, want) {
			t.Errorf("lacks %q:\n%s", want, msg)
		}
	}
	if strings.Count(msg, "> Great. What will it cost?") != 1 {
		t.Errorf("the trail should appear once:\n%s", msg)
	}
	if !strings.Contains(send, `"r1"`) {
		t.Errorf("not sent: %q", send)
	}
	// A draft that already carries a trail (sent from Gmail itself, say) is not given a second one.
	put, send = "", ""
	draftMsg.Payload.Body.Data = base64.URLEncoding.EncodeToString([]byte("<div>Reply.</div><blockquote class=\"gmail_quote\">earlier</blockquote>"))
	if err := g.SendDraftAsIs(context.Background(), "T1", "dm1"); err != nil {
		t.Fatal(err)
	}
	if put != "" || !strings.Contains(send, `"r1"`) {
		t.Errorf("a draft that already has a trail must go exactly as it is: put=%q send=%q", put, send)
	}
}

// decodedMIME is the message with every base64 or quoted-printable part decoded, so a test can look for text in it.
func decodedMIME(t *testing.T, raw string) string {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for k, v := range msg.Header {
		out.WriteString(k + ": " + strings.Join(v, ", ") + "\n")
	}
	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	var walk func(r io.Reader, mt string, params map[string]string, enc string)
	walk = func(r io.Reader, mt string, params map[string]string, enc string) {
		if strings.HasPrefix(mt, "multipart/") {
			mr := multipart.NewReader(r, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					return
				}
				pmt, pparams, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
				walk(p, pmt, pparams, p.Header.Get("Content-Transfer-Encoding"))
			}
		}
		var rd io.Reader = r
		if strings.EqualFold(enc, "base64") {
			rd = base64.NewDecoder(base64.StdEncoding, r)
		}
		b, _ := io.ReadAll(rd)
		out.Write(b)
		out.WriteString("\n")
	}
	walk(msg.Body, mt, params, msg.Header.Get("Content-Transfer-Encoding"))
	return out.String()
}
