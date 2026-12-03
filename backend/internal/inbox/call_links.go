package inbox

import (
	"regexp"
	"sort"
	"strings"
)

// CallLink is a meeting link found in a conversation (Inbox v2, C8). The
// same patterns as the web app's lib/callLinks.ts.
type CallLink struct {
	Service string `json:"service"`
	URL     string `json:"url"`
}

var callPatterns = []struct {
	service string
	re      *regexp.Regexp
}{
	{"Zoom", regexp.MustCompile(`(?i)https://(?:[\w-]+\.)?zoom\.us/(?:j|my|w|s)/[^\s<>"')\]]+`)},
	{"Google Meet", regexp.MustCompile(`(?i)https://meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}(?:\?[^\s<>"')\]]*)?`)},
	{"Teams", regexp.MustCompile(`(?i)https://teams\.(?:microsoft|live)\.com/(?:l/meetup-join|meet)/[^\s<>"')\]]+`)},
	{"Webex", regexp.MustCompile(`(?i)https://[\w-]+\.webex\.com/(?:meet|join|[\w-]+/j\.php)[^\s<>"')\]]*`)},
	{"Slack huddle", regexp.MustCompile(`(?i)https://app\.slack\.com/huddle/[^\s<>"')\]]+`)},
}

// FindCallLinks returns the first call link per service, in the order found.
func FindCallLinks(text string) []CallLink {
	type hit struct {
		CallLink
		at int
	}
	var hits []hit
	for _, p := range callPatterns {
		if loc := p.re.FindStringIndex(text); loc != nil {
			hits = append(hits, hit{CallLink{p.service, strings.TrimRight(text[loc[0]:loc[1]], ".,;:")}, loc[0]})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	out := make([]CallLink, len(hits))
	for i, h := range hits {
		out[i] = h.CallLink
	}
	return out
}
