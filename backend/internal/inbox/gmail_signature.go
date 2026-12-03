package inbox

import (
	"context"
	"html"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The Gmail signature on a draft the app or an agent saves.
 *
 * A draft made from text alone was a plain-text message: no HTML, so no signature, and no pictures in it (a signature's logo is
 * an image). The person's own signature is read from Gmail (users.settings.sendAs: gmail.readonly and gmail.modify already allow
 * reading it, so no new permission) and put under the text as HTML, the way Gmail itself does when you start a draft, so it shows
 * in Gmail, in the draft editor here, and in what the recipient gets. Its pictures are the hosted ones Gmail keeps for it; they
 * stay links, as they do when Gmail makes the draft.
 *
 * Best effort: an account whose signature cannot be read (no permission, a network error) gets the draft as before.
 * Outlook has no signature in its API, so an Outlook draft is unchanged.
 */

type sigEntry struct {
	html string
	// name is the display name Gmail sends this address as ("Bhargava Chinthoju"), for the From header.
	name string
	at   time.Time
}

var (
	sigMu    sync.Mutex
	sigCache = map[string]sigEntry{}
)

const sigTTL = 10 * time.Minute

// ForgetSignatures drops the kept copies (a person changed their signature in Gmail and wants it now; tests).
func ForgetSignatures() {
	sigMu.Lock()
	sigCache = map[string]sigEntry{}
	sigMu.Unlock()
}

// signatureFor is the HTML of the signature this account sends with, "" when it has none or it cannot be read.
func (g *Gmail) signatureFor(ctx context.Context, token, me string) string {
	sig, _ := g.sendAsFor(ctx, token, me)
	return sig
}

// fromFor is the From header Gmail itself would send this account's mail with: `Bhargava Chinthoju <bhargava@equal.in>`, or the bare
// address when the account has no display name or it cannot be read. Without the name the recipient sees only an address.
func (g *Gmail) fromFor(ctx context.Context, token, me string) string {
	_, name := g.sendAsFor(ctx, token, me)
	return formatFrom(name, me)
}

// formatFrom is a valid From value: the name quoted when it needs it, then the address.
func formatFrom(name, addr string) string {
	name = strings.TrimSpace(name)
	if name == "" || addr == "" {
		return addr
	}
	// Gmail writes a plain name as it is (Bhargava Chinthoju <b@x.in>) and quotes only one that holds a special character; net/mail
	// quotes every name, which is valid but not what the recipient's client sees from Gmail.
	if !strings.ContainsAny(name, `()<>[]:;@\,."`) && isASCII(name) {
		return name + " <" + addr + ">"
	}
	return (&mail.Address{Name: name, Address: addr}).String()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 || s[i] < 0x20 {
			return false
		}
	}
	return true
}

// sendAsFor reads the account's send-as entry once and keeps it: the signature and the display name.
func (g *Gmail) sendAsFor(ctx context.Context, token, me string) (sig, name string) {
	// By account and by the server it was read from: the same address read from another endpoint is another answer.
	key := g.base() + "|" + g.Conn + "|" + strings.ToLower(me)
	sigMu.Lock()
	if e, ok := sigCache[key]; ok && time.Since(e.at) < sigTTL {
		sigMu.Unlock()
		return e.html, e.name
	}
	sigMu.Unlock()
	var r struct {
		SendAs []struct {
			SendAsEmail string `json:"sendAsEmail"`
			IsDefault   bool   `json:"isDefault"`
			DisplayName string `json:"displayName"`
			Signature   string `json:"signature"`
		} `json:"sendAs"`
	}
	if err := g.get(ctx, token, "/settings/sendAs", url.Values{}, &r); err != nil {
		return "", ""
	}
	pick, dn := "", ""
	for _, s := range r.SendAs {
		if strings.EqualFold(s.SendAsEmail, me) {
			pick, dn = s.Signature, s.DisplayName
			break
		}
		if s.IsDefault && pick == "" {
			pick, dn = s.Signature, s.DisplayName
		}
	}
	pick = strings.TrimSpace(pick)
	sigMu.Lock()
	sigCache[key] = sigEntry{html: pick, name: strings.TrimSpace(dn), at: time.Now()}
	sigMu.Unlock()
	return pick, strings.TrimSpace(dn)
}

// GmailSignature is the signature the account of this Gmail thread sends with ("" when it has none, it cannot be read, or the item is
// not a Gmail thread). For the reply box, which starts with it below the cursor.
func (s *Service) GmailSignature(ctx context.Context, itemID string) string {
	_, conn, me, err := s.gmailTarget(ctx, itemID)
	if err != nil || me == "" {
		return ""
	}
	g := s.gmailFor(conn)
	token, err := g.Token(ctx)
	if err != nil {
		return ""
	}
	return g.signatureFor(ctx, token, me)
}

// AccountSignature is the signature a connected Gmail account sends with ("" when the account is not Gmail, has none, or it cannot be
// read). For the new-email box, which has no thread to ask about.
func (s *Service) AccountSignature(ctx context.Context, conn string) string {
	if store.ConnKind(conn) != "gmail" {
		return ""
	}
	me := s.accountOf(ctx, conn)
	if me == "" {
		return ""
	}
	g := s.gmailFor(conn)
	token, err := g.Token(ctx)
	if err != nil {
		return ""
	}
	return g.signatureFor(ctx, token, me)
}

// asGmailSends shapes a body about to leave from this account the way Gmail itself would send it: the editor's markup tidied into
// Gmail's (see gmailStyle), and the provider's own signature block in place of the editor's copy of it. A plain-text body is left
// as it is, and so is one with pictures pasted into it: their <img> tags are the editor's own and are kept by gmailStyle.
func (g *Gmail) asGmailSends(ctx context.Context, token, me string, b MailBody) MailBody {
	if strings.TrimSpace(b.HTML) == "" {
		return b
	}
	// The provider's signature takes the place of the editor's copy only when the editor still had one at the end of the message
	// (b.Signature). Without it the person took the signature out on purpose, or the message already holds its own (a saved draft):
	// nothing is added, and nothing is taken away.
	editorSig := strings.TrimSpace(b.Signature)
	sig := ""
	if editorSig != "" {
		sig = providerSignatureBlock(g.signatureFor(ctx, token, me))
	}
	if sig == "" {
		editorSig = "" // the account has no signature of its own to put there: the one in the message stays as it is
	}
	b.HTML = gmailStyle(b.HTML, editorSig, sig)
	// Whatever the block matched or not: a picture the account's signature also has goes out at the size Gmail gives it.
	if strings.Contains(strings.ToLower(b.HTML), "<img") {
		b.HTML = fixImgSizes(b.HTML, g.signatureFor(ctx, token, me))
	}
	if sig != "" {
		// The text part: the person's words, then the provider's signature after a "-- " line, as Gmail's own text part is. The editor's
		// copy of the signature, which the page put at the end of the text too, comes off first.
		text := strings.TrimRight(b.Text, "\r\n ")
		if editorPlain := strings.TrimSpace(htmlToPlain(editorSig)); editorPlain != "" {
			text = strings.TrimRight(strings.TrimSuffix(text, editorPlain), "\r\n ")
		}
		if plain := strings.TrimSpace(htmlToPlain(sig)); plain != "" {
			text += "\n\n-- \n" + plain
		}
		b.Text = text
	}
	b.Signature = ""
	return b
}

// withSignature makes the body HTML (the text as paragraphs, if it had none) and puts the signature under it, the way Gmail
// does. A body that already carries one is left alone, and so is one with no signature to add.
func withSignature(b MailBody, sig string) MailBody {
	sig = strings.TrimSpace(sig)
	if sig == "" || strings.Contains(b.HTML, "gmail_signature") {
		return b
	}
	body := strings.TrimSpace(b.HTML)
	if body == "" {
		body = `<div dir="ltr">` + strings.ReplaceAll(html.EscapeString(strings.TrimSpace(b.Text)), "\n", "<br>") + `</div>`
	}
	b.HTML = body + `<div><br></div><span class="gmail_signature_prefix">-- </span><br><div dir="ltr" class="gmail_signature" data-smartmail="gmail_signature">` + sig + `</div>`
	if plain := strings.TrimSpace(stripTags(sig)); plain != "" {
		b.Text = strings.TrimRight(b.Text, "\n ") + "\n\n-- \n" + plain
	}
	return b
}

var (
	rePlainBreak = regexp.MustCompile(`(?is)<br\s*/?>|</div>|</p>`)
	rePlainTags  = regexp.MustCompile(`(?s)<[^>]+>`)
	rePlainLines = regexp.MustCompile(`\n{3,}`)
)

// htmlToPlain is a block of HTML as plain lines: a break or the end of a block is a newline, links are their text, and a signature's
// <div>s do not leave a blank line between each line (Gmail's own text part keeps them together).
func htmlToPlain(h string) string {
	h = rePlainBreak.ReplaceAllString(h, "\n")
	h = rePlainTags.ReplaceAllString(h, "")
	h = html.UnescapeString(h)
	lines := strings.Split(h, "\n")
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
