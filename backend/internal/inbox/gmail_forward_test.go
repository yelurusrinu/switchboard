package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
)

func TestGmailForwardCarriesTheThreadsFiles(t *testing.T) {
	msg := hdrMsg("m1", "T1", []string{"INBOX"}, map[string]string{"From": "Helen <helen@globex.example>", "To": "me@acme.com", "Subject": "DPA redlines", "Message-ID": "<h@globex>"})
	msg.Payload.MimeType = "multipart/mixed"
	text := gmailPart{MimeType: "text/plain"}
	text.Body.Data = base64.URLEncoding.EncodeToString([]byte("Redlines attached."))
	pdf := gmailPart{MimeType: "application/pdf", Filename: "DPA v3.pdf"}
	pdf.Body.AttachmentID, pdf.Body.Size = "A1", 9
	// A signature logo the HTML shows (inline), and a photo sent as a file
	// that also has a Content-ID (Outlook gives every attachment one): only
	// the logo stays behind.
	html := gmailPart{MimeType: "text/html"}
	html.Body.Data = base64.URLEncoding.EncodeToString([]byte(`<p>Redlines attached.</p><img src="cid:logo">`))
	logo := gmailPart{MimeType: "image/png", Filename: "logo.png", Headers: []gmailHeader{{Name: "Content-ID", Value: "<logo>"}, {Name: "Content-Disposition", Value: "inline; filename=logo.png"}}}
	logo.Body.AttachmentID, logo.Body.Size = "A2", 4
	photo := gmailPart{MimeType: "image/jpeg", Filename: "mba.jpg", Headers: []gmailHeader{{Name: "Content-ID", Value: "<1a0ec117>"}, {Name: "Content-Disposition", Value: `attachment; filename="mba.jpg"`}}}
	photo.Body.AttachmentID, photo.Body.Size = "A3", 5
	msg.Payload.Parts = []gmailPart{text, html, pdf, logo, photo}
	// The same thread with a draft on it: the draft is not forwarded.
	draft := hdrMsg("d1", "T1", []string{"DRAFT"}, map[string]string{"From": "me@acme.com", "Subject": "Re: DPA redlines"})
	dpdf := gmailPart{MimeType: "application/pdf", Filename: "DPA v3.pdf"}
	dpdf.Body.AttachmentID, dpdf.Body.Size = "A9", 9
	draft.Payload.Parts = []gmailPart{dpdf}
	var sent map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/threads/T1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{msg, draft}})
		case r.URL.Path == "/messages/m1/attachments/A1":
			_ = json.NewEncoder(w).Encode(map[string]string{"data": base64.URLEncoding.EncodeToString([]byte("%PDF-1.7\n"))})
		case r.URL.Path == "/messages/m1/attachments/A3":
			_ = json.NewEncoder(w).Encode(map[string]string{"data": base64.URLEncoding.EncodeToString([]byte("JPEG!"))})
		case r.URL.Path == "/settings/sendAs":
			_, _ = w.Write([]byte(`{"sendAs":[{"sendAsEmail":"me@acme.com","isDefault":true,"displayName":"Me Myself"}]}`))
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
	if err := g.Forward(context.Background(), "T1", "me@acme.com", []string{"legal@acme.com"}, PlainBody("FYI")); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(sent["raw"])
	m, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if mt != "multipart/mixed" || m.Header.Get("Subject") != "Fwd: DPA redlines" {
		t.Fatalf("headers: %v", m.Header)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	var names []string
	var body string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		if p.FileName() != "" {
			names = append(names, p.FileName())
			if dec, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(b), "\r\n", "")); p.FileName() == "DPA v3.pdf" && string(dec) != "%PDF-1.7\n" && p.Header.Get("Content-Transfer-Encoding") == "base64" {
				// multipart.Reader does not decode base64; check it ourselves.
				t.Errorf("file bytes: %q", dec)
			}
		} else {
			body = string(b)
		}
	}
	if strings.Join(names, ",") != "DPA v3.pdf,mba.jpg" {
		t.Errorf("attached %v, want the PDF and the photo once (the inline logo is not a file; the draft adds nothing)", names)
	}
	if !strings.Contains(body, "FYI") || !strings.Contains(body, "Forwarded message") || !strings.Contains(body, "Redlines attached.") {
		t.Errorf("body: %q", body)
	}
}
