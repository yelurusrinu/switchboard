package api

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

/**
 * Voice commands: what the assistant hears, read the way this app means it.
 *
 * Whisper knows English, not this app. "Send a Slack message to Srijan" in an
 * Indian accent comes back as "send a flag message to 310": a real word that
 * sounds close, and a number for a name it has never seen. Two things fix
 * most of it:
 *
 *  1. Before: a hint (Whisper's prompt) with the app's commands and the
 *     people the user deals with, so those spellings are likelier.
 *  2. After: the words read against what the app can do. "<x> message" can
 *     only be a Slack, Teams or email message, so "flag message" is a Slack
 *     message; the name after "to", "from", "ask"... is matched by sound to
 *     the user's real contacts, so "310" ("three ten") is Srijan.
 *
 * The assistant is also told the text was spoken and what was heard, so it
 * reads what is left over against its actions and the people on screen.
 */

// commandPhrases show Whisper how commands are said (the hint's first part).
const commandPhrases = "Dispatch voice commands. Send a Slack message to Priya. Ping Ravi on Slack. Send a Teams message. Reply to the email from Ravi. " +
	"Forward this to Dan. Snooze this until tomorrow. Mark all from RippleHire done. Hand this over to an agent. " +
	"Ask Sricharan on Slack about the pendency. Open my drafts. Summarise this thread. Make it a task."

// Services a "<x> message" can be, and words Whisper hears for them.
var serviceFor = map[string]string{
	"slack": "Slack", "flag": "Slack", "slag": "Slack", "black": "Slack", "lack": "Slack", "slap": "Slack",
	"snack": "Slack", "stack": "Slack", "flack": "Slack", "slick": "Slack", "slacks": "Slack", "slak": "Slack", "plaque": "Slack",
	"teams": "Teams", "team": "Teams", "team's": "Teams", "teams'": "Teams", "themes": "Teams", "deems": "Teams", "tims": "Teams", "teens": "Teams", "dreams": "Teams",
	"email": "email", "e-mail": "email", "mail": "email", "gmail": "Gmail", "female": "email", "emil": "email",
	"text": "text", "direct": "direct",
}

var serviceSlot = regexp.MustCompile(`(?i)\b(send|sent|post|drop|write|ping)( (?:a|an|the|this|my)(?: (?:sample|quick|short|test|new|small))?)? ([a-z'-]+)( (?:message|msg|dm|note|reply))\b`)
var onService = regexp.MustCompile(`(?i)\b(on|via|in|over) (flag|slag|black|slap|snack|stack|flack|slacks|slak|themes|deems|teens)\b`)

// Near misses of the app's verbs that Whisper makes.
var verbFixes = map[string]string{
	"snooz": "snooze", "snooks": "snooze", "snoose": "snooze",
	"overtone": "over to an", "handover": "hand over", "arkive": "archive", "archieve": "archive",
}

// Names of things the app works with, as Whisper splits them.
var termFixes = []struct {
	re *regexp.Regexp
	to string
}{
	// RippleHire as Whisper hears it with the hint: RipleHire, RippleHiR,
	// Ripple Haya, Ripple High, Repel Hire, RipleHiya.
	{regexp.MustCompile(`(?i)\b(?:rip+le|repel) ?(?:hire|hir|haya|hiya|high|hyre)\b`), "RippleHire"},
	{regexp.MustCompile(`(?i)\b(?:f|ph)[ae]nd[ae]n(?:c|s)y\b`), "pendency"},
	{regexp.MustCompile(`(?i)\bon ?slaught\b`), "on Slack"},
	// "Send this list to Srijan" heard as "Thank this list": a command opens
	// with a verb, and "thank/tank/sent" at the start before "... to <name>"
	// is "send".
	{regexp.MustCompile(`(?i)^(?:thank|tank|sand|sent|cent|scend)( (?:this|that|it|the|a|an|my)\b.*\bto \S)`), "Send$1"},
	{regexp.MustCompile(`(?i)^fing\b`), "Ping"},
}

var joinedSounds = regexp.MustCompile(`(?i)\b([a-z]{2,6})-([a-z]{2,6})(?:-([a-z]{2,6}))?\b`)

// Words after which a person's name comes.
var nameAfter = regexp.MustCompile(`(?i)(?:\b(to|from|ask|tell|ping|cc|with|remind|call|dm)|^(message|text))\s+([a-z0-9][a-z0-9.'-]*(?:\s+[a-z0-9][a-z0-9.'-]*)?)`)

// Not names, though they follow "to", "from"...
var notNames = map[string]bool{
	"the": true, "a": true, "an": true, "my": true, "me": true, "us": true, "him": true, "her": true, "them": true, "it": true,
	"all": true, "everyone": true, "this": true, "that": true, "these": true, "those": true, "tomorrow": true, "today": true,
	"tonight": true, "monday": true, "tuesday": true, "wednesday": true, "thursday": true, "friday": true, "saturday": true,
	"sunday": true, "next": true, "morning": true, "evening": true, "later": true, "an agent": true, "agent": true, "say": true,
	"saying": true, "about": true, "on": true, "in": true, "inbox": true, "slack": true, "teams": true, "email": true,
	"reply": true, "check": true, "do": true, "be": true, "see": true, "and": true, "or": true, "send": true, "team": true,
	"done": true, "you": true, "your": true, "our": true, "their": true, "his": true, "who": true, "what": true, "when": true,
	"says": true, "said": true, "asking": true, "telling": true, "by": true, "at": true, "until": true, "please": true,
	"pending": true, "pendency": true, "report": true, "status": true, "update": true, "case": true, "cases": true,
}

// commonNextWord: words that follow a name ("Swapnali for the list"), never
// part of it.
var commonNextWord = map[string]bool{"for": true, "of": true, "if": true, "is": true, "was": true, "will": true, "can": true, "could": true,
	"to": true, "the": true, "a": true, "an": true, "and": true, "not": true, "now": true, "again": true, "also": true, "too": true,
	"hours": true, "hour": true, "minutes": true, "days": true, "list": true, "mail": true, "email": true, "message": true}

// commonWords are ordinary words that are also someone's Slack name
// ("Support", "Finance", "Legal"): left as said.
var commonWords = map[string]bool{"support": true, "finance": true, "legal": true, "admin": true, "ops": true, "team": true, "hr": true,
	"sales": true, "accounts": true, "billing": true, "help": true, "info": true, "test": true, "bot": true, "everyone": true, "general": true}

// commonNames: names Whisper already spells right; heard as one of these,
// a name is not "corrected" into a different contact.
var commonNames = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`priya ravi rahul amit anil sunil raj ram ramesh suresh mahesh rajesh ritesh vijay ajay sanjay arun
		varun karan kiran neha pooja anjali divya deepa sneha ananya aditi rohit mohit sumit vikram vivek manoj pradeep sandeep
		deepak ashok anand arjun nikhil nitin sachin rohan gaurav abhishek akash aakash ankit ankita shreya shruti swati sonia
		dan john james david michael sarah emma anna peter paul mark tom jack alex sam ben chris kate lisa mary simon sandy`) {
		commonNames[n] = true
	}
}

// looksSpelledRight: an ordinary word Whisper wrote as itself (a common
// name), not something it made up for a name it did not know.
func looksSpelledRight(w string) bool {
	return commonNames[strings.ToLower(strings.Trim(w, ".,!?"))]
}

func isCapitalised(w string) bool {
	for _, r := range w {
		return r >= 'A' && r <= 'Z'
	}
	return false
}

// fixCommand reads a spoken command against the app and the user's contacts.
// fixSpeech: what fixCommand does that is safe in ordinary speech
// (dictation, a voice note, a meeting): a name Whisper split into hyphenated
// sounds, the app's own words (RippleHire, pendency), and a misheard name
// after to / from / ask / tell / cc / with, matched by sound to your people.
// Not the command-only readings ("flag message" -> Slack, "Thank" -> Send,
// verb near misses): in a sentence those words can be meant.
func fixSpeech(text string, contacts []string) string {
	out := strings.TrimSpace(text)
	if out == "" {
		return out
	}
	out = joinedSounds.ReplaceAllStringFunc(out, func(m string) string {
		if len(strings.Split(m, "-")) < 3 {
			return m
		}
		return strings.ReplaceAll(m, "-", " ")
	})
	for _, f := range speechTermFixes {
		out = f.re.ReplaceAllString(out, f.to)
	}
	if len(contacts) == 0 {
		return out
	}
	out = fixLeadName(out, contacts)
	return fixNames(out, contacts, true)
}

// A sentence that opens with a person ("Shrijan will share...", "Sutnali
// asked..."): the first word, when it is not an English word or a known
// name and is followed by what a person does, matched by sound.
var leadName = regexp.MustCompile(`(^|[.!?]\s+)([A-Z][a-z]{2,})(\s+(?:will|asked|said|says|wants|joined|shared|sent|is|was|has|had|and|can|could|would|should|told|mentioned|replied|called)\b)`)

func fixLeadName(out string, contacts []string) string {
	known := map[string]bool{}
	for _, c := range contacts {
		known[strings.ToLower(c)] = true
	}
	return leadName.ReplaceAllStringFunc(out, func(m string) string {
		g := leadName.FindStringSubmatch(m)
		w := g[2]
		low := strings.ToLower(w)
		if known[low] || commonWords[low] || notNames[low] || looksSpelledRight(w) || englishWord(low) {
			return m
		}
		if best := soundsLike(w, contacts); best != "" {
			return g[1] + best + g[3]
		}
		return m
	})
}

// Words that open a sentence and are not names.
var sentenceStarts = map[string]bool{"note": true, "please": true, "we": true, "they": true, "she": true, "he": true, "this": true, "that": true, "there": true, "here": true, "what": true, "when": true, "then": true, "also": true, "and": true, "but": true, "so": true, "someone": true, "everyone": true, "nobody": true, "team": true, "client": true, "customer": true, "candidate": true, "manager": true, "support": true}

func englishWord(w string) bool { return sentenceStarts[w] }

// The app's own words, wherever they are said (not command readings).
var speechTermFixes = termFixes[:2]

func fixCommand(text string, contacts []string) string {
	out := strings.TrimSpace(text)
	if out == "" {
		return out
	}
	// "Fing-sree-jian": Whisper joins the sounds of a name it does not
	// know with hyphens. Ordinary hyphenated words (e-mail, follow-up,
	// check-in, year-end) have two pieces and are left alone; three short
	// pieces are a made-up name.
	out = joinedSounds.ReplaceAllStringFunc(out, func(m string) string {
		if len(strings.Split(m, "-")) < 3 {
			return m
		}
		return strings.ReplaceAll(m, "-", " ")
	})
	// "send a flag message" -> "send a Slack message".
	out = serviceSlot.ReplaceAllStringFunc(out, func(m string) string {
		g := serviceSlot.FindStringSubmatch(m)
		if svc, ok := serviceFor[strings.ToLower(g[3])]; ok {
			return g[1] + g[2] + " " + svc + g[4]
		}
		return m
	})
	// "ask Sri on flag" -> "on Slack".
	out = onService.ReplaceAllStringFunc(out, func(m string) string {
		g := onService.FindStringSubmatch(m)
		return g[1] + " " + serviceFor[strings.ToLower(g[2])]
	})
	// Verb near misses, whole words only.
	words := strings.Fields(out)
	for i, w := range words {
		core, tail := splitPunct(w)
		if to, ok := verbFixes[strings.ToLower(core)]; ok {
			words[i] = to + tail
		}
	}
	out = strings.Join(words, " ")
	for _, f := range termFixes {
		out = f.re.ReplaceAllString(out, f.to)
	}
	if len(contacts) == 0 {
		return out
	}
	return fixNames(out, contacts, false)
}

// fixNames: the word (or two) after "to", "from", "ask"... matched by sound
// to the user's people. In prose (not a command) "to" is mostly a verb's
// ("need to raise"): only a capitalised word there, which is how Whisper
// writes a name, is taken as one.
func fixNames(out string, contacts []string, prose bool) string {
	// Names: the word (or two) after "to", "from", "ask"... matched by sound.
	known := map[string]string{}
	for _, c := range contacts {
		if _, ok := known[strings.ToLower(c)]; !ok {
			known[strings.ToLower(c)] = c
		}
	}
	return nameAfter.ReplaceAllStringFunc(out, func(m string) string {
		g := nameAfter.FindStringSubmatch(m)
		// One verb group or the other matched; the name is the last group.
		verb := g[1]
		if verb == "" {
			verb = g[2]
		}
		g = []string{g[0], verb, g[3]}
		cand := strings.TrimRight(g[2], ".,!?")
		trail := g[2][len(cand):]
		parts := strings.Fields(cand)
		if prose && (len(parts) == 0 || !isCapitalised(parts[0])) {
			return m
		}
		// A known contact as the first word stays ("Sandy saying..."), written
		// as they write it.
		if name, ok := known[strings.ToLower(parts[0])]; ok && name != strings.ToLower(name) && !commonWords[strings.ToLower(name)] {
			rest := strings.Join(parts[1:], " ")
			if rest != "" {
				rest = " " + rest
			}
			return g[1] + " " + name + rest + trail
		}
		// Try two words ("three ten", "Shree Charan"), then one; the second
		// word only when it is not an ordinary one ("Swapanali for").
		for n := len(parts); n >= 1; n-- {
			if n == 2 && (notNames[strings.ToLower(parts[1])] || commonNextWord[strings.ToLower(parts[1])]) {
				continue
			}
			phrase := strings.Join(parts[:n], " ")
			low := strings.ToLower(phrase)
			if commonWords[low] {
				continue
			}
			if name, ok := known[low]; ok {
				// Already a contact: written as they write it.
				rest := strings.Join(parts[n:], " ")
				if rest != "" {
					rest = " " + rest
				}
				return g[1] + " " + name + rest + trail
			}
			if notNames[low] || notNames[strings.ToLower(parts[0])] || (n > 1 && notNames[strings.ToLower(parts[n-1])]) {
				continue
			}
			// A real word or a common name Whisper spelled properly is left
			// alone: only a misheard name (an unknown word, a number) is
			// swapped for a contact.
			if n == 1 && looksSpelledRight(phrase) {
				continue
			}
			if best := soundsLike(phrase, contacts); best != "" {
				rest := strings.Join(parts[n:], " ")
				if rest != "" {
					rest = " " + rest
				}
				return g[1] + " " + best + rest + trail
			}
		}
		return m
	})
}

func splitPunct(w string) (string, string) {
	i := len(w)
	for i > 0 && strings.ContainsRune(".,!?;:", rune(w[i-1])) {
		i--
	}
	return w[:i], w[i:]
}

// soundsLike is the one contact that sounds like what was heard, or "".
// Scored on consonants first (how a name is recognised across accents),
// then on the whole sound with vowels, to tell Sarath from Shruti. Contacts
// come most-dealt-with first; between equally close ones the one you deal
// with more wins, and a rare one is only taken when it is nearly exact.
func soundsLike(heard string, contacts []string) string {
	forms := numbersAsWords(strings.ToLower(heard))
	type scored struct {
		name    string
		d, full int
		rank    int
	}
	var all []scored
	seen := map[string]bool{}
	for rank, c := range contacts {
		if seen[c] {
			continue
		}
		seen[c] = true
		ck, cf := soundKey(c), fullKey(c)
		if len(ck) < 2 {
			continue
		}
		best := scored{c, 99, 99, rank}
		for _, f := range forms {
			k := soundKey(f)
			if len(k) < 2 {
				continue
			}
			d, full := editDistance(k, ck), editDistance(fullKey(f), cf)
			if d < best.d || (d == best.d && full < best.full) {
				best.d, best.full = d, full
			}
		}
		all = append(all, best)
	}
	if len(all) == 0 {
		return ""
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].d != all[j].d {
			return all[i].d < all[j].d
		}
		if all[i].full != all[j].full {
			return all[i].full < all[j].full
		}
		return all[i].rank < all[j].rank
	})
	top := all[0]
	allowed := 1
	if len(soundKey(top.name)) >= 5 {
		allowed = 2
	}
	if top.d > allowed || top.full > len(fullKey(top.name))/2+1 {
		return ""
	}
	// Someone you rarely deal with (past your most frequent): only when
	// the sound is nearly exact.
	if top.rank >= frequentContacts && top.full > 1 {
		return ""
	}
	// Two different people equally close and equally known: do not guess.
	if len(all) > 1 && all[1].d == top.d && all[1].full == top.full && !strings.EqualFold(all[1].name, top.name) &&
		(top.rank >= frequentContacts) == (all[1].rank >= frequentContacts) {
		return ""
	}
	return top.name
}

// frequentContacts: the first this many contacts (by how often they appear
// in the Inbox) count as people the user deals with.
var frequentContacts = 80

// heardKeys: sound keys for what was heard; a number is also read out as
// it is said ("310" -> "three ten", "three one zero").
func heardKeys(heard string) []string {
	var keys []string
	for _, f := range numbersAsWords(strings.ToLower(heard)) {
		if k := soundKey(f); len(k) >= 2 {
			keys = append(keys, k)
		}
	}
	return keys
}

// fullKey is the sound with its vowels (one per run), after the same
// spelling folds as soundKey: "Saarath" and "Sarath" meet, "Shruti" does not.
func fullKey(s string) string {
	w := foldSpelling(s)
	var out []byte
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c == 'h' && i > 0 {
			continue
		}
		if len(out) > 0 && out[len(out)-1] == c {
			continue
		}
		out = append(out, c)
	}
	return string(out)
}

func foldSpelling(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		}
	}
	w := b.String()
	for _, rep := range [][2]string{{"three", "sri"}, {"shree", "sri"}, {"shri", "sri"}, {"thr", "sr"}, {"ph", "f"}, {"th", "t"}, {"sh", "s"}, {"ch", "c"}, {"dh", "d"}, {"bh", "b"}, {"kh", "k"}, {"gh", "g"}, {"z", "j"}, {"v", "w"}, {"q", "k"}, {"x", "ks"}, {"ck", "k"}, {"ee", "i"}, {"oo", "u"}} {
		w = strings.ReplaceAll(w, rep[0], rep[1])
	}
	return w
}

var digitWord = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
var teenWord = map[string]string{"10": "ten", "11": "eleven", "12": "twelve", "13": "thirteen", "14": "fourteen", "15": "fifteen", "16": "sixteen", "17": "seventeen", "18": "eighteen", "19": "nineteen"}
var tensWord = map[byte]string{'2': "twenty", '3': "thirty", '4': "forty", '5': "fifty", '6': "sixty", '7': "seventy", '8': "eighty", '9': "ninety"}

func twoDigits(s string) string {
	if w, ok := teenWord[s]; ok {
		return w
	}
	if s[0] == '0' {
		return digitWord[s[1]-'0']
	}
	w := tensWord[s[0]]
	if s[1] != '0' {
		w += " " + digitWord[s[1]-'0']
	}
	return w
}

// numbersAsWords returns the ways a number in s is said, or s unchanged.
func numbersAsWords(s string) []string {
	num := regexp.MustCompile(`\d+`)
	if !num.MatchString(s) {
		return []string{s}
	}
	ways := []string{s}
	expand := func(f func(string) string) {
		ways = append(ways, num.ReplaceAllStringFunc(s, f))
	}
	expand(func(n string) string { // 310 -> three ten
		if len(n) == 3 {
			return digitWord[n[0]-'0'] + " " + twoDigits(n[1:])
		}
		if len(n) == 2 {
			return twoDigits(n)
		}
		var ws []string
		for _, c := range n {
			ws = append(ws, digitWord[c-'0'])
		}
		return strings.Join(ws, " ")
	})
	expand(func(n string) string { // 310 -> three one zero
		var ws []string
		for _, c := range n {
			ws = append(ws, digitWord[c-'0'])
		}
		return strings.Join(ws, " ")
	})
	return ways[1:]
}

/**
 * soundKey: a rough key for how a name sounds in Indian English, so names
 * Whisper spells differently still meet. "th" and "sh" are said close to
 * "s"/"t", "v" and "w" alike, "z" and "j", "ph" is "f", doubled letters and
 * "h" after a consonant fall away, and vowels after the first sound go.
 */
func soundKey(s string) string {
	w := foldSpelling(s)
	if w == "" {
		return ""
	}
	var out []byte
	for i := 0; i < len(w); i++ {
		c := w[i]
		vowel := strings.IndexByte("aeiouy", c) >= 0
		if i > 0 && vowel {
			continue
		}
		if c == 'h' && i > 0 {
			continue
		}
		if len(out) > 0 && out[len(out)-1] == c {
			continue
		}
		out = append(out, c)
	}
	return string(out)
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = prev[j] + 1
			if v := cur[j-1] + 1; v < cur[j] {
				cur[j] = v
			}
			if v := prev[j-1] + cost; v < cur[j] {
				cur[j] = v
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// ── Who the user deals with ──

var voiceContacts struct {
	sync.Mutex
	names []string
	at    time.Time
}

/**
 * contactNames: first names (and full names) of the people the user deals
 * with: their Slack workspace and the senders in their Inbox. Kept 10
 * minutes; on a fresh start the Inbox's senders answer at once and Slack's
 * directory is read in the background.
 */
func (s *Server) contactNames(ctx context.Context) []string {
	voiceContacts.Lock()
	if time.Since(voiceContacts.at) < 10*time.Minute && voiceContacts.names != nil {
		n := voiceContacts.names
		voiceContacts.Unlock()
		return n
	}
	voiceContacts.Unlock()
	counts := map[string]int{}
	add := func(full string, weight int) {
		full = strings.TrimSpace(strings.Trim(full, `"'`))
		if i := strings.Index(full, "<"); i >= 0 {
			full = strings.TrimSpace(full[:i])
		}
		if full == "" || strings.Contains(full, "@") || len(full) > 40 {
			return
		}
		first := strings.Fields(full)[0]
		if len(first) >= 3 && !notNames[strings.ToLower(first)] {
			counts[first] += weight
		}
		if strings.Contains(full, " ") {
			counts[full] += weight
		}
	}
	if s.Store != nil && !s.inboxHiddenFor(ctx) {
		if items, err := s.Store.InboxItems(ctx); err == nil {
			for _, it := range items {
				add(it.Sender, 3)
			}
		}
		// Who you answered or acted on lately counts most.
		if acts, err := s.Store.InboxActivitySince(ctx, time.Now().AddDate(0, 0, -60), 2000); err == nil {
			for _, a := range acts {
				add(a.Sender, 5)
			}
		}
	}
	if s.Inbox != nil && !s.inboxHiddenFor(ctx) {
		sctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		if people, err := s.Inbox.SlackPeople(sctx); err == nil {
			for _, p := range people {
				add(p.Name, 1)
				if p.RealName != "" && p.RealName != p.Name {
					add(p.RealName, 1)
				}
			}
		}
		cancel()
	}
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.SliceStable(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	voiceContacts.Lock()
	voiceContacts.names, voiceContacts.at = names, time.Now()
	voiceContacts.Unlock()
	return names
}

// commandHint is Whisper's prompt for a spoken command: how commands are
// said, then the people most likely to be named (single first names first).
// speechHint: the prompt for ordinary speech (dictation, voice notes,
// meetings). Your people, then the app's words, then the session's own terms.
// No example commands: Whisper copies a prompt's style, and a list of
// commands would push a dictated paragraph toward short imperatives.
func speechHint(contacts []string, vocabulary string) string {
	var b strings.Builder
	b.WriteString("People: ")
	n := 0
	for _, c := range contacts {
		if strings.Contains(c, " ") {
			continue
		}
		if b.Len()+len(c)+2 > 420 {
			break
		}
		if n > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c)
		n++
	}
	b.WriteString(". Terms: RippleHire, pendency, HDFC, Slack, Teams.")
	if vocabulary != "" {
		b.WriteString(" ")
		b.WriteString(vocabulary)
	}
	return b.String()
}

// looksLikeLoop: Whisper over silence or noise repeats one phrase ("I'm not
// sure how to do this. I'm not sure how to do this. ...") or echoes its prompt
// ("Terms: ..."). True when one sentence is most of the text, three times or
// more, or the text is only a prompt echo.
func looksLikeLoop(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if strings.HasPrefix(t, "Terms:") || strings.HasPrefix(t, "People:") {
		return true
	}
	parts := strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return r == '.' || r == ',' || r == '!' || r == '?' })
	counts := map[string]int{}
	n := 0
	for _, p := range parts {
		p = strings.TrimSpace(p)
		for _, lead := range []string{"but ", "and ", "so "} {
			p = strings.TrimPrefix(p, lead)
		}
		if len(p) < 3 {
			continue
		}
		counts[p]++
		n++
	}
	for _, c := range counts {
		if c >= 3 && c*2 >= n {
			return true
		}
	}
	return false
}

// collapseRepeats keeps one of a sentence Whisper repeated back to back
// ("Looks fine. Looks fine. Looks fine." -> "Looks fine."). Only exact
// repeats in a row (ignoring case, "but"/"and"/"so" and punctuation).
func collapseRepeats(text string) string {
	t := strings.TrimSpace(text)
	var out []string
	last := ""
	start := 0
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		for _, lead := range []string{"but ", "and ", "so "} {
			s = strings.TrimPrefix(s, lead)
		}
		return strings.Trim(s, ".,!? ")
	}
	for i, r := range t {
		if r == '.' || r == '!' || r == '?' || r == ',' || i == len(t)-1 {
			end := i + len(string(r))
			piece := t[start:end]
			start = end
			n := norm(piece)
			if n != "" && n == last {
				continue
			}
			if n != "" {
				last = n
			}
			out = append(out, piece)
		}
	}
	if start < len(t) {
		out = append(out, t[start:])
	}
	res := strings.TrimSpace(strings.Join(out, ""))
	res = strings.TrimRight(res, ",")
	return res
}

func commandHint(contacts []string) string {
	var b strings.Builder
	// People first: Whisper leans hardest on the start of its prompt, and
	// names are what it cannot guess.
	b.WriteString("People: ")
	n := 0
	for _, c := range contacts {
		if strings.Contains(c, " ") {
			continue
		}
		if b.Len()+len(c)+2 > 880-len(commandPhrases) {
			break
		}
		if n > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c)
		n++
	}
	b.WriteString(". ")
	b.WriteString(commandPhrases)
	return b.String()
}
