package inbox

import (
	"regexp"
	"strings"
)

/**
 * Making the HTML the rich editor produces look the way Gmail sends it.
 *
 * The editor (a web rich-text editor) writes one <p> per line, a <p></p> for a blank line, &nbsp; for a doubled space and its own
 * wrapper around the signature. In a mail client every <p> has a margin, so the lines come out spaced far apart, the signature
 * loses its tight layout and its logo comes out at full size. Gmail writes <div>s with <br> for blank lines and keeps the
 * signature as one block: `<div dir="ltr" class="gmail_signature">` after a "-- " line, the picture with its width and height.
 *
 * gmailStyle rewrites the editor's markup into Gmail's, and puts the provider's own signature block back as it was (the editor
 * only holds an approximation of it), so what is sent is what Gmail itself would send.
 */

var (
	reBlankP   = regexp.MustCompile(`(?is)<p[^>]*>\s*(?:<br\s*/?>|&nbsp;|\s)*</p>`)
	reOpenP    = regexp.MustCompile(`(?is)<p(\s[^>]*)?>`)
	reEmptyDiv = regexp.MustCompile(`(?is)<div>\s*</div>`)
	reCloseP   = regexp.MustCompile(`(?is)</p>`)
	// A line break at the end of a line that has text in it (the editor's trailing placeholder). Not a blank line: <div><br></div> has
	// nothing before its break, which the leading [^<>\s] excludes.
	reBrAtEnd = regexp.MustCompile(`(?is)([^<>\s])\s*(?:<br\s*/?>\s*)+(</div>)`)
	reSigMark = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*gmail_signature[^"]*"[^>]*>`)
)

// gmailStyle turns editor HTML into Gmail-style HTML. body is the editor's HTML with its own copy of the signature (sigEditor, as the
// editor holds it) at the end, or without one; sig is the provider's original signature block ("" for none).
func gmailStyle(body, sigEditor, sig string) string {
	body = strings.TrimSpace(body)
	sigEditor = strings.TrimSpace(sigEditor)
	sig = strings.TrimSpace(sig)
	// The signature the editor holds is replaced by the provider's own, whole.
	if sigEditor != "" && strings.HasSuffix(body, sigEditor) {
		body = strings.TrimSpace(strings.TrimSuffix(body, sigEditor))
	}
	// An empty paragraph (a blank line, or the cursor line the editor leaves) is Gmail's <div><br></div>. Matched with its tags
	// open and close together so a "<p></p>" next to a real paragraph is not read across it.
	body = strings.ReplaceAll(body, "<p></p>", "<div><br></div>")
	body = reBlankP.ReplaceAllString(body, "<div><br></div>")
	body = reOpenP.ReplaceAllString(body, "<div>")
	body = reCloseP.ReplaceAllString(body, "</div>")
	// An editor paragraph with nothing in it (a cursor line) is a blank line, as <div><br></div>, not an empty <div></div>.
	body = reEmptyDiv.ReplaceAllString(body, "<div><br></div>")
	body = strings.ReplaceAll(body, "&nbsp;", " ")
	// A trailing line break inside a line is Gmail's own placeholder, not text.
	body = reBrAtEnd.ReplaceAllString(body, "$1$2")
	body = strings.TrimSpace(body)
	// Blank lines at the very end are dropped: the signature block brings its own gap.
	for strings.HasSuffix(body, "<div><br></div>") {
		body = strings.TrimSpace(strings.TrimSuffix(body, "<div><br></div>"))
	}
	if sig == "" {
		return `<div dir="ltr">` + body + `</div>`
	}
	return `<div dir="ltr">` + body + `<div><br></div><span class="gmail_signature_prefix">-- </span><br>` + sig + `</div>`
}

// providerSignatureBlock is the signature as Gmail stores it, wrapped the way Gmail wraps it when it composes a message.
func providerSignatureBlock(sig string) string {
	sig = strings.TrimSpace(sig)
	if sig == "" {
		return ""
	}
	if reSigMark.MatchString(sig) {
		return sig
	}
	return `<div dir="ltr" class="gmail_signature" data-smartmail="gmail_signature">` + sig + `</div>`
}

var (
	reImgTag   = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reImgSrc   = regexp.MustCompile(`(?is)\bsrc\s*=\s*"([^"]*)"`)
	reImgW     = regexp.MustCompile(`(?is)\bwidth\s*=\s*"([^"]*)"`)
	reImgH     = regexp.MustCompile(`(?is)\bheight\s*=\s*"([^"]*)"`)
	reImgExtra = regexp.MustCompile(`(?is)\s(?:class|contenteditable|draggable)\s*=\s*"[^"]*"`)
)

// fixImgSizes gives every picture in body the size the provider's signature gives the same picture (the editor drops width and
// height, so a logo comes out at full size in the recipient's client), and takes off the attributes only the editor uses.
func fixImgSizes(body, providerSig string) string {
	sizes := map[string][2]string{}
	for _, tag := range reImgTag.FindAllString(providerSig, -1) {
		src := reImgSrc.FindStringSubmatch(tag)
		if src == nil {
			continue
		}
		var wh [2]string
		if m := reImgW.FindStringSubmatch(tag); m != nil {
			wh[0] = m[1]
		}
		if m := reImgH.FindStringSubmatch(tag); m != nil {
			wh[1] = m[1]
		}
		sizes[src[1]] = wh
	}
	return reImgTag.ReplaceAllStringFunc(body, func(tag string) string {
		src := reImgSrc.FindStringSubmatch(tag)
		if src == nil {
			return tag
		}
		out := reImgExtra.ReplaceAllString(tag, "")
		if wh, ok := sizes[src[1]]; ok {
			if wh[0] != "" && !reImgW.MatchString(out) {
				out = strings.Replace(out, "<img", `<img width="`+wh[0]+`"`, 1)
			}
			if wh[1] != "" && !reImgH.MatchString(out) {
				out = strings.Replace(out, "<img", `<img height="`+wh[1]+`"`, 1)
			}
		}
		return out
	})
}
