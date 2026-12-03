package inbox

import (
	"regexp"
	"strings"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * A quick first sort of what waits on you, by rules (no model, instant):
 *
 *   Mentions  - you in To (not only Cc), your name or address in the body,
 *               a Slack DM or @mention. The things that are yours.
 *   Other     - everything else, with a kind so the list can be scanned:
 *               client (an outside company writing), team (your own domain),
 *               automated (noreply, alerts, notifications, bots),
 *               calendar, announcement (@here/@channel), newsletter.
 *
 * The next step (roadmap I2) is a general AI session that reads new mail,
 * sets these properly, states the ask, and routes it to the agent your
 * history says handles that kind of mail.
 */
type Me struct {
	Email string
	Names []string
	// ByConn is your address on each connected mail account ("gmail~2" ->
	// support@…), so mail is a mention when it is to the account it came to.
	ByConn map[string]string
	// Always are the senders you chose to always see under For you (see SenderKey): what they send is a mention, whatever
	// it says and whoever else it went to. Keys are lowercased.
	Always map[string]bool
}

var addrInLine = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+`)

// SenderKey names who an item is from, for "always show this sender under For you": the address of the newest message's
// sender in mail ("a@b.com"), and "source:name" for chats ("slack:priya sharma"). Empty when there is nobody to name.
func SenderKey(it store.InboxItem) string {
	if it.Source == "gmail" || it.Source == "outlook" {
		for _, line := range []string{newestFrom(it.FullContent), it.Sender} {
			if m := addrInLine.FindString(line); m != "" {
				return strings.ToLower(m)
			}
		}
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(it.Sender))
	if name == "" || strings.HasPrefix(name, "#") {
		return ""
	}
	return it.Source + ":" + name
}

// For is "you" for one item: the address of the account it came to, when known.
func (me Me) For(it store.InboxItem) Me {
	if a := me.ByConn[it.Conn]; a != "" {
		out := me
		out.Email = a
		return out
	}
	return me
}

var (
	automatedFrom  = regexp.MustCompile(`(?i)(no-?reply|do-?not-?reply|notifications?@|alerts?@|mailer-daemon|bounce|automated|bot@|system@|jira@|github\.com|atlassian|calendar-notification)`)
	newsletterHint = regexp.MustCompile(`(?i)(unsubscribe|newsletter|digest|weekly update|webinar|view in browser)`)
	calendarHint   = regexp.MustCompile(`(?i)^(invitation|updated invitation|accepted|declined|tentatively accepted|canceled event|cancelled event)\b`)
)

// Categorize sets whether an item mentions you, and its kind.
func Categorize(it store.InboxItem, me Me) (mentioned bool, kind string) {
	me = me.For(it)
	myDomain := store.DomainOf(me.Email)
	if len(me.Always) > 0 {
		if k := SenderKey(it); k != "" && me.Always[k] {
			defer func() { mentioned = true }()
		}
	}
	switch it.Source {
	case "slack":
		switch {
		case it.Folder == "Direct messages" || it.Channel == "Direct message":
			return true, "team"
		case it.Folder == "Mentions":
			return true, "team"
		case it.Folder == "@here / @channel":
			return false, "announcement"
		}
		return false, "team"
	case "meetings":
		// Your own notes and meetings: not mail, not someone asking.
		return false, "meeting"
	case "github":
		// Asked of you (review, mention, assignment) is a mention.
		return it.Priority == "high", "code"
	}
	from := headerOf(it.FullContent, "From: ", false)
	to := headerOf(it.FullContent, "To: ", false)
	lowerContent := strings.ToLower(it.FullContent)
	if me.Email != "" && strings.Contains(strings.ToLower(to), strings.ToLower(me.Email)) {
		mentioned = true
	}
	if !mentioned {
		body := strings.ToLower(bodyText(it.FullContent))
		if me.Email != "" && strings.Contains(body, strings.ToLower(me.Email)) {
			mentioned = true
		}
		for _, n := range me.Names {
			n = strings.ToLower(strings.TrimSpace(n))
			if len(n) >= 3 && nameWord(n).MatchString(body) {
				mentioned = true
				break
			}
		}
	}
	senderDomain := store.DomainOf(from)
	switch {
	case calendarHint.MatchString(it.Title):
		kind = "calendar"
	case automatedFrom.MatchString(from):
		kind = "automated"
	case !mentioned && hasNewsletterHint(lowerContent):
		kind = "newsletter"
	case myDomain != "" && senderDomain == myDomain:
		kind = "team"
	case senderDomain != "":
		kind = "client"
	default:
		kind = "other"
	}
	return mentioned, kind
}

// newsletterWords are the phrases that mark bulk mail. Searched with plain substring checks in text that is
// already lowercased: the same answer as newsletterHint, many times faster than running a case-insensitive
// expression over every message's whole text, which was about half of the Inbox list's time.
var newsletterWords = []string{"unsubscribe", "newsletter", "digest", "weekly update", "webinar", "view in browser"}

func hasNewsletterHint(lower string) bool {
	for _, w := range newsletterWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

// nameWords holds the compiled "whole word" pattern for each name. Compiling one per message per name made the
// Inbox list spend about 200 ms of every 430 ms on regular expressions that never change.
var nameWords sync.Map // lowercased name -> *regexp.Regexp

func nameWord(n string) *regexp.Regexp {
	if re, ok := nameWords.Load(n); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`\b` + regexp.QuoteMeta(n) + `\b`)
	nameWords.Store(n, re)
	return re
}

// headerOf is the first (or last) value of a header line in stored content.
func headerOf(content, prefix string, last bool) string {
	val := ""
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, prefix) {
			val = line[len(prefix):]
			if !last {
				return val
			}
		}
	}
	return val
}

// bodyText drops the header lines from stored content.
func bodyText(content string) string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "From: ") || strings.HasPrefix(line, "To: ") || strings.HasPrefix(line, "Cc: ") || strings.HasPrefix(line, "--- ") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// quoteStart marks where a reply's quoted history begins: "On Mon, X wrote:", Outlook's "From: .. Sent: ..",
// its rule of underscores, and "-----Original Message-----". Nothing below it is the sender's own words.
var quoteStart = regexp.MustCompile(`(?i)^(on .{5,200} wrote:|-{2,}\s*original message\s*-{2,}|_{10,}|from:\s.+|sent:\s.+)\s*$`)

// bannerLine is a one-line label a company stamps on top of its mail, before the greeting.
var bannerLine = regexp.MustCompile(`(?i)^\[?\s*(classification|sensitivity|security classification|confidentiality)\b[^\n]{0,60}$|^\[?\s*(external|internal|confidential|public|restricted)( email| mail| use only| use)?\s*\]?$|^\[external[^\n]{0,60}\]$|^caution:[^\n]{0,160}$`)

// newestFrom is the From line of the newest message: the first one after the last "--- date ---" marker.
// (Not the last From line in the text: a reply quotes the earlier ones, and one of those may be you.)
func newestFrom(content string) string {
	lines := strings.Split(content, "\n")
	start := 0
	for i, l := range lines {
		if strings.HasPrefix(l, "--- ") && strings.HasSuffix(strings.TrimSpace(l), " ---") {
			start = i + 1
		}
	}
	for _, l := range lines[start:] {
		if strings.HasPrefix(l, "From: ") {
			return l[len("From: "):]
		}
		if strings.TrimSpace(l) == "" {
			break
		}
	}
	return ""
}

// newestWords is what the sender of the newest message in a thread wrote in it: the last message block,
// without its header lines and without the history it quotes.
func newestWords(content string) string {
	lines := strings.Split(content, "\n")
	start := 0
	for i, l := range lines {
		if strings.HasPrefix(l, "--- ") && strings.HasSuffix(strings.TrimSpace(l), " ---") {
			start = i + 1
		}
	}
	var out []string
	for _, l := range lines[start:] {
		t := strings.TrimSpace(l)
		if len(out) == 0 && (strings.HasPrefix(l, "From: ") || strings.HasPrefix(l, "To: ") || strings.HasPrefix(l, "Cc: ")) {
			continue
		}
		if strings.HasPrefix(t, ">") {
			continue
		}
		if quoteStart.MatchString(t) {
			break
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// OwnWords is what a message's writer wrote in it: without header lines, quoted lines (">") or the history a
// reply quotes. For comparing a draft with what it became, where the quoted thread is noise.
func OwnWords(content string) string { return newestWords(content) }

// AddressedYou says whether the sender of an email spoke to you by name in what they wrote: your name in
// the opening line ("Hi Bhargava,"), tagged with @, or used as direct address at the start of a line
// ("Bhargava, can you look"). Only the newest message's own words count, not the history it quotes, and
// not mail you sent yourself. Being in To or named in passing is "Mentions", not this.
func AddressedYou(it store.InboxItem, me Me) bool {
	if it.Source != "gmail" && it.Source != "outlook" {
		return false
	}
	me = me.For(it)
	if me.Email != "" && strings.Contains(strings.ToLower(newestFrom(it.FullContent)), strings.ToLower(me.Email)) {
		return false
	}
	words := newestWords(it.FullContent)
	if words == "" {
		return false
	}
	var first string
	for _, l := range strings.Split(words, "\n") {
		l = strings.TrimSpace(l)
		// Skip blank lines and a company's banner ("Classification - Confidential",
		// "[CLASSIFICATION: INTERNAL]", "External email"): the greeting is the line after it.
		if l == "" || bannerLine.MatchString(l) {
			continue
		}
		first = l
		break
	}
	if len(first) > 100 {
		first = first[:100]
	}
	// "Dear Bhargva," (a letter missing) is still you: a greeting is read as typed, and a name is easy to
	// mistype. Only in the greeting itself and only for a longer name, so it does not widen to everything.
	if m := greetingWord.FindStringSubmatch(first); m != nil {
		for _, n := range me.Names {
			if typoOf(strings.ToLower(m[1]), strings.ToLower(strings.TrimSpace(n))) {
				return true
			}
		}
	}
	for _, n := range me.Names {
		n = strings.TrimSpace(n)
		if len(n) < 3 {
			continue
		}
		q := regexp.QuoteMeta(n)
		if regexp.MustCompile(`(?i)\b`+q+`\b`).MatchString(first) ||
			regexp.MustCompile(`(?i)@\s*`+q+`\b`).MatchString(words) ||
			regexp.MustCompile(`(?im)^\s*`+q+`\s*[,:\-]`).MatchString(words) {
			return true
		}
	}
	return false
}

// greetingWord is the name after "Hi", "Dear", "Hello", "Hey" or "Good morning" at the start of a line.
var greetingWord = regexp.MustCompile(`(?i)^(?:hi+|hello|dear|hey|good\s+(?:morning|afternoon|evening))[\s,]+@?(\p{L}+)`)

// typoOf says whether word is name with one slip: a letter dropped, added or two swapped, or one letter
// changed other than the last (so "Bhargavi" is not "Bhargava", a different person). Names under six
// letters are left exact, since one slip is too much of a short name.
func typoOf(word, name string) bool {
	w, n := []rune(word), []rune(name)
	if len(n) < 6 || len(w) < 5 || string(w) == string(n) {
		return false
	}
	switch {
	case len(w) == len(n):
		diff := []int{}
		for i := range w {
			if w[i] != n[i] {
				diff = append(diff, i)
			}
		}
		if len(diff) == 1 {
			return diff[0] != len(n)-1
		}
		return len(diff) == 2 && diff[1] == diff[0]+1 && w[diff[0]] == n[diff[1]] && w[diff[1]] == n[diff[0]]
	case len(w) == len(n)-1:
		return oneDeletion(n, w)
	case len(w) == len(n)+1:
		return oneDeletion(w, n)
	}
	return false
}

// oneDeletion: short is long with exactly one letter removed.
func oneDeletion(long, short []rune) bool {
	i := 0
	for i < len(short) && long[i] == short[i] {
		i++
	}
	return string(long[i+1:]) == string(short[i:])
}

// WithoutQuotedHistory is a conversation as stored (messages separated by "--- date ---" lines) with the history each
// reply repeats taken out: lines that start with ">" and everything from "On <date> <who> wrote:", Outlook's
// "From: .. Sent: .." block or "-----Original Message-----" to the end of that message. What each person wrote
// themselves stays, in order, with its header lines. For a model or an agent, a thread with the same text quoted
// five times is only longer, not better informed, and a long one is refused as too long.
func WithoutQuotedHistory(content string) string {
	lines := strings.Split(content, "\n")
	var out []string
	skipping := false
	atHeader := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(l, "--- ") && strings.HasSuffix(t, " ---") {
			skipping, atHeader = false, true
			out = append(out, l)
			continue
		}
		if atHeader && (strings.HasPrefix(l, "From: ") || strings.HasPrefix(l, "To: ") || strings.HasPrefix(l, "Cc: ") || strings.HasPrefix(l, "Subject: ") || strings.HasPrefix(l, "Date: ")) {
			out = append(out, l)
			continue
		}
		if t != "" {
			atHeader = false
		}
		if skipping {
			continue
		}
		if strings.HasPrefix(t, ">") {
			continue
		}
		if !atHeader && quoteStart.MatchString(t) {
			skipping = true
			continue
		}
		out = append(out, l)
	}
	res := strings.Join(out, "\n")
	// Runs of blank lines left where a quote was.
	for strings.Contains(res, "\n\n\n\n") {
		res = strings.ReplaceAll(res, "\n\n\n\n", "\n\n\n")
	}
	return strings.TrimSpace(res)
}
