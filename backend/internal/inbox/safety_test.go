package inbox

import "testing"

func TestLinkMismatches(t *testing.T) {
	html := `<a href="https://evil.example/login">www.hdfcbank.com</a> <a href="https://www.equal.in/x">equal.in</a> <a href="https://ct.sendgrid.net/ls/click?u=1">acme.com</a> <a href="https://x.io">Click here</a>`
	got := LinkMismatches(html)
	if len(got) != 1 || got[0] != "a link that says hdfcbank.com goes to evil.example" {
		t.Fatalf("%v", got)
	}
}

func TestLookalike(t *testing.T) {
	known := []string{"equal.in", "hdfcbank.com", "acme.io"}
	if got := Lookalike("equa1.in", known); got != "equal.in" {
		t.Fatalf("got %q", got)
	}
	if got := Lookalike("hdfcbank.co", known); got != "" {
		// same stem, different ending: not one edit in the stem; leave to first-time hint
		t.Fatalf("got %q", got)
	}
	if got := Lookalike("equal.in", known); got != "" {
		t.Fatalf("own domain flagged: %q", got)
	}
	if got := Lookalike("abcd.io", []string{"abce.io"}); got != "" {
		t.Fatalf("short names are too noisy: %q", got)
	}
}

func TestSafetyQuietOnRealPatterns(t *testing.T) {
	// Security gateways, trackers and file names are not mismatches.
	html := `<a href="https://protect.checkpoint.com/x">equal.in</a><a href="https://vkf.r.us-east-1.awstrack.me/L0">aws.amazon.com</a><a href="https://onemoney.sharepoint.com/f">tracker.xlsx</a><a href="https://d5.na2.hs-sales-engage.com/c">mitigata.com</a>`
	if got := LinkMismatches(html); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	// A subdomain of a different company is not a lookalike of gmail.com.
	if got := Lookalike("email.claude.com", []string{"gmail.com"}); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := Lookalike("mail.equa1.in", []string{"equal.in"}); got != "equal.in" {
		t.Fatalf("got %q", got)
	}
}
