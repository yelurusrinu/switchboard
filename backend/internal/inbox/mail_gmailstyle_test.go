package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// What Gmail stores as the signature for bhargava@equal.in, and the HTML part of the message Gmail itself sent with it (captured
// from a real "Test from gmail" mail: nothing here is invented).
const gmailStoredSignature = `<div dir="ltr"><div style="color:rgb(34,34,34)"><div>Bhargava Chinthoju<br></div><div><span>Architect</span>, <span>Equal</span></div><div>M: +91 9948458505</div><div>W: <a href="http://www.equal.in/" style="color:rgb(17,85,204)" target="_blank">www.<span>equal</span>.in</a></div><div><img src="https://ci3.googleusercontent.com/mail-sig/AIorK4yHKdqGuUY171AIcJXzQ5qs7kdr_coBkOTEDgsjaczgiXMG6OKXa7ZcDWPDOeHPrfWfUydzWtQ" width="200" height="100"><br></div><div></div></div></div>`

const gmailSentHTML = `<div dir="ltr"><div>Hi</div><div><br></div><span class="gmail_signature_prefix">-- </span><br><div dir="ltr" class="gmail_signature" data-smartmail="gmail_signature">` + gmailStoredSignature + `</div></div>`

// What the rich editor hands over for "Hi" with the reply box's signature under it (captured from the app's own editor: it writes a
// paragraph per line, drops the signature's wrapper, its link colour and its picture's size).
const editorBody = `<p>Hi</p><p></p>`
const editorSignature = `<p><strong>Bhargava Chinthoju</strong><br>Architect, Equal<br></p><img class="rounded-md border border-border my-2 max-w-full h-auto" src="https://ci3.googleusercontent.com/mail-sig/AIorK4yHKdqGuUY171AIcJXzQ5qs7kdr_coBkOTEDgsjaczgiXMG6OKXa7ZcDWPDOeHPrfWfUydzWtQ"><p><br><a target="_blank" href="http://www.equal.in/">www.equal.in</a></p>`

func TestTheHTMLSentFromDispatchIsTheHTMLGmailSends(t *testing.T) {
	got := gmailStyle(editorBody+editorSignature, editorSignature, providerSignatureBlock(gmailStoredSignature))
	if got != gmailSentHTML {
		t.Fatalf("not what Gmail sends.\n got: %s\nwant: %s", got, gmailSentHTML)
	}
}

func TestTheEditorsParagraphsBecomeGmailLines(t *testing.T) {
	got := gmailStyle("<p>Hi,</p><p></p><p>Test&nbsp;</p><p><br></p><p>Thanks</p>", "", "")
	want := `<div dir="ltr"><div>Hi,</div><div><br></div><div>Test </div><div><br></div><div>Thanks</div></div>`
	if got != want {
		t.Fatalf("\n got: %s\nwant: %s", got, want)
	}
	if strings.Contains(got, "<p") || strings.Contains(got, "&nbsp;") {
		t.Fatalf("paragraph margins or non-breaking spaces left: %s", got)
	}
}

func TestOnlyTheEditorsOwnCopyOfTheSignatureIsReplaced(t *testing.T) {
	// A signature-looking thing the person typed mid-message is theirs: only the tail that matches the editor's copy is swapped.
	body := "<p>Regards</p><p>Asha</p>" + editorSignature
	got := gmailStyle(body, editorSignature, providerSignatureBlock(gmailStoredSignature))
	if !strings.Contains(got, "<div>Regards</div><div>Asha</div>") || strings.Count(got, `class="gmail_signature"`) != 1 {
		t.Fatalf("%s", got)
	}
	// No signature at all: the message is only the person's words.
	if got := gmailStyle("<p>Hi</p>", "", ""); got != `<div dir="ltr"><div>Hi</div></div>` {
		t.Fatalf("%s", got)
	}
}

func TestFromIsNameThenAddressLikeGmail(t *testing.T) {
	for _, c := range []struct{ name, addr, want string }{
		{"Bhargava Chinthoju", "bhargava@equal.in", "Bhargava Chinthoju <bhargava@equal.in>"},
		{"", "bhargava@equal.in", "bhargava@equal.in"},
		{"Chinthoju, Bhargava", "bhargava@equal.in", `"Chinthoju, Bhargava" <bhargava@equal.in>`},
		{"Bhàrgava", "b@equal.in", "=?utf-8?q?Bh=C3=A0rgava?= <b@equal.in>"},
	} {
		if got := formatFrom(c.name, c.addr); got != c.want {
			t.Errorf("formatFrom(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

// Through the real send path against a fake Gmail: the message Gmail receives has the name in From, a multipart/alternative with
// Gmail's HTML (signature block and logo size included), and a plain part that carries the signature as text.
func TestAReplySentFromDispatchReachesGmailAsGmailWouldSendIt(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/settings/sendAs":
			_ = json.NewEncoder(w).Encode(map[string]any{"sendAs": []map[string]any{{"sendAsEmail": "bhargava@equal.in", "isDefault": true, "displayName": "Bhargava Chinthoju", "signature": gmailStoredSignature}}})
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Priya <priya@acme.example>", "To": "bhargava@equal.in", "Subject": "Hello", "Message-ID": "<p@acme>"})}})
		case r.URL.Path == "/messages/send":
			var b map[string]string
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &b)
			dec, _ := base64.RawURLEncoding.DecodeString(b["raw"])
			raw = string(dec)
			_, _ = w.Write([]byte(`{"id":"n"}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := &Gmail{Conn: "gmail-parity", Base: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
	ForgetSignatures()
	// The page's text part is the words plus the editor's copy of the signature, as the editor's own text conversion gives it.
	body := MailBody{Text: "Hi\n\nBhargava Chinthoju\nArchitect, Equal\nwww.equal.in", HTML: editorBody + editorSignature, Signature: editorSignature, NoTrail: true}
	if _, err := g.Reply(context.Background(), "T1", "bhargava@equal.in", body, ReplyRecipients{To: []string{"priya@acme.example"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "From: Bhargava Chinthoju <bhargava@equal.in>\r\n") {
		t.Errorf("From must carry the name:\n%s", raw[:400])
	}
	if !strings.Contains(raw, "Content-Type: multipart/alternative") {
		t.Errorf("not multipart/alternative")
	}
	_, after, _ := strings.Cut(raw, "Content-Type: text/html")
	_, enc, _ := strings.Cut(after, "\r\n\r\n")
	enc, _, _ = strings.Cut(enc, "--wm-")
	htmlBytes, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(enc), ""))
	if string(htmlBytes) != gmailSentHTML {
		t.Errorf("HTML differs from what Gmail sends.\n got: %s\nwant: %s", htmlBytes, gmailSentHTML)
	}
	if !regexp.MustCompile(`width="200" height="100"`).MatchString(string(htmlBytes)) {
		t.Errorf("the logo lost its size")
	}
	plain, _, _ := strings.Cut(strings.SplitN(raw, "Content-Type: text/plain", 2)[1], "--wm-")
	wantPlain := "Hi\r\n\r\n-- \r\nBhargava Chinthoju\r\nArchitect, Equal\r\nM: +91 9948458505\r\nW: www.equal.in"
	if !strings.Contains(plain, wantPlain) || strings.Count(plain, "Bhargava Chinthoju") != 1 {
		t.Errorf("the text part is the words, then the signature once, after a \"-- \" line:\n%q", plain)
	}
}

func TestFixImgSizesRestoresLogoSize(t *testing.T) {
	sig := `<div><img src="https://x/logo.png" width="200" height="100"><br></div>`
	// What the editor holds: no size, its own classes.
	in := `<div dir="ltr"><div>Hi</div><img class="rounded-md border" src="https://x/logo.png" contenteditable="false" draggable="true"><img src="https://y/other.png"></div>`
	out := fixImgSizes(in, sig)
	if !strings.Contains(out, `width="200"`) || !strings.Contains(out, `height="100"`) {
		t.Fatalf("logo lost its size: %s", out)
	}
	if strings.Contains(out, "contenteditable") || strings.Contains(out, "rounded-md") {
		t.Fatalf("editor attributes left: %s", out)
	}
	if strings.Count(out, "width=") != 1 {
		t.Fatalf("a picture the signature does not have was given a size: %s", out)
	}
}

// The editor's copy of the signature did not match at the end (it rewrote it), so the provider's block is not swapped in: the logo
// must still go out at Gmail's size.
func TestAsGmailSendsKeepsLogoSizeWhenSignatureDidNotMatch(t *testing.T) {
	sig := `<div dir="ltr" class="gmail_signature"><div><img src="https://x/logo.png" width="200" height="100"></div></div>`
	g, _, _ := fakeGmailWithSignature(t, sig, 200)
	b := g.asGmailSends(context.Background(), "t", "me@x.in", MailBody{
		Text: "Hi", HTML: `<p>Hi</p><p></p><img class="rounded-md" src="https://x/logo.png" contenteditable="false">`,
		// No signature block held (taken out, or already in a saved draft): the picture is the editor's own and nothing else sizes it.
	})
	if !strings.Contains(b.HTML, `width="200"`) || !strings.Contains(b.HTML, `height="100"`) {
		t.Fatalf("logo went out at full size: %s", b.HTML)
	}
}
