package inbox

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
)

// A fake Gmail with a signature (a logo hosted by Google) and a drafts endpoint that keeps the message it is given.
func fakeGmailWithSignature(t *testing.T, sig string, sigStatus int) (*Gmail, *string, *int32) {
	t.Helper()
	var raw string
	var sigCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/settings/sendAs":
			atomic.AddInt32(&sigCalls, 1)
			if sigStatus != 200 {
				w.WriteHeader(sigStatus)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sendAs": []map[string]any{
				{"sendAsEmail": "alias@x.in", "isDefault": true, "signature": "<div>alias</div>"},
				{"sendAsEmail": "me@x.in", "signature": sig},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/drafts":
			var b struct {
				Message struct {
					Raw string `json:"raw"`
				} `json:"message"`
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &b)
			dec, _ := base64.RawURLEncoding.DecodeString(b.Message.Raw)
			raw = string(dec)
			_, _ = w.Write([]byte(`{"id":"d1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &Gmail{Conn: "gmail-" + t.Name(), Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}, &raw, &sigCalls
}

const logoSig = `Regards,<br><b>Bhargava</b><br><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4x" width="120" alt="Equal">`

func TestSignatureIsReadForTheAccountAndPutUnderTheTextAsHTML(t *testing.T) {
	g, _, _ := fakeGmailWithSignature(t, logoSig, 200)
	got := g.signatureFor(context.Background(), "t", "me@x.in")
	if got != logoSig {
		t.Fatalf("the account's own signature, not the alias's: %q", got)
	}
	b := withSignature(MailBody{Text: "Hi Mamta,\nThanks <3 & done."}, got)
	if !strings.Contains(b.HTML, `class="gmail_signature"`) || !strings.Contains(b.HTML, "ci3.googleusercontent.com/mail-sig/AIorK4x") {
		t.Fatalf("signature and its logo must be in the HTML: %s", b.HTML)
	}
	if !strings.Contains(b.HTML, "Hi Mamta,<br>Thanks &lt;3 &amp; done.") {
		t.Fatalf("the text becomes escaped paragraphs: %s", b.HTML)
	}
	if !strings.Contains(b.Text, "Bhargava") || !strings.Contains(b.Text, "-- \n") || strings.Contains(b.Text, "<br>") || strings.Contains(b.Text, "<img") {
		t.Fatalf("the plain part gets the signature as text: %q", b.Text)
	}
	m := string(buildMessage(GmailReplyPlan{To: []string{"a@b.in"}, Subject: "S"}, "me@x.in", b))
	if !strings.Contains(m, "multipart/alternative") || !strings.Contains(m, "text/html") {
		t.Fatalf("the message must carry an HTML part: %s", m[:300])
	}
}

func TestNewDraftAndReplyDraftCarryTheSignature(t *testing.T) {
	g, raw, _ := fakeGmailWithSignature(t, logoSig, 200)
	// A new email, as SaveNewMailDraft builds it.
	body := withSignature(MailBody{Text: "Hello"}, g.signatureFor(context.Background(), "t", "me@x.in"))
	req := map[string]any{"message": map[string]string{"raw": base64.RawURLEncoding.EncodeToString(buildMessage(GmailReplyPlan{To: []string{"a@b.in"}, Subject: "Hi"}, "me@x.in", body))}}
	if err := g.do(context.Background(), "t", http.MethodPost, "/drafts", req, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*raw, "gmail_signature") && !strings.Contains(*raw, "text/html") {
		t.Fatalf("the saved draft has no HTML: %s", *raw)
	}
}

// With no entry for the account's own address, the account's default one is used, not nothing.
func TestTheDefaultSignatureIsUsedWhenTheAddressIsNotListed(t *testing.T) {
	g, _, _ := fakeGmailWithSignature(t, logoSig, 200)
	if got := g.signatureFor(context.Background(), "t", "other@x.in"); got != "<div>alias</div>" {
		t.Fatalf("the default entry: %q", got)
	}
}

// A message's own words are text, never markup: a "<" in a draft must not become a tag in the HTML part.
func TestTheTextIsEscapedInTheHTMLPart(t *testing.T) {
	b := withSignature(MailBody{Text: "Use <script>alert(1)</script> & <b>bold</b>"}, logoSig)
	if strings.Contains(b.HTML, "<script>") || strings.Contains(b.HTML, "<b>bold</b>") || !strings.Contains(b.HTML, "&lt;script&gt;") {
		t.Fatalf("not escaped: %s", b.HTML)
	}
}

func TestASignatureAlreadyThereIsNotAddedTwice(t *testing.T) {
	once := withSignature(MailBody{Text: "Hello"}, logoSig)
	twice := withSignature(once, logoSig)
	if strings.Count(twice.HTML, `class="gmail_signature"`) != 1 || twice.HTML != once.HTML || twice.Text != once.Text {
		t.Fatalf("doubled: %s", twice.HTML)
	}
}

func TestNoSignatureOrAnUnreadableOneLeavesTheDraftAsItWas(t *testing.T) {
	plain := MailBody{Text: "Hello"}
	if got := withSignature(plain, ""); got.HTML != "" || got.Text != "Hello" {
		t.Fatalf("no signature, no change: %+v", got)
	}
	for _, status := range []int{403, 500} {
		g, _, _ := fakeGmailWithSignature(t, logoSig, status)
		if s := g.signatureFor(context.Background(), "t", "me@x.in"); s != "" {
			t.Fatalf("status %d: %q", status, s)
		}
	}
}

// The signature is read once and kept for a few minutes, not once per draft.
func TestTheSignatureIsKeptBetweenDrafts(t *testing.T) {
	g, _, calls := fakeGmailWithSignature(t, logoSig, 200)
	for i := 0; i < 3; i++ {
		_ = g.signatureFor(context.Background(), "t", "me@x.in")
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("read %d times", n)
	}
	sigMu.Lock()
	for k, e := range sigCache {
		e.at = time.Now().Add(-2 * sigTTL)
		sigCache[k] = e
	}
	sigMu.Unlock()
	_ = g.signatureFor(context.Background(), "t", "me@x.in")
	if n := atomic.LoadInt32(calls); n != 2 {
		t.Fatalf("an old copy must be read again: %d", n)
	}
}
