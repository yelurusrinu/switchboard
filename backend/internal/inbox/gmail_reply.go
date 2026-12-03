package inbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

/**
 * Replying to a Gmail thread as you, from the Inbox (or the assistant after
 * you approve the draft). A reply, not a new mail: it keeps the thread
 * (threadId, In-Reply-To, References), answers the latest message you did not
 * write, and goes to everyone on it except you (reply-all), which is what
 * someone replying from Gmail to a client thread almost always wants.
 *
 * Sent with gmail.modify, which the Inbox already holds for "mark read":
 * no new permission, no reconnect.
 */

// GmailReplyPlan is who a reply goes to and in answer to what.
type GmailReplyPlan struct {
	To, Cc     []string
	Subject    string
	InReplyTo  string
	References string
	ThreadID   string
}

// planGmailReply works out the reply from the thread's messages (oldest first).
func planGmailReply(msgs []gmailMessage, me string) (GmailReplyPlan, error) {
	if len(msgs) == 0 {
		return GmailReplyPlan{}, errors.New("the thread is empty")
	}
	me = strings.ToLower(strings.TrimSpace(me))
	isMe := func(addr string) bool { return me != "" && strings.EqualFold(addr, me) }
	// Answer the newest message someone else wrote; if you wrote them all
	// (a follow-up), answer your own last one, to the same people.
	target := msgs[len(msgs)-1]
	for i := len(msgs) - 1; i >= 0; i-- {
		if from := firstAddress(header(msgs[i], "From")); !isMe(from) && !hasLabel(msgs[i], "SENT") {
			target = msgs[i]
			break
		}
	}
	seen := map[string]bool{}
	add := func(list *[]string, raw string) {
		for _, a := range addresses(raw) {
			k := strings.ToLower(a.Address)
			if isMe(k) || seen[k] {
				continue
			}
			seen[k] = true
			*list = append(*list, a.String())
		}
	}
	var plan GmailReplyPlan
	from := header(target, "Reply-To")
	if from == "" {
		from = header(target, "From")
	}
	add(&plan.To, from)
	add(&plan.To, header(target, "To"))
	add(&plan.Cc, header(target, "Cc"))
	if len(plan.To) == 0 && len(plan.Cc) > 0 {
		plan.To, plan.Cc = plan.Cc, nil
	}
	if len(plan.To) == 0 {
		return plan, errors.New("no one to reply to on this thread")
	}
	subject := header(msgs[0], "Subject")
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(subject)), "re:") {
		subject = "Re: " + subject
	}
	plan.Subject = subject
	plan.InReplyTo = header(target, "Message-ID")
	if plan.InReplyTo == "" {
		plan.InReplyTo = header(target, "Message-Id")
	}
	refs := strings.TrimSpace(header(target, "References"))
	if plan.InReplyTo != "" {
		refs = strings.TrimSpace(refs + " " + plan.InReplyTo)
	}
	plan.References = refs
	plan.ThreadID = target.ThreadID
	return plan, nil
}

func addresses(raw string) []*mail.Address {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	list, err := mail.ParseAddressList(raw)
	if err != nil {
		// A header Go's parser will not take (odd quoting): fall back to one
		// address per comma-separated piece that has an @.
		for _, part := range strings.Split(raw, ",") {
			if a, err := mail.ParseAddress(strings.TrimSpace(part)); err == nil {
				list = append(list, a)
			}
		}
	}
	return list
}

func firstAddress(raw string) string {
	if a := addresses(raw); len(a) > 0 {
		return strings.ToLower(a[0].Address)
	}
	return ""
}

// buildReplyMIME is the raw RFC 2822 message Gmail's send takes.
func buildReplyMIME(plan GmailReplyPlan, from, body string) []byte {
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
	h("Content-Type", `text/plain; charset="UTF-8"`)
	h("Content-Transfer-Encoding", "8bit")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n"))
	b.WriteString("\r\n")
	return b.Bytes()
}

// Reply sends text as a reply on the thread. me is your address (to leave
// you off the recipients); it returns the plan it used, for the caller to show.
// ReplyRecipients overrides who a reply goes to (the person edited the list).
type ReplyRecipients struct {
	To, Cc []string
}

// PlanReply is who a reply would go to by default (reply-all minus you),
// for the composer to show and let the person edit.
func (g *Gmail) PlanReply(ctx context.Context, threadID, me string) (GmailReplyPlan, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return GmailReplyPlan{}, err
	}
	var thread struct {
		Messages []gmailMessage `json:"messages"`
	}
	q := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "To", "Cc", "Reply-To", "Subject", "Message-ID", "Message-Id", "References"}}
	if err := g.get(ctx, token, "/threads/"+threadID, q, &thread); err != nil {
		return GmailReplyPlan{}, err
	}
	return planGmailReply(thread.Messages, me)
}

// cleanAddresses keeps well-formed addresses, once each.
func cleanAddresses(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range list {
		for _, a := range addresses(raw) {
			k := strings.ToLower(a.Address)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, a.String())
		}
	}
	return out
}

func (g *Gmail) Reply(ctx context.Context, threadID, me string, body MailBody, override ...ReplyRecipients) (GmailReplyPlan, error) {
	if body.size() > maxSendBytes {
		return GmailReplyPlan{}, errors.New("the files are too large to send (18 MB at most)")
	}
	token, err := g.Token(ctx)
	if err != nil {
		return GmailReplyPlan{}, err
	}
	plan, err := g.PlanReply(ctx, threadID, me)
	if err != nil && len(override) == 0 {
		return plan, err
	}
	// The person's list wins: threading stays, recipients are theirs.
	if len(override) > 0 {
		plan.To, plan.Cc = cleanAddresses(override[0].To), cleanAddresses(override[0].Cc)
		if len(plan.To) == 0 && len(plan.Cc) > 0 {
			plan.To, plan.Cc = plan.Cc, nil
		}
		if len(plan.To) == 0 {
			return plan, errors.New("add at least one recipient")
		}
	}
	if err := g.fetchThreadFiles(ctx, &body); err != nil {
		return plan, err
	}
	// The message as Gmail would send it (its markup, the provider's own signature), then the earlier emails under it, as in
	// Gmail: the people on the thread get the trail.
	body = g.asGmailSends(ctx, token, me, body)
	body = g.quotedReplyBody(ctx, threadID, body)
	raw := buildMessage(plan, g.fromFor(ctx, token, me), body)
	payload, _ := json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw), "threadId": plan.ThreadID})
	base := g.Base
	if base == "" {
		base = gmailAPI
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/messages/send", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	if err := gmailHold(g.limitKey()); err != nil {
		return plan, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return plan, err
	}
	if res.StatusCode == http.StatusTooManyRequests {
		defer res.Body.Close()
		return plan, gmailLimited(g.limitKey(), res)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden {
		return plan, errors.New("Gmail refused to send: reconnect Gmail in Preferences → Connectors to allow sending")
	}
	if res.StatusCode != http.StatusOK {
		return plan, fmt.Errorf("Gmail send: HTTP %d", res.StatusCode)
	}
	return plan, nil
}

/**
 * Forward sends the thread on to someone: your note, then the conversation as
 * Gmail quotes it ("---------- Forwarded message ---------"), in the same
 * thread on your side, with the thread's files attached (as Gmail does).
 * Pictures shown inside a message's HTML (cid:) are not files and are left
 * out; so is the lot past 20 MB, which Gmail would refuse (25 MB, encoded).
 */
func (g *Gmail) Forward(ctx context.Context, threadID, me string, to []string, note MailBody) error {
	token, err := g.Token(ctx)
	if err != nil {
		return err
	}
	// From the name Gmail sends this account as, and the note shaped the way Gmail would send it, like any other message.
	raw, err := g.buildForward(ctx, threadID, g.fromFor(ctx, token, me), to, g.asGmailSends(ctx, token, me, note))
	if err != nil {
		return err
	}
	return g.sendRaw(ctx, token, threadID, raw)
}

// buildForward is the message Forward sends, without sending it.
func (g *Gmail) buildForward(ctx context.Context, threadID, me string, to []string, note MailBody) ([]byte, error) {
	if note.size() > maxSendBytes {
		return nil, errors.New("the files are too large to send (18 MB at most)")
	}
	token, err := g.Token(ctx)
	if err != nil {
		return nil, err
	}
	var thread struct {
		Messages []gmailMessage `json:"messages"`
	}
	if err := g.get(ctx, token, "/threads/"+threadID, url.Values{"format": {"full"}}, &thread); err != nil {
		return nil, err
	}
	if len(thread.Messages) == 0 {
		return nil, errors.New("the thread is empty")
	}
	var quoted strings.Builder
	var files []fwdFile
	var sent []gmailMessage
	for _, m := range thread.Messages {
		// A draft on the thread is not part of what was said.
		if !hasLabel(m, "DRAFT") {
			sent = append(sent, m)
		}
	}
	if len(sent) == 0 {
		return nil, errors.New("the thread is empty")
	}
	thread.Messages = sent
	seenFile := map[string]bool{}
	for _, m := range thread.Messages {
		var html, text string
		var att []GmailAttachment
		walkParts(m.Payload, &html, &text, &att)
		if strings.TrimSpace(text) == "" && html != "" {
			text = stripTags(html)
		}
		fmt.Fprintf(&quoted, "\n---------- Forwarded message ---------\nFrom: %s\nDate: %s\nSubject: %s\nTo: %s\n", header(m, "From"), header(m, "Date"), header(m, "Subject"), header(m, "To"))
		if cc := header(m, "Cc"); cc != "" {
			fmt.Fprintf(&quoted, "Cc: %s\n", cc)
		}
		quoted.WriteString("\n" + strings.TrimSpace(text) + "\n")
		for _, a := range att {
			// The same file quoted down a thread goes once.
			key := a.Name + "|" + strconv.Itoa(a.Size)
			if a.IsFile(html) && !seenFile[key] {
				seenFile[key] = true
				files = append(files, fwdFile{messageID: m.ID, GmailAttachment: a})
			}
		}
	}
	var attached []mimeFile
	total := 0
	for _, f := range files {
		if total+f.Size > maxForwardBytes {
			fmt.Fprintf(&quoted, "\n(Not attached, too large to forward: %s)\n", f.Name)
			continue
		}
		data, err := g.Attachment(ctx, f.messageID, f.ID)
		if err != nil {
			return nil, fmt.Errorf("reading attachment %s: %w", f.Name, err)
		}
		total += len(data)
		attached = append(attached, mimeFile{name: f.Name, mimetype: f.Mimetype, data: data})
	}
	last := thread.Messages[len(thread.Messages)-1]
	subject := header(thread.Messages[0], "Subject")
	if !strings.HasPrefix(strings.ToLower(subject), "fwd:") {
		subject = "Fwd: " + subject
	}
	plan := GmailReplyPlan{To: to, Subject: subject, ThreadID: threadID, InReplyTo: header(last, "Message-ID")}
	plan.References = strings.TrimSpace(header(last, "References") + " " + plan.InReplyTo)
	// The note (text, and its HTML when formatted) above the quoted thread;
	// the thread's files and yours attached.
	body := note
	body.Text = strings.TrimSpace(note.Text) + "\n" + quoted.String()
	if strings.TrimSpace(note.HTML) != "" {
		body.HTML = note.HTML + "<br><div>" + strings.ReplaceAll(html.EscapeString(quoted.String()), "\n", "<br>") + "</div>"
	}
	for _, a := range attached {
		body.Files = append(body.Files, MailFile{Name: a.name, Mimetype: a.mimetype, Data: a.data})
	}
	return buildMessage(plan, me, body), nil
}

// sendRaw sends a built message on the thread.
func (g *Gmail) sendRaw(ctx context.Context, token, threadID string, raw []byte) error {
	payload, _ := json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw), "threadId": threadID})
	base := g.Base
	if base == "" {
		base = gmailAPI
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/messages/send", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	if err := gmailHold(g.limitKey()); err != nil {
		return err
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusTooManyRequests {
		defer res.Body.Close()
		return gmailLimited(g.limitKey(), res)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Gmail send: HTTP %d", res.StatusCode)
	}
	return nil
}

var tagRe = regexp.MustCompile(`(?s)<[^>]+>`)

// stripTags turns an HTML body into text with its paragraphs and line
// breaks kept (htmlUnescape alone folds all whitespace into one line).
func stripTags(html string) string {
	return tidyText(htmlToText(html))
}

const maxForwardBytes = 20 << 20

type fwdFile struct {
	messageID string
	GmailAttachment
}

type mimeFile struct {
	name, mimetype string
	data           []byte
}

// buildMixedMIME is buildReplyMIME with files: multipart/mixed, the text
// first, each file base64 in 76-column lines. No files: the plain message.
func buildMixedMIME(plan GmailReplyPlan, from, body string, files []mimeFile) []byte {
	if len(files) == 0 {
		return buildReplyMIME(plan, from, body)
	}
	plain := buildReplyMIME(plan, from, body)
	// Headers of the plain one, minus its Content-* lines; the body after.
	head, text, _ := strings.Cut(string(plain), "\r\n\r\n")
	var b bytes.Buffer
	for _, line := range strings.Split(head, "\r\n") {
		if !strings.HasPrefix(line, "Content-Type:") && !strings.HasPrefix(line, "Content-Transfer-Encoding:") {
			b.WriteString(line + "\r\n")
		}
	}
	boundary := fmt.Sprintf("wm-%d", time.Now().UnixNano())
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n", boundary)
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, text)
	for _, f := range files {
		mt := f.mimetype
		if mt == "" {
			mt = "application/octet-stream"
		}
		name := mime.QEncoding.Encode("utf-8", f.name)
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", boundary, mt, name, name)
		enc := base64.StdEncoding.EncodeToString(f.data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes()
}

// fetchThreadFiles reads the thread's files a reply asks to carry again and
// attaches them (after the person's own), within the size limit.
func (g *Gmail) fetchThreadFiles(ctx context.Context, body *MailBody) error {
	for _, f := range body.FromThread {
		if f.MessageID == "" || f.AttachmentID == "" || strings.ContainsAny(f.MessageID, "/?#") {
			continue
		}
		data, err := g.Attachment(ctx, f.MessageID, f.AttachmentID)
		if err != nil {
			return fmt.Errorf("reading %s from the thread: %w", f.Name, err)
		}
		body.Files = append(body.Files, MailFile{Name: f.Name, Mimetype: f.Mimetype, Data: data})
		if body.size() > maxSendBytes {
			return errors.New("with the thread's files it is too large to send (18 MB at most): leave some out")
		}
	}
	return nil
}
