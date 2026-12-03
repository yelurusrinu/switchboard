package inbox

import (
	"context"
	"testing"
)

// Slack sends a long pasted link as <url|shortened…label>: the address must
// survive, not only the cut-down label (the user's claude.ai artifact link).
func TestSlackLinksKeepTheirAddress(t *testing.T) {
	s := &Slack{names: map[string]string{}}
	in := "hey, can you go thru this doc, <https://claude.ai/artifact/9f2c1e?sk=B-uzS4oW-IZAGnDDU96UxYz#section-2|claude.ai/artifact/…?sk=B-uzS4oW-IZAGnDDU96U…#…>\nand <https://acme.com/plan|the plan> &amp; <https://x.io> <mailto:a@b.com|a@b.com> <slack://open|Open>"
	want := "hey, can you go thru this doc, https://claude.ai/artifact/9f2c1e?sk=B-uzS4oW-IZAGnDDU96UxYz#section-2\nand [the plan](https://acme.com/plan) & https://x.io mailto:a@b.com Open"
	if got := s.clean(context.Background(), "", in); got != want {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestHTMLLinksKeepTheirAddress(t *testing.T) {
	got := tidyText(htmlToText(`<p>Read <a href="https://acme.com/doc?a=1&amp;b=2">the doc</a> and <a href='https://x.io'>https://x.io</a>.</p>`))
	want := "Read [the doc](https://acme.com/doc?a=1&b=2) and https://x.io."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
