package inbox

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"strings"
	"time"
)

/**
 * What an outgoing email carries, as the rich composer writes it: the text
 * (always, for clients that show only text, and for search), the HTML when
 * there is formatting, pictures pasted into the HTML (sent inline, referred
 * to as cid:), and files attached.
 *
 * The MIME shape follows what Gmail itself sends:
 *
 *   text only                    text/plain
 *   + HTML                       multipart/alternative (text, html)
 *   + inline pictures            ... html becomes multipart/related (html, images)
 *   + files                      multipart/mixed (the above, then the files)
 */
type MailBody struct {
	Text   string
	HTML   string
	Inline []MailFile // each with a ContentID the HTML refers to as cid:
	Files  []MailFile
	// Keep: names of files already on a draft being saved that stay attached.
	Keep []string
	// FromThread: files already in the thread to attach again (a reply-all
	// to someone new, who has not seen them), as messageID/attachmentID.
	FromThread []ThreadFile
	// NoTrail: the person chose to send without the earlier emails under the reply. Default (false) is with them.
	NoTrail bool
	// Signature is the signature block as the editor held it at the end of HTML ("" when the message has none there). The server
	// takes it off and puts the mail provider's own signature in its place, so what is sent is what the provider itself would send.
	Signature string
}

// ThreadFile names a file on a message in the thread.
type ThreadFile struct {
	MessageID    string `json:"messageId"`
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	Mimetype     string `json:"mimetype"`
}

// MailFile is a picture or file sent with a message.
type MailFile struct {
	Name, Mimetype, ContentID string
	Data                      []byte
}

// PlainBody is a text-only message.
func PlainBody(text string) MailBody { return MailBody{Text: text} }

// maxSendBytes bounds a composed message's files (Gmail refuses past 25 MB encoded).
const maxSendBytes = 18 << 20

func (b MailBody) size() int {
	n := len(b.Text) + len(b.HTML)
	for _, f := range b.Inline {
		n += len(f.Data)
	}
	for _, f := range b.Files {
		n += len(f.Data)
	}
	return n
}

func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

func boundaryFor(kind string) string { return fmt.Sprintf("wm-%s-%d", kind, time.Now().UnixNano()) }

func writeB64(w *bytes.Buffer, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		w.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	w.WriteString(enc + "\r\n")
}

func fileName(f MailFile) string {
	if f.Name == "" {
		return "file"
	}
	return mime.QEncoding.Encode("utf-8", f.Name)
}

func mimeOr(t string) string {
	if t == "" {
		return "application/octet-stream"
	}
	return t
}

// part renders one body part (its own headers, a blank line, the content).
func (b MailBody) textPart() string {
	return "Content-Type: text/plain; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + crlf(b.Text) + "\r\n"
}

func (b MailBody) htmlPart() string {
	var w bytes.Buffer
	w.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	writeB64(&w, []byte(b.HTML))
	if len(b.Inline) == 0 {
		return w.String()
	}
	bd := boundaryFor("rel")
	var r bytes.Buffer
	fmt.Fprintf(&r, "Content-Type: multipart/related; boundary=\"%s\"\r\n\r\n", bd)
	fmt.Fprintf(&r, "--%s\r\n%s", bd, w.String())
	for _, f := range b.Inline {
		fmt.Fprintf(&r, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: inline; filename=\"%s\"\r\nContent-ID: <%s>\r\nContent-Transfer-Encoding: base64\r\n\r\n",
			bd, mimeOr(f.Mimetype), fileName(f), fileName(f), f.ContentID)
		writeB64(&r, f.Data)
	}
	fmt.Fprintf(&r, "--%s--\r\n", bd)
	return r.String()
}

// content is the message body part: text, or text+html (with inline pictures).
func (b MailBody) content() string {
	if strings.TrimSpace(b.HTML) == "" {
		return b.textPart()
	}
	bd := boundaryFor("alt")
	return fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n--%s\r\n%s--%s\r\n%s--%s--\r\n", bd, bd, b.textPart(), bd, b.htmlPart(), bd)
}

// mime is the whole body, with files: its Content-Type line first.
func (b MailBody) mime() string {
	if len(b.Files) == 0 {
		return b.content()
	}
	bd := boundaryFor("mix")
	var w bytes.Buffer
	fmt.Fprintf(&w, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n--%s\r\n%s", bd, bd, b.content())
	for _, f := range b.Files {
		fmt.Fprintf(&w, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", bd, mimeOr(f.Mimetype), fileName(f), fileName(f))
		writeB64(&w, f.Data)
	}
	fmt.Fprintf(&w, "--%s--\r\n", bd)
	return w.String()
}

// buildMessage is a whole RFC 822 message: the plan's headers and the body.
func buildMessage(plan GmailReplyPlan, from string, body MailBody) []byte {
	var b bytes.Buffer
	h := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	h("From", from)
	h("To", strings.Join(plan.To, ", "))
	h("Cc", strings.Join(plan.Cc, ", "))
	h("Subject", mime.QEncoding.Encode("utf-8", plan.Subject))
	h("In-Reply-To", plan.InReplyTo)
	h("References", plan.References)
	h("Date", time.Now().Format(time.RFC1123Z))
	h("MIME-Version", "1.0")
	b.WriteString(body.mime())
	return b.Bytes()
}
