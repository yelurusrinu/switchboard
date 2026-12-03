package inbox

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * Gmail-style filters, for the Inbox search box and for the rules that leave
 * items out. The same small language is implemented in the web app
 * (web/src/lib/inboxQuery.ts); the two share test cases.
 *
 *   from:support@equal.in     who wrote it (name or address, first or latest message)
 *   domain:hdfc.bank.in       the sender's domain, exactly (or a sub-domain of it): not "hdfc.bank.in.evil.com"
 *   body:"pre-offer kit"      in the message text (not the subject or the sender)
 *   word:PAN                  a WHOLE word in the subject or text: finds "PAN", not "comPANy". Use this for
 *                             short words in filing rules, where subject:pan would also catch "company"
 *   to:me@x.com  cc:x         recipients (to: covers To and Cc, as in Gmail)
 *   subject:"PAN failed"      the subject
 *   in:HDFC  label:HDFC       the folder (Gmail label, Slack DMs/Mentions/#channel)
 *   is:unread is:read is:important
 *   newer_than:2d older_than:1w   d, w, m (30 days), y
 *   -from:x                   not
 *   anything else             anywhere in the item
 *
 * Terms are ANDed. A value can be quoted. Matching is case-insensitive
 * substring, which is what people expect of from:acme.com.
 */

type term struct {
	op    string // "" for a plain word
	value string
	neg   bool
}

// Query is a parsed filter.
type Query struct {
	terms []term
	// broken: an operator was typed without a value ("from:"), so the filter was not finished.
	broken bool
}

// Unfinished reports a filter with an operator but no value, which would otherwise be read as a looser one.
func (q Query) Unfinished() bool { return q.broken }

var queryToken = regexp.MustCompile(`(-?)(?:([a-zA-Z_]+):)?(?:"([^"]*)"|(\S+))`)

var knownOps = map[string]bool{"word": true, "domain": true, "body": true, "from": true, "to": true, "cc": true, "subject": true, "in": true, "label": true, "is": true, "newer_than": true, "older_than": true}

// ParseQuery reads a filter. Unknown operators are plain words.
func ParseQuery(s string) Query {
	var q Query
	for _, m := range queryToken.FindAllStringSubmatch(s, -1) {
		op := strings.ToLower(m[2])
		val := m[3]
		if val == "" {
			val = m[4]
		}
		if op == "" && m[2] == "" && strings.HasSuffix(strings.ToLower(val), ":") && knownOps[strings.TrimSuffix(strings.ToLower(val), ":")] {
			// "from:" typed and nothing after it: the regexp took the word with its colon as one plain word.
			q.broken = true
		}
		if op != "" && !knownOps[op] {
			val, op = m[2]+":"+val, ""
		}
		if op == "label" {
			op = "in"
		}
		if val == "" {
			// "from:" with nothing after it is not a term. Remembered, so a filter made only of such is not taken for
			// "anything" and a half-typed one can be told apart from an empty box.
			q.broken = q.broken || op != ""
			continue
		}
		q.terms = append(q.terms, term{op: op, value: strings.ToLower(val), neg: m[1] == "-"})
	}
	return q
}

// Empty reports a query with nothing in it.
func (q Query) Empty() bool { return len(q.terms) == 0 }

// Match reports whether an item satisfies every term.
func (q Query) Match(it store.InboxItem, now time.Time) bool {
	if q.Empty() {
		return false
	}
	for _, t := range q.terms {
		if matchTerm(t, it, now) == t.neg {
			return false
		}
	}
	return true
}

func matchTerm(t term, it store.InboxItem, now time.Time) bool {
	v := t.value
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), v) }
	switch t.op {
	case "from":
		return has(it.Sender) || has(headerLines(it.FullContent, "From: ", true))
	case "to":
		return has(headerLines(it.FullContent, "To: ", false)) || has(headerLines(it.FullContent, "Cc: ", false))
	case "cc":
		return has(headerLines(it.FullContent, "Cc: ", false))
	case "subject":
		return has(it.Title)
	case "body":
		return has(it.Summary) || has(writtenText(it.FullContent))
	case "domain":
		return senderInDomain(it, v)
	case "word":
		return hasWord(it.Title, v) || hasWord(it.Summary, v) || hasWord(writtenText(it.FullContent), v)
	case "in":
		return has(it.Folder) || has(it.Channel)
	case "is":
		switch v {
		case "unread":
			return !it.Read
		case "read":
			return it.Read
		case "starred", "flagged":
			return it.Starred
		case "important":
			return it.Priority == "high"
		case "done":
			return it.Status == store.InboxDone
		case "waiting":
			return it.Status == store.InboxPending
		}
		return false
	case "newer_than", "older_than":
		d, ok := parseAge(v)
		if !ok || it.SourceTime.IsZero() {
			return false
		}
		newer := now.Sub(it.SourceTime) < d
		return newer == (t.op == "newer_than")
	}
	return has(it.Title) || has(it.Summary) || has(it.Sender) || has(it.Channel) || has(it.FullContent)
}

// headerLines joins a header's lines from the stored conversation. For From,
// only the first and latest messages count: who started it and who is waiting.
func headerLines(content, prefix string, ends bool) string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, line[len(prefix):])
		}
	}
	if ends && len(out) > 2 {
		out = []string{out[0], out[len(out)-1]}
	}
	return strings.Join(out, " ")
}

func parseAge(v string) (time.Duration, bool) {
	if len(v) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(v[:len(v)-1])
	if err != nil || n < 0 {
		return 0, false
	}
	day := 24 * time.Hour
	switch v[len(v)-1] {
	case 'd':
		return time.Duration(n) * day, true
	case 'w':
		return time.Duration(n) * 7 * day, true
	case 'm':
		return time.Duration(n) * 30 * day, true
	case 'y':
		return time.Duration(n) * 365 * day, true
	case 'h':
		return time.Duration(n) * time.Hour, true
	}
	return 0, false
}

// LeaveOutRule reads one "leave out" rule. A rule written without any
// operator (the older "mute" form: a name, address or channel) means who
// sent it or where it was posted, not a word anywhere in the text.
func LeaveOutRule(rule string) Query {
	q := ParseQuery(rule)
	for _, t := range q.terms {
		if t.op != "" {
			return q
		}
	}
	v := strings.ToLower(strings.TrimSpace(rule))
	if v == "" {
		return Query{}
	}
	return Query{terms: []term{{op: "who", value: v}}}
}

// LeftOut reports whether any rule leaves the item out.
func LeftOut(rules []Query, it store.InboxItem, now time.Time) bool {
	for _, r := range rules {
		if len(r.terms) == 1 && r.terms[0].op == "who" {
			v := r.terms[0].value
			hay := strings.ToLower(it.Sender + " " + it.Channel + " " + headerLines(it.FullContent, "From: ", true))
			if strings.Contains(hay, v) {
				return true
			}
			continue
		}
		if r.Match(it, now) {
			return true
		}
	}
	return false
}

// LeaveOutRules parses a source's rules.
func LeaveOutRules(rules []string) []Query {
	var out []Query
	for _, r := range rules {
		if q := LeaveOutRule(r); !q.Empty() {
			out = append(out, q)
		}
	}
	return out
}

// writtenText is a stored conversation without its header lines (From, To, Cc, Subject, Date and the separators),
// so body: finds words in what was written, not in who it went to.
func writtenText(content string) string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		l := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(l, "--- ") && strings.HasSuffix(l, " ---"):
		case strings.HasPrefix(l, "From: "), strings.HasPrefix(l, "To: "), strings.HasPrefix(l, "Cc: "), strings.HasPrefix(l, "Bcc: "), strings.HasPrefix(l, "Subject: "), strings.HasPrefix(l, "Date: "):
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

var addrDomain = regexp.MustCompile(`@([A-Za-z0-9.\-]+)`)

// senderInDomain is whether the first or latest sender's address is on the domain or one of its sub-domains.
// The domain is matched as whole labels: "bank.in" matches "hdfc.bank.in" and "bank.in", not "mybank.in".
func senderInDomain(it store.InboxItem, domain string) bool {
	domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "@")
	if domain == "" {
		return false
	}
	for _, src := range []string{it.Sender, headerLines(it.FullContent, "From: ", true)} {
		for _, m := range addrDomain.FindAllStringSubmatch(src, -1) {
			d := strings.Trim(strings.ToLower(m[1]), ".")
			if d == domain || strings.HasSuffix(d, "."+domain) {
				return true
			}
		}
	}
	return false
}

// hasWord is whether text has the word (or phrase) with no letter or digit touching it on either side.
// Case-insensitive; "pan" matches "PAN", "(PAN)" and "PAN-card", never "company".
func hasWord(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before := start == 0 || !isWordRune(lastRune(text[:start]))
		after := end == len(text) || !isWordRune(firstRune(text[end:]))
		if before && after {
			return true
		}
		from = start + 1
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}
