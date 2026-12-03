package inbox

import (
	"context"
	"fmt"
	"html"
	"net/mail"
	"net/url"
	"strings"
)

/**
 * The earlier emails, under a Gmail reply.
 *
 * Outlook's reply is made by Outlook (Graph's replyAll), which puts the conversation under the new text. Gmail's
 * is built here from the raw message, and it carried only the new text: the people on the thread got one email
 * with none of the trail. Now each reply (sent, or kept as a draft) ends with the earlier messages, newest first,
 * the way Gmail does it:
 *
 *   On Mon, 26 Oct 2026 at 5:30 pm, Priya Nair <priya@acme.example> wrote:
 *   > what she wrote
 *   > ...
 *
 * In the plain text each line starts with "> " (and a quoted message's own quoting is one level deeper). In the
 * HTML, each message sits in an indented block with a left rule, in a <blockquote class="gmail_quote">. A message
 * of yours that is still a draft on the thread is not part of what was said and is left out. The trail is cut at
 * quoteMaxBytes so a very long thread cannot make an email too large (the newest messages are kept).
 */

// quoteMaxBytes caps the quoted text (the HTML copy is about the same again).
const quoteMaxBytes = 60 << 10

// quoteLead is the line that introduces a quoted message: "On <date>, <who> wrote:".
func quoteLead(m gmailMessage) string {
	from := header(m, "From")
	when := ""
	if t, err := mail.ParseDate(header(m, "Date")); err == nil {
		when = t.Format("Mon, 2 Jan 2006 at 3:04 pm")
	} else if d := strings.TrimSpace(header(m, "Date")); d != "" {
		when = d
	}
	switch {
	case when != "" && from != "":
		return fmt.Sprintf("On %s, %s wrote:", when, from)
	case from != "":
		return from + " wrote:"
	case when != "":
		return "On " + when + ", someone wrote:"
	}
	return "Earlier message:"
}

// quotedMessage is one earlier message, ready to be put under a reply.
type quotedMessage struct {
	lead, text, html string
}

// quoteThread turns a thread's messages (oldest first) into what goes under a reply: the plain text and the HTML.
// Newest first, so the message being answered is closest to the new text. Drafts are skipped.
func quoteThread(msgs []gmailMessage) (text, htmlOut string) {
	parts, _ := trailParts(msgs)
	var tb, hb strings.Builder
	for _, p := range parts {
		tb.WriteString("\n" + p.lead + "\n")
		for _, line := range strings.Split(p.text, "\n") {
			if strings.HasPrefix(line, ">") {
				tb.WriteString(">" + line + "\n")
			} else {
				tb.WriteString("> " + line + "\n")
			}
		}
		fmt.Fprintf(&hb, `<div class="gmail_quote"><div dir="ltr" class="gmail_attr">%s<br></div><blockquote class="gmail_quote" style="margin:0px 0px 0px 0.8ex;border-left:1px solid rgb(204,204,204);padding-left:1ex">%s</blockquote></div>`,
			html.EscapeString(p.lead), strings.ReplaceAll(html.EscapeString(p.text), "\n", "<br>"))
	}
	return tb.String(), hb.String()
}

// withQuotedThread puts the earlier messages under the body's own text (and under its HTML, when it has one).
// A body with nothing to quote under it is returned as it was.
func withQuotedThread(body MailBody, msgs []gmailMessage) MailBody {
	qt, qh := quoteThread(msgs)
	if qt == "" {
		return body
	}
	out := body
	out.Text = strings.TrimRight(body.Text, "\n ") + "\n" + qt
	if strings.TrimSpace(body.HTML) != "" {
		out.HTML = body.HTML + "<br>" + qh
	}
	return out
}

// quotedReplyBody reads the thread and returns the body with the earlier messages under it. If the thread cannot
// be read the body goes as it was: a reply is never refused for want of a quote.
func (g *Gmail) quotedReplyBody(ctx context.Context, threadID string, body MailBody) MailBody {
	if body.NoTrail {
		return body
	}
	token, err := g.Token(ctx)
	if err != nil {
		return body
	}
	var thread struct {
		Messages []gmailMessage `json:"messages"`
	}
	if err := g.get(ctx, token, "/threads/"+threadID, url.Values{"format": {"full"}}, &thread); err != nil {
		return body
	}
	return withQuotedThread(body, thread.Messages)
}

// TrailPreview is the earlier emails that would go under a reply, as the reader sees them: who wrote each, when, and the
// text. It is built by the same quoteThread that builds what is sent, so what is shown is what goes out.
type TrailPreview struct {
	Messages []TrailMessage `json:"messages"`
	// Cut is how many of the oldest were left out to keep the email a sane size (see quoteMaxBytes).
	Cut int `json:"cut,omitempty"`
}

// TrailMessage is one earlier email in a TrailPreview, newest first.
type TrailMessage struct {
	Lead string `json:"lead"`
	Text string `json:"text"`
}

// trailParts is quoteThread's selection, before it is formatted: newest first, with the oldest dropped past the cap.
func trailParts(msgs []gmailMessage) (kept []quotedMessage, cut int) {
	var parts []quotedMessage
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if hasLabel(m, "DRAFT") {
			continue
		}
		var h, t string
		var att []GmailAttachment
		walkParts(m.Payload, &h, &t, &att)
		if strings.TrimSpace(t) == "" && h != "" {
			t = stripTags(h)
		}
		t = strings.TrimSpace(strings.ReplaceAll(t, "\r\n", "\n"))
		if t == "" {
			t = strings.TrimSpace(m.Snippet)
		}
		if t == "" {
			continue
		}
		parts = append(parts, quotedMessage{lead: quoteLead(m), text: t})
	}
	used := 0
	for i, p := range parts {
		if used+len(p.text) > quoteMaxBytes && used > 0 {
			return kept, len(parts) - i
		}
		used += len(p.text)
		kept = append(kept, p)
	}
	return kept, 0
}

// TrailFor reads the thread and returns the trail a reply on it would carry.
func (g *Gmail) TrailFor(ctx context.Context, threadID string) (TrailPreview, error) {
	token, err := g.Token(ctx)
	if err != nil {
		return TrailPreview{}, err
	}
	var thread struct {
		Messages []gmailMessage `json:"messages"`
	}
	if err := g.get(ctx, token, "/threads/"+threadID, url.Values{"format": {"full"}}, &thread); err != nil {
		return TrailPreview{}, err
	}
	kept, cut := trailParts(thread.Messages)
	out := TrailPreview{Messages: []TrailMessage{}, Cut: cut}
	for _, p := range kept {
		out.Messages = append(out.Messages, TrailMessage{Lead: p.lead, Text: p.text})
	}
	return out, nil
}
