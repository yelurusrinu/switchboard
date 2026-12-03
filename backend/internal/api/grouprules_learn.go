package api

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Learning a RULE from a move.
 *
 * When you move a message to another group and say why, the reason is kept as a lesson the model reads
 * (groupnotes.go). This adds the other half: candidate FILTERS for the group it went to, so the next mail like it
 * is filed in code and needs no model at all.
 *
 * It is deterministic, no model call. The candidates come from the mail you moved and your own words:
 *   - domain:<the sender's domain>        unless it is a generic mailbox provider (gmail.com...), then
 *   - from:<the sender's address>
 *   - word:<word>                         a word that is in your answer AND in that mail's subject or text, as a
 *                                         WHOLE word ("pan" must not catch "company")
 * Each candidate is measured against today's Inbox so you can judge it before accepting: how many mails it
 * catches, how many of those already sit in this group, and how many it would move.
 *
 * It only PROPOSES. Nothing becomes a rule until you press the button.
 */

// FilterProposal is a candidate rule with how it would do on today's Inbox.
type FilterProposal struct {
	Filter string `json:"filter"`
	// Matches: mails the filter catches. InGroup: of those, the ones already in the target group.
	// WouldMove: those a rule would file there that are somewhere else now (never ones you filed yourself).
	Matches   int    `json:"matches"`
	InGroup   int    `json:"inGroup"`
	WouldMove int    `json:"wouldMove"`
	Why       string `json:"why"`
}

var genericMail = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true, "live.com": true, "msn.com": true,
	"yahoo.com": true, "yahoo.in": true, "yahoo.co.in": true, "icloud.com": true, "me.com": true, "proton.me": true,
	"protonmail.com": true, "rediffmail.com": true, "aol.com": true, "zoho.com": true,
}

// minFilterShare is how much of what a proposed filter catches must already be in the target group.
const minFilterShare = 0.4

var learnFiller = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`this that these those there their they them then than with without from have has had been being were was are its his her our you your how why who the and for not but can may all any one two out off new old use get got let say see too yet via per
		the and for not but can could should would will shall may might must about because belongs belong belongs group groups issue issues
		mail mails email emails message messages thread threads goes going went into onto over under just only also very more most some any
		such like what when where which while who whom whose your yours mine ours its it's isn't doesn't don't about always never mostly`) {
		learnFiller[w] = true
	}
}

var wordRE = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9\-]{2,}`)

// answerWords lists the distinct lowercase words (3+ letters, not filler) in a text: "kit" and "UAN" are exactly
// the words that tell groups apart.
func answerWords(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range wordRE.FindAllString(strings.ToLower(s), -1) {
		w = strings.Trim(w, "-")
		if len(w) < 3 || learnFiller[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// senderAddress is the first address on the mail's From line.
func senderAddress(it *store.InboxItem) string {
	for _, src := range []string{headerLineValue(it.FullContent, "From: "), it.Sender} {
		if m := regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+`).FindString(src); m != "" {
			return strings.ToLower(m)
		}
	}
	return ""
}

// proposeFilters builds the candidates for a mail moved to space/issue, because of `answer`, and measures them.
func (s *Server) proposeFilters(ctx context.Context, it *store.InboxItem, space, issue, answer string) []FilterProposal {
	var cands []FilterProposal
	add := func(filter, why string) {
		for _, c := range cands {
			if c.Filter == filter {
				return
			}
		}
		cands = append(cands, FilterProposal{Filter: filter, Why: why})
	}
	if addr := senderAddress(it); addr != "" {
		domain := addr[strings.LastIndex(addr, "@")+1:]
		if genericMail[domain] {
			add("from:"+addr, "from "+addr)
		} else {
			add("domain:"+domain, "sent from "+domain)
		}
	}
	for _, w := range answerWords(answer) {
		if hasWholeWord(it.Title, w) {
			add("word:"+w, "you said \""+w+"\" and it is in the subject")
		} else if hasWholeWord(writtenTextForLearn(it), w) {
			add("word:"+w, "you said \""+w+"\" and it is in the message")
		}
	}
	// Measure each against today's Inbox, and keep the useful ones: at least two mails, best first.
	items, _ := s.Store.InboxItems(ctx)
	filed, _ := s.Store.InboxSpacesAll(ctx)
	now := time.Now()
	var out []FilterProposal
	for _, c := range cands {
		q := inbox.ParseQuery(c.Filter)
		if q.Empty() {
			continue
		}
		for _, m := range items {
			if !q.Match(*m, now) {
				continue
			}
			c.Matches++
			f := filed[m.ID]
			inGroup := f != nil && f.Space == space && f.Issue == issue
			switch {
			case inGroup:
				c.InGroup++
			case f == nil || !f.ByPerson:
				c.WouldMove++
			}
		}
		// Useful only if it is specific: at least two mails, and at least 40% of what it catches already sits in
		// this group (counting the one just moved). A filter that mostly catches mail from OTHER groups, like a
		// whole company's domain against one sub-group, would send everything new there on one tap.
		if c.Matches >= 2 && float64(c.InGroup)/float64(c.Matches) >= minFilterShare {
			out = append(out, c)
		}
	}
	// Precision first (how much of what it catches is already in this group, counting this mail), then reach.
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := float64(out[i].InGroup+1)/float64(out[i].Matches+1), float64(out[j].InGroup+1)/float64(out[j].Matches+1)
		if pi != pj {
			return pi > pj
		}
		return out[i].Matches > out[j].Matches
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func writtenTextForLearn(it *store.InboxItem) string {
	var out []string
	for _, line := range strings.Split(it.FullContent, "\n") {
		l := strings.TrimSpace(line)
		if (strings.HasPrefix(l, "--- ") && strings.HasSuffix(l, " ---")) || strings.HasPrefix(l, "From: ") || strings.HasPrefix(l, "To: ") || strings.HasPrefix(l, "Cc: ") || strings.HasPrefix(l, "Subject: ") || strings.HasPrefix(l, "Date: ") {
			continue
		}
		out = append(out, line)
	}
	return it.Summary + "\n" + strings.Join(out, "\n")
}

// hasWholeWord is the filter language's word: rule, so a proposal is judged the way it will later be applied.
func hasWholeWord(text, word string) bool {
	return inbox.ParseQuery("word:"+word).Match(store.InboxItem{Title: text}, time.Now())
}
