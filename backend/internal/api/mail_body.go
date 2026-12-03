package api

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

/**
 * The rich composer's message, as it arrives: the text, the HTML (when it
 * has formatting), files attached, and names of a draft's own files to keep.
 * Pictures pasted into the HTML arrive as data: URLs and leave as inline
 * parts (cid:), which is how mail clients show them; a data: URL in mail is
 * blocked by most.
 */
type composedMail struct {
	Text  string         `json:"text"`
	HTML  string         `json:"html,omitempty"`
	Files []composedFile `json:"files,omitempty"`
	Keep  []string       `json:"keep,omitempty"`
	// Thread: files already in the thread to attach again.
	Thread []inbox.ThreadFile `json:"thread,omitempty"`
	// NoTrail: send without the earlier emails under the reply (the default is with them).
	NoTrail bool `json:"noTrail,omitempty"`
	// Signature: the signature block as the editor held it at the end of html. See inbox.MailBody.Signature.
	Signature string `json:"signature,omitempty"`
}

type composedFile struct {
	Name     string `json:"name"`
	Mimetype string `json:"mimetype"`
	Data     string `json:"data"` // base64
}

// Composed mail can carry files: base64 of 18 MB, plus the rest.
const composedLimit = 26 << 20

// slackMessageLimit is the body of a Slack direct message with files: 50 MB of file as base64 (a third larger) and the text.
const slackMessageLimit = (50<<20)*4/3 + 1<<20

var dataImg = regexp.MustCompile(`src="data:(image/[a-z0-9.+-]+);base64,([A-Za-z0-9+/=\s]+)"`)

func (c composedMail) body() (inbox.MailBody, error) {
	if len(c.Thread) > 30 {
		return inbox.MailBody{}, fmt.Errorf("too many files")
	}
	b := inbox.MailBody{Text: c.Text, Keep: c.Keep, FromThread: c.Thread, NoTrail: c.NoTrail, Signature: c.Signature}
	html := strings.TrimSpace(c.HTML)
	if html != "" {
		n := 0
		var bad error
		html = dataImg.ReplaceAllStringFunc(html, func(m string) string {
			p := dataImg.FindStringSubmatch(m)
			data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(p[2]), ""))
			if err != nil {
				bad = fmt.Errorf("a pasted picture could not be read")
				return m
			}
			n++
			cid := fmt.Sprintf("wm-img-%d@work-manager", n)
			ext := strings.TrimPrefix(p[1], "image/")
			b.Inline = append(b.Inline, inbox.MailFile{Name: fmt.Sprintf("image-%d.%s", n, ext), Mimetype: p[1], ContentID: cid, Data: data})
			return `src="cid:` + cid + `"`
		})
		if bad != nil {
			return b, bad
		}
		b.HTML = `<div dir="ltr">` + html + `</div>`
	}
	for _, f := range c.Files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return b, fmt.Errorf("%s could not be read", f.Name)
		}
		b.Files = append(b.Files, inbox.MailFile{Name: f.Name, Mimetype: f.Mimetype, Data: data})
	}
	return b, nil
}
