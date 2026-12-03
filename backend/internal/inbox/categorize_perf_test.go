package inbox

import (
	"strings"
	"testing"
)

// The fast newsletter check must give the same answer as the expression it replaced.
func TestNewsletterHintMatchesTheExpression(t *testing.T) {
	for _, c := range []string{
		"", "hello", "Click to UNSUBSCRIBE here", "our weekly update is out", "Weekly  Update", "a digest of things",
		"view in browser", "View In Browser", "webinar tomorrow", "NEWSLETTER", "undigested", "weekly", "unsub scribe",
		"line one\nline two\nUnsubscribe", "re: your invoice", "viewing in a browser",
	} {
		lower := strings.ToLower(c)
		if got, want := hasNewsletterHint(lower), newsletterHint.MatchString(lower); got != want {
			t.Errorf("%q: fast=%v expression=%v", c, got, want)
		}
	}
}

// The compiled pattern for a name is kept and reused: it must stay that name's own pattern, and a whole word.
func TestNameWordKeepsEachNamesOwnPattern(t *testing.T) {
	for i := 0; i < 2; i++ { // the second round answers from the kept patterns
		if !nameWord("asha").MatchString("hello asha, can you look") {
			t.Fatal("asha did not match her own name")
		}
		if nameWord("asha").MatchString("hello ravi, can you look") {
			t.Fatal("asha matched another name")
		}
		if !nameWord("ravi").MatchString("hello ravi, can you look") {
			t.Fatal("ravi did not match his own name")
		}
		if nameWord("ravi").MatchString("hello ravinder") {
			t.Fatal("a name matched inside a longer word")
		}
	}
}
