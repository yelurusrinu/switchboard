package inbox

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

/**
 * Slack only notifies someone, and only draws a mention, when the text carries its own markup: <@U123>. The words
 * "@Pawan Kumar Vishwakarma" are shown as plain words and nobody is told.
 *
 * The Inbox's reply box already turns what you pick or type into markup before it sends. But a message also reaches Slack
 * from the assistant, the pet, an agent through MCP and a routine's reply, and those write names as words. So the server
 * does it for every message it posts: a name is made a mention only when it is exactly one person in the workspace.
 * Two people with the same name, or a name nobody has, stay as written: notifying the wrong person is worse than not
 * notifying anyone.
 */

type slackPeopleEntry struct {
	at     time.Time
	people []SlackPerson
}

var (
	slackPeopleMu    sync.Mutex
	slackPeopleCache = map[string]slackPeopleEntry{}
)

const slackPeopleTTL = 10 * time.Minute

// peopleCached lists the workspace's people, kept for a few minutes so a message is not slowed by it every time.
func (s *Slack) peopleCached(ctx context.Context, token string) []SlackPerson {
	key := s.Base + "|" + token
	slackPeopleMu.Lock()
	e, ok := slackPeopleCache[key]
	slackPeopleMu.Unlock()
	if ok && time.Since(e.at) < slackPeopleTTL {
		return e.people
	}
	people, err := s.ListPeople(ctx)
	if err != nil {
		// Not being able to look people up must never stop a message from going: it goes as written.
		return e.people
	}
	slackPeopleMu.Lock()
	slackPeopleCache[key] = slackPeopleEntry{at: time.Now(), people: people}
	slackPeopleMu.Unlock()
	return people
}

// anyAt: is there an @word that is not already markup and not an @here-style group word? Cheap, so no lookup is made for
// a message with no name in it.
var anyAt = regexp.MustCompile(`(^|[^\w@<!./-])@([A-Za-z][\w.]*)`)

func hasNameCandidate(text string) bool {
	for _, m := range anyAt.FindAllStringSubmatch(text, -1) {
		switch strings.ToLower(m[2]) {
		case "here", "channel", "everyone", "all":
			continue
		}
		return true
	}
	return false
}

// mentionMarkup turns @Name into <@ID> for a name that is exactly one person. Text inside `code` is left as written.
func (s *Slack) mentionMarkup(ctx context.Context, token, text string) string {
	if !hasNameCandidate(text) {
		return text
	}
	return mentionsIn(text, s.peopleCached(ctx, token))
}

func mentionsIn(text string, people []SlackPerson) string {
	if len(people) == 0 {
		return text
	}
	// name (lower case) -> the people it could mean. A name that means two people is dropped.
	owners := map[string]map[string]bool{}
	add := func(name, id string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || strings.ContainsAny(name, "<>@`") {
			return
		}
		if owners[name] == nil {
			owners[name] = map[string]bool{}
		}
		owners[name][id] = true
	}
	for _, p := range people {
		add(p.Name, p.ID)
		add(p.RealName, p.ID)
		add(p.Handle, p.ID)
	}
	var names []string
	idOf := map[string]string{}
	var ambiguous []string
	for n, ids := range owners {
		if len(ids) != 1 {
			ambiguous = append(ambiguous, n)
			continue
		}
		names = append(names, n)
		for id := range ids {
			idOf[n] = id
		}
	}
	if len(names) == 0 {
		return text
	}
	// Longest first, so "@Pawan Kumar Vishwakarma" wins over "@Pawan".
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) > len(names[j])
		}
		return names[i] < names[j]
	})
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	re := regexp.MustCompile(`(?i)(^|[^\w@<!./-])@(` + strings.Join(quoted, "|") + `)`)

	convert := func(seg string) string {
		var out strings.Builder
		last := 0
		for _, m := range re.FindAllStringSubmatchIndex(seg, -1) {
			end := m[1]
			// "@Krishna Chaudhary" is two people, though "Krishna" alone is one: the longer name was meant, so it is
			// not shortened to the person who happens to be called just "Krishna".
			if longerAmbiguous(seg[m[3]+1:], strings.ToLower(seg[m[4]:m[5]]), ambiguous) {
				continue
			}
			// A whole name: not the start of a longer word or a longer name ("@Srijans", "@pawan.kumar").
			if end < len(seg) {
				r, _ := utf8.DecodeRuneInString(seg[end:])
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
					continue
				}
			}
			name := strings.ToLower(seg[m[4]:m[5]])
			out.WriteString(seg[last:m[3]]) // up to the "@"
			out.WriteString("<@" + idOf[name] + ">")
			last = end
		}
		out.WriteString(seg[last:])
		return out.String()
	}
	// `code` is left as written: split on backticks, convert only the parts outside them.
	parts := strings.Split(text, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = convert(parts[i])
	}
	return strings.Join(parts, "`")
}

// slackText is what is sent to Slack for a message: names made mentions, then @here and friends.
func (s *Slack) slackText(ctx context.Context, token, text string) string {
	return groupMarkup(s.mentionMarkup(ctx, token, text))
}

// longerAmbiguous: the text after an "@" starts with a name that is a longer form of `short` and means more than one
// person. Matching only the shorter one would tag someone the writer did not name.
func longerAmbiguous(rest, short string, ambiguous []string) bool {
	low := strings.ToLower(rest)
	for _, a := range ambiguous {
		if len(a) > len(short) && strings.HasPrefix(low, a) {
			if len(low) == len(a) {
				return true
			}
			r, _ := utf8.DecodeRuneInString(low[len(a):])
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
				return true
			}
		}
	}
	return false
}
