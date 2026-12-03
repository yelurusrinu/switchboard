package inbox

import (
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

// Phishing hints (Inbox v2, E6), worked out on this Mac from the message
// itself and who you have heard from before. Hints, not verdicts: shown as
// a quiet line above the message when something looks off.

// SafetyHint is one reason to be careful.
type SafetyHint struct {
	Kind string `json:"kind"` // first_time, link_mismatch, lookalike, reply_to
	Text string `json:"text"`
}

var anchorRe = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`)
var safetyTagRe = regexp.MustCompile(`(?s)<[^>]+>`)
var domainInText = regexp.MustCompile(`(?i)\b((?:[a-z0-9-]+\.)+[a-z]{2,})\b`)

// LinkMismatches finds links whose visible text names one site and whose
// target is another (the classic "paypal.com" that goes elsewhere).
func LinkMismatches(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range anchorRe.FindAllStringSubmatch(html, 60) {
		href, text := m[1], strings.TrimSpace(safetyTagRe.ReplaceAllString(m[2], ""))
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		shown := domainInText.FindString(text)
		if shown == "" || !strings.Contains(text, ".") || looksLikeFile(shown) {
			continue
		}
		target := strings.ToLower(u.Hostname())
		shown = strings.ToLower(strings.TrimPrefix(shown, "www."))
		if target == shown || strings.HasSuffix(target, "."+shown) || strings.HasSuffix(shown, "."+strings.TrimPrefix(target, "www.")) || strings.TrimPrefix(target, "www.") == shown {
			continue
		}
		// Mail trackers rewrite every link; their own domains are not a lie.
		if isTracker(target) {
			continue
		}
		key := shown + ">" + target
		if !seen[key] {
			seen[key] = true
			out = append(out, "a link that says "+shown+" goes to "+target)
		}
	}
	return out
}

// isTracker: link rewriters that sit in front of every link in a mail,
// mail security gateways (Check Point, Proofpoint, Mimecast, Safe Links)
// and senders' click trackers. A link through them is not hiding anything.
func isTracker(host string) bool {
	for _, t := range []string{
		"sendgrid.net", "mailchimp.com", "list-manage.com", "mandrillapp.com", "hubspotlinks.com", "hs-sites.com", "hs-sales-engage.com",
		"hubspot.com", "mailgun.org", "sparkpostmail.com", "rs6.net", "urldefense.com", "urldefense.proofpoint.com", "mimecast.com",
		"safelinks.protection.outlook.com", "checkpoint.com", "awstrack.me", "amazonses.com", "google.com", "linkedin.com",
		"sharepoint.com", "office.com", "salesforce.com", "exacttarget.com", "mktomail.com", "marketo.com", "intercom-mail.com",
		"customer.io", "postmarkapp.com", "substack.com", "beehiiv.com", "notion.so", "slack.com",
	} {
		if host == t || strings.HasSuffix(host, "."+t) {
			return true
		}
	}
	for _, p := range []string{"click.", "track.", "links.", "link.", "email.", "e.", "t.", "go."} {
		if strings.HasPrefix(host, p) {
			return true
		}
	}
	return false
}

// looksLikeFile: "tracker.xlsx", "agents.md" are files, not sites.
func looksLikeFile(s string) bool {
	i := strings.LastIndex(s, ".")
	if i < 0 {
		return false
	}
	switch strings.ToLower(s[i+1:]) {
	case "md", "pdf", "xlsx", "xls", "docx", "doc", "pptx", "csv", "txt", "json", "png", "jpg", "jpeg", "zip", "html", "js", "ts", "go", "py", "yaml", "yml":
		return true
	}
	return false
}

// Lookalike: a sender domain one edit away from a domain you know (equal.in
// vs equa1.in), or the same name under another ending.
func Lookalike(domain string, known []string) string {
	domain = registrable(strings.ToLower(domain))
	for _, k := range known {
		k = registrable(strings.ToLower(k))
		if k == domain || k == "" {
			continue
		}
		// One letter off in the name (equa1.in for equal.in), same length or
		// one off, and a name long enough that one letter is a real change.
		if editDistance(stem(domain), stem(k)) == 1 && len(stem(k)) >= 5 && strings.TrimPrefix(domain, stem(domain)) == strings.TrimPrefix(k, stem(k)) {
			return k
		}
	}
	return ""
}

// registrable: the domain someone registers, without subdomains
// (email.claude.com → claude.com; hdfc.bank.in stays).
func registrable(d string) string {
	parts := strings.Split(d, ".")
	if len(parts) <= 2 {
		return d
	}
	// Two-part endings (co.in, co.uk, bank.in, com.au): keep three labels.
	tail := parts[len(parts)-2] + "." + parts[len(parts)-1]
	switch tail {
	case "co.in", "co.uk", "bank.in", "com.au", "co.jp", "com.sg", "org.in", "net.in", "gov.in", "ac.in", "com.br":
		return strings.Join(parts[len(parts)-3:], ".")
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

func stem(d string) string {
	if i := strings.Index(d, "."); i > 0 {
		return d[:i]
	}
	return d
}

func editDistance(a, b string) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// AddressDomain is the domain of a "Name <a@b.c>" address.
func AddressDomain(from string) (addr, domain string) {
	if a, err := mail.ParseAddress(from); err == nil {
		addr = strings.ToLower(a.Address)
	} else {
		addr = strings.ToLower(strings.Trim(from, "<> "))
	}
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		domain = addr[i+1:]
	}
	return addr, domain
}

// UseGmailAPIForTest points Gmail calls at a test server (tests in other
// packages). Returns a function that restores the real API.
func UseGmailAPIForTest(url string) func() {
	setGmailAPIOverride(url)
	return func() { setGmailAPIOverride("") }
}
