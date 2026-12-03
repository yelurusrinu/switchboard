package inbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

/**
 * Editing a Gmail draft from the Inbox: the one saved on a thread (in Gmail,
 * on your phone, or by an agent). Opened with its text and recipients; saved
 * back in place (it stays a draft, in Gmail too), or sent as it now is.
 *
 * gmail.modify covers drafts (read, update, send): no new permission.
 * Saved as plain text, like the Inbox's replies: a draft written in Gmail
 * with formatting loses it once saved from here.
 */

// GmailDraft is a draft as the editor shows it.
type GmailDraft struct {
	DraftID   string   `json:"draftId"`
	MessageID string   `json:"messageId"`
	To        []string `json:"to"`
	Cc        []string `json:"cc"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text"`
	// HTML is the draft's formatted body ("" when it is text only), for the rich editor.
	HTML string `json:"html"`
	// Files already on the draft (pictures in the HTML and attachments); kept when it is saved.
	Files []GmailAttachment `json:"files"`
	// Headers kept so a saved or sent draft stays a reply on the thread.
	inReplyTo, references, threadID string
	// from is the draft's own From header (its sender, name and all), kept when it is rewritten.
	from string
}

func (g *Gmail) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (g *Gmail) base() string {
	if g.Base != "" {
		return g.Base
	}
	return gmailAPI
}

func (g *Gmail) do(ctx context.Context, token, method, path string, body any, out any) error {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	if err := gmailHold(g.limitKey()); err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, method, g.base()+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return gmailLimited(g.limitKey(), res)
	}
	if res.StatusCode == http.StatusForbidden {
		return errors.New("Gmail refused: reconnect Gmail in Preferences → Connectors")
	}
	if res.StatusCode == http.StatusNotFound {
		return errors.New("that draft is gone from Gmail (sent or deleted there)")
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("Gmail %s: HTTP %d", path, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// findDraft finds the draft whose message is messageID, on threadID.
func (g *Gmail) findDraft(ctx context.Context, token, threadID, messageID string) (GmailDraft, error) {
	return g.findDraftOpt(ctx, token, threadID, messageID, false)
}

// findDraftOpt: with soleOK, a message id that no longer exists still finds the
// thread's draft when the thread has exactly one (Gmail gives a draft a new
// message id each time it changes, so a screen a few minutes old holds a stale
// one). Only for reading, editing and discarding: never for sending, where
// sending a version you did not see cannot be undone.
func (g *Gmail) findDraftOpt(ctx context.Context, token, threadID, messageID string, soleOK bool) (GmailDraft, error) {
	page := ""
	var onThread []string
	for i := 0; i < 10; i++ {
		var list struct {
			Drafts []struct {
				ID      string `json:"id"`
				Message struct {
					ID       string `json:"id"`
					ThreadID string `json:"threadId"`
				} `json:"message"`
			} `json:"drafts"`
			Next string `json:"nextPageToken"`
		}
		q := url.Values{"maxResults": {"500"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		if err := g.get(ctx, token, "/drafts", q, &list); err != nil {
			return GmailDraft{}, err
		}
		for _, d := range list.Drafts {
			if d.Message.ThreadID == threadID {
				onThread = append(onThread, d.ID)
			}
			if d.Message.ID != messageID {
				continue
			}
			if d.Message.ThreadID != threadID {
				return GmailDraft{}, errors.New("that draft is on another thread")
			}
			return g.readDraft(ctx, token, d.ID)
		}
		if page = list.Next; page == "" {
			break
		}
	}
	if soleOK && len(onThread) == 1 {
		return g.readDraft(ctx, token, onThread[0])
	}
	return GmailDraft{}, ErrDraftGone
}

// ErrDraftGone: the draft is no longer in Gmail (sent or deleted there), or the thread has more than one and
// none is the one asked for.
var ErrDraftGone = errors.New("that draft is gone from Gmail (sent or deleted there)")

// readDraft reads one draft by its draft id, in full.
func (g *Gmail) readDraft(ctx context.Context, token, draftID string) (GmailDraft, error) {
	var full struct {
		ID      string       `json:"id"`
		Message gmailMessage `json:"message"`
	}
	if err := g.get(ctx, token, "/drafts/"+draftID, url.Values{"format": {"full"}}, &full); err != nil {
		return GmailDraft{}, err
	}
	m := full.Message
	var html, text string
	var att []GmailAttachment
	walkParts(m.Payload, &html, &text, &att)
	if strings.TrimSpace(text) == "" && html != "" {
		text = stripTags(html)
	}
	return GmailDraft{
		DraftID: draftID, MessageID: m.ID,
		To: cleanAddresses([]string{header(m, "To")}), Cc: cleanAddresses([]string{header(m, "Cc")}),
		Subject: header(m, "Subject"), Text: strings.TrimRight(text, "\r\n "), HTML: html, Files: att,
		inReplyTo: header(m, "In-Reply-To"), references: header(m, "References"), threadID: m.ThreadID,
		from: header(m, "From"),
	}, nil
}

// Draft reads a thread's draft for editing.
func (g *Gmail) Draft(ctx context.Context, threadID, messageID string) (GmailDraft, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return GmailDraft{}, err
	}
	d, err := g.findDraftOpt(ctx, token, threadID, messageID, true)
	if d.To == nil {
		d.To = []string{}
	}
	if d.Cc == nil {
		d.Cc = []string{}
	}
	return d, err
}

// SaveDraft replaces the draft's text and recipients, keeping it a reply on
// the thread; send also sends it. It returns the draft's new message id
// (Gmail gives an updated draft a new one).
func (g *Gmail) SaveDraft(ctx context.Context, threadID, messageID, me string, body MailBody, rcpt ReplyRecipients, send bool) (string, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return "", err
	}
	d, err := g.findDraftOpt(ctx, token, threadID, messageID, !send)
	if err != nil {
		return "", err
	}
	plan := GmailReplyPlan{
		To: cleanAddresses(rcpt.To), Cc: cleanAddresses(rcpt.Cc),
		Subject: d.Subject, InReplyTo: d.inReplyTo, References: d.references, ThreadID: d.threadID,
	}
	if send && len(plan.To)+len(plan.Cc) == 0 {
		return "", errors.New("add at least one recipient")
	}
	if len(plan.To) == 0 && len(plan.Cc) > 0 {
		plan.To, plan.Cc = plan.Cc, nil
	}
	// Its own pictures and files stay unless the editor dropped them (it
	// sends the ids to keep; a picture no longer in the HTML is gone).
	for _, a := range d.Files {
		if !keepFile(body, a) {
			continue
		}
		data, err := g.Attachment(ctx, d.MessageID, a.ID)
		if err != nil {
			return "", fmt.Errorf("reading %s from the draft: %w", a.Name, err)
		}
		f := MailFile{Name: a.Name, Mimetype: a.Mimetype, ContentID: strings.Trim(a.ContentID, "<>"), Data: data}
		if f.ContentID != "" && strings.Contains(body.HTML, "cid:"+f.ContentID) {
			body.Inline = append(body.Inline, f)
		} else if a.IsFile(body.HTML) {
			f.ContentID = ""
			body.Files = append(body.Files, f)
		}
	}
	if body.size() > maxSendBytes {
		return "", errors.New("the files are too large to send (18 MB at most)")
	}
	// A draft is kept without the earlier emails, so a long thread stays short enough to edit. When it is SENT the
	// people on the thread get the trail under the new text, as with any reply (an unsent draft is never quoted).
	body = g.asGmailSends(ctx, token, me, body)
	if send {
		body = g.quotedReplyBody(ctx, d.threadID, body)
	}
	raw := base64.RawURLEncoding.EncodeToString(buildMessage(plan, g.fromFor(ctx, token, me), body))
	var updated struct {
		ID      string `json:"id"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	req := map[string]any{"id": d.DraftID, "message": map[string]string{"raw": raw, "threadId": d.threadID}}
	if err := g.do(ctx, token, http.MethodPut, "/drafts/"+d.DraftID, req, &updated); err != nil {
		return "", err
	}
	if !send {
		return updated.Message.ID, nil
	}
	if err := g.do(ctx, token, http.MethodPost, "/drafts/send", map[string]string{"id": d.DraftID}, nil); err != nil {
		return "", err
	}
	return "", nil
}

// DeleteDraft discards the thread's draft (messageID is the draft's message)
// in Gmail. It is deleted, not trashed: Gmail keeps no copy of a discarded draft.
func (g *Gmail) DeleteDraft(ctx context.Context, threadID, messageID string) error {
	token, err := g.Token(ctx)
	if err != nil {
		return err
	}
	d, err := g.findDraftOpt(ctx, token, threadID, messageID, true)
	if err != nil {
		return err
	}
	return g.do(ctx, token, http.MethodDelete, "/drafts/"+d.DraftID, nil, nil)
}

// keepFile: the draft's file is still wanted (its name is in Keep, or it is a
// picture the HTML still shows).
func keepFile(b MailBody, a GmailAttachment) bool {
	// By name: Gmail's attachment ids change from one read to the next.
	for _, name := range b.Keep {
		if name == a.Name {
			return true
		}
	}
	cid := strings.Trim(a.ContentID, "<>")
	return cid != "" && strings.Contains(b.HTML, "cid:"+cid)
}

// SendDraftAsIs sends the thread's draft exactly as Gmail has it (its own
// formatting, files and recipients), without rebuilding it.
func (g *Gmail) SendDraftAsIs(ctx context.Context, threadID, messageID string, noTrail ...bool) error {
	token, err := g.Token(ctx)
	if err != nil {
		return err
	}
	d, err := g.findDraft(ctx, token, threadID, messageID)
	if err != nil {
		return err
	}
	if len(d.To)+len(d.Cc) == 0 {
		return errors.New("the draft has no recipients: edit it to add some")
	}
	// Exactly as it stands (formatting, files, recipients), plus the trail it was saved without: the draft is
	// written back with the earlier emails under its own text and then sent. If the thread cannot be read, or the
	// draft already carries a quoted trail, it goes as it is.
	if len(noTrail) > 0 && noTrail[0] {
		// The person chose to send it without the earlier emails: exactly as the draft stands.
	} else if trailed, ok := g.draftWithTrail(ctx, token, d); ok {
		if err := g.do(ctx, token, http.MethodPut, "/drafts/"+d.DraftID, trailed, nil); err != nil {
			return err
		}
	}
	return g.do(ctx, token, http.MethodPost, "/drafts/send", map[string]string{"id": d.DraftID}, nil)
}

// GooglePeople are this account's contacts and "other contacts" (people you
// have emailed), as name and address, from the People API. Needs
// contacts.readonly / contacts.other.readonly and the API enabled on the
// Google project; otherwise empty.
func (g *Gmail) GooglePeople(ctx context.Context, me string) ([][2]string, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var out [][2]string
	seen := map[string]bool{}
	type person struct {
		Names []struct {
			DisplayName string `json:"displayName"`
		} `json:"names"`
		Emails []struct {
			Value string `json:"value"`
		} `json:"emailAddresses"`
	}
	add := func(p person) {
		name := ""
		if len(p.Names) > 0 {
			name = p.Names[0].DisplayName
		}
		for _, e := range p.Emails {
			a := strings.ToLower(strings.TrimSpace(e.Value))
			if a == "" || !strings.Contains(a, "@") || seen[a] || strings.EqualFold(a, me) {
				continue
			}
			seen[a] = true
			out = append(out, [2]string{strings.TrimSpace(name), a})
		}
	}
	fetch := func(path string, q url.Values, list string) error {
		for page := 0; page < 20; page++ {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://people.googleapis.com/v1/"+path+"?"+q.Encode(), nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if err := gmailHold(g.limitKey()); err != nil {
				return err
			}
			res, err := g.client().Do(req)
			if err != nil {
				return err
			}
			if res.StatusCode == http.StatusTooManyRequests {
				defer res.Body.Close()
				return gmailLimited(g.limitKey(), res)
			}
			var body map[string]json.RawMessage
			_ = json.NewDecoder(res.Body).Decode(&body)
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return fmt.Errorf("Google People %s: HTTP %d", path, res.StatusCode)
			}
			var people []person
			_ = json.Unmarshal(body[list], &people)
			for _, p := range people {
				add(p)
			}
			var next string
			_ = json.Unmarshal(body["nextPageToken"], &next)
			if next == "" {
				return nil
			}
			q.Set("pageToken", next)
		}
		return nil
	}
	errA := fetch("otherContacts", url.Values{"readMask": {"names,emailAddresses"}, "pageSize": {"1000"}}, "otherContacts")
	errB := fetch("people/me/connections", url.Values{"personFields": {"names,emailAddresses"}, "pageSize": {"1000"}}, "connections")
	if errA != nil && errB != nil {
		return out, errA
	}
	return out, nil
}

// draftWithTrail is the request that rewrites a stored draft with the earlier emails under its text: same
// recipients, subject, threading, formatting and files, and nothing else changed. ok is false when there is
// nothing to add (the trail is already there, the thread has no earlier mail, or it cannot be read), in which
// case the draft is sent untouched.
func (g *Gmail) draftWithTrail(ctx context.Context, token string, d GmailDraft) (map[string]any, bool) {
	if strings.Contains(d.Text, "wrote:\n>") || strings.Contains(d.HTML, "gmail_quote") {
		return nil, false
	}
	body := MailBody{Text: d.Text, HTML: d.HTML}
	trailed := g.quotedReplyBody(ctx, d.threadID, body)
	if trailed.Text == body.Text && trailed.HTML == body.HTML {
		return nil, false
	}
	// Its own pictures and files stay on it.
	for _, a := range d.Files {
		data, err := g.Attachment(ctx, d.MessageID, a.ID)
		if err != nil {
			return nil, false
		}
		f := MailFile{Name: a.Name, Mimetype: a.Mimetype, ContentID: strings.Trim(a.ContentID, "<>"), Data: data}
		if f.ContentID != "" && strings.Contains(d.HTML, "cid:"+f.ContentID) {
			trailed.Inline = append(trailed.Inline, f)
		} else if a.IsFile(d.HTML) {
			f.ContentID = ""
			trailed.Files = append(trailed.Files, f)
		}
	}
	if trailed.size() > maxSendBytes {
		return nil, false
	}
	plan := GmailReplyPlan{To: d.To, Cc: d.Cc, Subject: d.Subject, InReplyTo: d.inReplyTo, References: d.references, ThreadID: d.threadID}
	me := d.from
	raw := base64.RawURLEncoding.EncodeToString(buildMessage(plan, me, trailed))
	return map[string]any{"id": d.DraftID, "message": map[string]string{"raw": raw, "threadId": d.threadID}}, true
}
