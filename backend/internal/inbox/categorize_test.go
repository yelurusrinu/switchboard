package inbox

import (
	"fmt"
	"testing"

	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestCategorize(t *testing.T) {
	me := Me{Email: "bhargava@equal.in", Names: []string{"Bhargava"}}
	mail := func(from, to, body, title string) store.InboxItem {
		return store.InboxItem{Source: "gmail", Title: title, FullContent: "--- d ---\nFrom: " + from + "\nTo: " + to + "\n\n" + body}
	}
	cases := []struct {
		name      string
		it        store.InboxItem
		mentioned bool
		kind      string
	}{
		{"to me, client", mail("Rajvi <rajvi@hdfc.bank.in>", "Bhargava <bhargava@equal.in>", "please check", "PAN failed"), true, "client"},
		{"cc only, not named", mail("Rajvi <rajvi@hdfc.bank.in>", "support@equal.in", "please check", "PAN failed"), false, "client"},
		{"named in body", mail("Rajvi <rajvi@hdfc.bank.in>", "support@equal.in", "Hi Bhargava, can you look", "x"), true, "client"},
		{"team", mail("Venkat <venkat@equal.in>", "eng@equal.in", "deploy", "x"), false, "team"},
		{"automated", mail("Jira <jira@equal.atlassian.net>", "bhargava@equal.in", "ticket", "x"), true, "automated"},
		{"newsletter", mail("News <news@vendor.io>", "all@equal.in", "click to unsubscribe", "Weekly"), false, "newsletter"},
		{"calendar", mail("Priya <p@acme.example>", "bhargava@equal.in", "x", "Invitation: Sync @ Mon"), true, "calendar"},
		{"slack dm", store.InboxItem{Source: "slack", Folder: "Direct messages"}, true, "team"},
		{"slack @here", store.InboxItem{Source: "slack", Folder: "@here / @channel"}, false, "announcement"},
	}
	for _, c := range cases {
		m, k := Categorize(c.it, me)
		if m != c.mentioned || k != c.kind {
			t.Errorf("%s: got (%v, %s), want (%v, %s)", c.name, m, k, c.mentioned, c.kind)
		}
	}
}

func TestMentionsUseTheAccountTheMailCameTo(t *testing.T) {
	me := Me{Email: "me@equal.in", ByConn: map[string]string{"gmail": "me@equal.in", "gmail~2": "support@equal.in", "outlook": "me@moneyone.in"}}
	mail := func(conn, to string) store.InboxItem {
		return store.InboxItem{Source: strings.Split(conn, "~")[0], Conn: conn, FullContent: "From: Ravi <ravi@hdfc.bank.in>\nTo: " + to + "\n\nhello"}
	}
	if m, _ := Categorize(mail("outlook", "me@moneyone.in"), me); !m {
		t.Error("Outlook mail to your Outlook address is a mention")
	}
	if m, _ := Categorize(mail("gmail~2", "support@equal.in"), me); !m {
		t.Error("mail to the second account is for you on that account")
	}
	if m, _ := Categorize(mail("gmail", "team@equal.in"), me); m {
		t.Error("a list is not a mention")
	}
}

// "You": the sender spoke to you by name in what they wrote. Not being in To, not a passing mention,
// not your name in the history the reply quotes, and not mail you sent.
func TestAddressedYou(t *testing.T) {
	me := Me{Email: "bhargava@equal.in", Names: []string{"bhargava", "Bhargava", "Chinthoju"}}
	msg := func(from, body string) store.InboxItem {
		return store.InboxItem{Source: "gmail", FullContent: "--- d ---\nFrom: " + from + "\nTo: Team <team@equal.in>\n\n" + body}
	}
	cases := []struct {
		name string
		it   store.InboxItem
		want bool
	}{
		{"greeting", msg("Rajvi <rajvi@hdfc.bank.in>", "Hi Bhargava,\n\nCan you look at this?"), true},
		{"greeting any case", msg("Rajvi <rajvi@hdfc.bank.in>", "hi BHARGAVA\nplease check"), true},
		{"tagged", msg("Rajvi <rajvi@hdfc.bank.in>", "Team, please review.\n\n@Bhargava can you approve?"), true},
		{"name starts a line", msg("Rajvi <rajvi@hdfc.bank.in>", "Hello all,\n\nBhargava, can you approve this?"), true},
		{"passing mention is not it", msg("Rajvi <rajvi@hdfc.bank.in>", "Hello all,\n\nWe discussed this with Bhargava last week and agreed."), false},
		{"no name", msg("Rajvi <rajvi@hdfc.bank.in>", "Hi team,\n\nPlease check."), false},
		{"name only in the quoted history", msg("Rajvi <rajvi@hdfc.bank.in>", "Thanks, done.\n\nOn Mon, 5 Oct 2026 at 10:00, Priya <p@x.in> wrote:\n> Hi Bhargava, please check"), false},
		{"name only in outlook history", msg("Rajvi <rajvi@hdfc.bank.in>", "Done.\n\nFrom: Priya <p@x.in>\nSent: Monday\nTo: Bhargava\n\nHi Bhargava, please check"), false},
		{"tagged only in the quoted history", msg("Rajvi <rajvi@hdfc.bank.in>", "Thanks, done.\n\nOn Mon, 5 Oct 2026 at 10:00, Priya <p@x.in> wrote:\n> @Bhargava can you approve?\nBhargava, please check"), false},
		{"line-start name only in outlook history", msg("Rajvi <rajvi@hdfc.bank.in>", "Done.\n\nFrom: Priya <p@x.in>\nSent: Monday\nTo: Bhargava\n\nBhargava, please check"), false},
		{"greeting after a classification banner (the EPFO mail)", msg("Mamta <mamtaa.todai@hdfc.bank.in>", "Classification - Confidential\r\n\r\nDear Bhargava,\r\n\r\nPlease find below the list"), true},
		{"greeting after a bracketed banner", msg("Usha <usha@onemoney.in>", "[CLASSIFICATION: INTERNAL]\n\nHi Bhargava, please look"), true},
		{"greeting after an external banner", msg("Usha <usha@x.in>", "[EXTERNAL EMAIL]\nCAUTION: do not click links\n\nHello Bhargava,\nplease look"), true},
		{"banner then a greeting to someone else", msg("Mamta <m@hdfc.bank.in>", "Classification - Internal\r\n\r\nDear Simon,\r\n\r\nPlease ask Bhargava to check"), false},
		{"banner only", msg("Mamta <m@hdfc.bank.in>", "Classification - Internal\r\n\r\nPlease check"), false},
		{"typo: a letter missing (the onboarding-kit mail)", msg("Mamta <m@hdfc.bank.in>", "Classification - Internal\r\n\r\nDear Bhargva, Simon\r\n\r\nPlease refer below file"), true},
		{"typo: a letter added", msg("Mamta <m@hdfc.bank.in>", "Dear Bhargavaa,\n\nplease check"), true},
		{"typo: a letter changed", msg("Mamta <m@hdfc.bank.in>", "Hi Bhargaya,\n\nplease check"), true},
		{"typo: two letters swapped", msg("Mamta <m@hdfc.bank.in>", "Hi Bhagrava,\n\nplease check"), true},
		{"a different person with a near name is not you", msg("Mamta <m@hdfc.bank.in>", "Dear Bhargavi,\n\nplease check"), false},
		{"a different name is not you", msg("Mamta <m@hdfc.bank.in>", "Dear Bharat,\n\nplease check"), false},
		{"a typo is only read in the greeting, not mid-sentence", msg("Mamta <m@hdfc.bank.in>", "Hello all,\n\nPlease ask Bhargva to check"), false},
		{"newest is theirs but quotes your earlier mail (the onboarding-kit thread)", store.InboxItem{Source: "gmail", FullContent: "--- a ---\nFrom: Mamta <m@hdfc.bank.in>\nTo: bhargava@equal.in\n\nfirst\n\n--- b ---\nFrom: bhargava@equal.in\nTo: m@hdfc.bank.in\n\nok\n\n--- c ---\nFrom: Mamta <m@hdfc.bank.in>\nTo: bhargava@equal.in\n\nDear Bhargava\r\n\r\nPlease find the file\r\n________________________________\r\nFrom: bhargava@equal.in <bhargava@equal.in>\r\nSent: Monday\r\n\r\nok"}, true},
		{"newest is yours, an earlier one was theirs", store.InboxItem{Source: "gmail", FullContent: "--- a ---\nFrom: Mamta <m@hdfc.bank.in>\nTo: bhargava@equal.in\n\nDear Bhargava, hello\n\n--- b ---\nFrom: Bhargava <bhargava@equal.in>\nTo: m@hdfc.bank.in\n\nDear Mamta, noted"}, false},
		{"mail you sent yourself", msg("Bhargava <bhargava@equal.in>", "Hi Bhargava, note to self"), false},
		{"newest message only", store.InboxItem{Source: "gmail", FullContent: "--- a ---\nFrom: P <p@x.in>\nTo: x@y.in\n\nHi Bhargava, first\n\n--- b ---\nFrom: Rajvi <rajvi@hdfc.bank.in>\nTo: x@y.in\n\nThanks all, noted."}, false},
		{"slack is not mail", store.InboxItem{Source: "slack", FullContent: "Hi Bhargava"}, false},
	}
	for _, c := range cases {
		if got := AddressedYou(c.it, me); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// A thread as a model sees it: what each person wrote, in order, without the history each reply repeats.
func TestWithoutQuotedHistoryKeepsWhatEachPersonWrote(t *testing.T) {
	thread := "--- Mon, 26 Oct 2026 ---\nFrom: Priya <p@acme.example>\nTo: me@equal.in\n\nCan you do SSO for 400 seats?\n\n" +
		"--- Tue, 27 Oct 2026 ---\nFrom: me@equal.in\nTo: p@acme.example\n\nYes, in Q4.\n\nOn Mon, 26 Oct 2026 at 5:30 pm, Priya <p@acme.example> wrote:\n> Can you do SSO for 400 seats?\n\n" +
		"--- Wed, 28 Oct 2026 ---\nFrom: Priya <p@acme.example>\nTo: me@equal.in\n\nGreat. What will it cost?\n\n> Yes, in Q4.\n>> Can you do SSO for 400 seats?\n\n-----Original Message-----\nFrom: me@equal.in\nSent: Tuesday\nYes, in Q4.\n"
	got := WithoutQuotedHistory(thread)
	for _, want := range []string{"Can you do SSO for 400 seats?", "Yes, in Q4.", "Great. What will it cost?", "From: Priya", "From: me@equal.in", "To: me@equal.in", "To: p@acme.example", "--- Tue, 27 Oct 2026 ---"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "Can you do SSO for 400 seats?") != 1 || strings.Count(got, "Yes, in Q4.") != 1 {
		t.Errorf("quoted copies were kept:\n%s", got)
	}
	for _, bad := range []string{"wrote:", "> ", "Original Message", "Sent: Tuesday"} {
		if strings.Contains(got, bad) {
			t.Errorf("kept %q:\n%s", bad, got)
		}
	}
	if len(got) >= len(thread) {
		t.Errorf("not shorter: %d of %d", len(got), len(thread))
	}
	// A message that merely has a "From:" header line is not a quote; text with no quoting is unchanged.
	plain := "--- d ---\nFrom: A\n\nhello\nsecond line"
	if WithoutQuotedHistory(plain) != plain {
		t.Errorf("plain thread changed: %q", WithoutQuotedHistory(plain))
	}
}

// The point of it: ten replies each quoting everything before is a very long text that says little more than the last.
func TestWithoutQuotedHistoryShrinksAGrowingTrail(t *testing.T) {
	var thread, quoted strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&thread, "--- day %d ---\nFrom: P <p@x.example>\n\nmessage %d says something new\n\nOn Mon, 26 Oct 2026 at 5:30 pm, Q <q@x.example> wrote:\n%s\n", i, i, quoted.String())
		for _, l := range strings.Split(fmt.Sprintf("message %d says something new\n%s", i, strings.Repeat("an earlier line that gets repeated\n", 8)), "\n") {
			quoted.WriteString("> " + l + "\n")
		}
	}
	got := WithoutQuotedHistory(thread.String())
	if len(got)*5 > thread.Len() {
		t.Errorf("a growing trail only went from %d to %d bytes", thread.Len(), len(got))
	}
	for i := 0; i < 12; i++ {
		if !strings.Contains(got, fmt.Sprintf("message %d says something new", i)) {
			t.Errorf("lost message %d", i)
		}
	}
}
