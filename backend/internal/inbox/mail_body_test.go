package inbox

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

// walk returns every leaf part's content type (with its Content-ID / filename) and body.
func walk(t *testing.T, ct string, body io.Reader, out *[]string) {
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(mt, "multipart/") {
		b, _ := io.ReadAll(body)
		*out = append(*out, mt+"|"+string(b))
		return
	}
	r := multipart.NewReader(body, params["boundary"])
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		tag := p.Header.Get("Content-Type")
		if cid := p.Header.Get("Content-ID"); cid != "" {
			tag += " cid=" + cid
		}
		if strings.HasPrefix(tag, "multipart/") {
			walk(t, tag, p, out)
			continue
		}
		b, _ := io.ReadAll(p)
		mt, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		*out = append(*out, mt+"|"+p.Header.Get("Content-ID")+"|"+p.Header.Get("Content-Disposition")+"|"+string(b))
	}
}

func TestBuildMessageShapes(t *testing.T) {
	plan := GmailReplyPlan{To: []string{"a@b.com"}, Subject: "Re: hi"}
	// Text only stays a plain message.
	m, err := mail.ReadMessage(bytes.NewReader(buildMessage(plan, "me@x.com", PlainBody("hello\nthere"))))
	if err != nil || !strings.HasPrefix(m.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("plain: %v %q", err, m.Header.Get("Content-Type"))
	}
	// Everything: mixed(alternative(text, related(html, image)), file).
	body := MailBody{
		Text:   "Hi *there*",
		HTML:   `<p>Hi <b>there</b><img src="cid:img1@wm"></p>`,
		Inline: []MailFile{{Name: "shot.png", Mimetype: "image/png", ContentID: "img1@wm", Data: []byte("PNGDATA")}},
		Files:  []MailFile{{Name: "report.pdf", Mimetype: "application/pdf", Data: []byte("%PDF")}},
	}
	m, err = mail.ReadMessage(bytes.NewReader(buildMessage(plan, "me@x.com", body)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(m.Header.Get("Content-Type"), "multipart/mixed") {
		t.Fatalf("top %q", m.Header.Get("Content-Type"))
	}
	var parts []string
	walk(t, m.Header.Get("Content-Type"), m.Body, &parts)
	if len(parts) != 4 {
		t.Fatalf("parts %d: %v", len(parts), parts)
	}
	if !strings.HasPrefix(parts[0], "text/plain||") || !strings.Contains(parts[0], "Hi *there*") {
		t.Fatalf("text %q", parts[0])
	}
	if !strings.HasPrefix(parts[1], "text/html") {
		t.Fatalf("html %q", parts[1])
	}
	if !strings.HasPrefix(parts[2], "image/png|<img1@wm>|inline") {
		t.Fatalf("inline %q", parts[2])
	}
	if !strings.HasPrefix(parts[3], "application/pdf||attachment") {
		t.Fatalf("file %q", parts[3])
	}
}

func TestKeepFile(t *testing.T) {
	b := MailBody{HTML: `<img src="cid:abc">`, Keep: []string{"a.pdf"}}
	if !keepFile(b, GmailAttachment{Name: "a.pdf"}) || !keepFile(b, GmailAttachment{Name: "x.png", ContentID: "<abc>"}) || keepFile(b, GmailAttachment{Name: "old.png", ContentID: "<zzz>"}) {
		t.Fatal("keepFile")
	}
}
