package sandbox

import (
	"strings"
	"testing"
)

func TestMailHintNamesTheDispatchDraftToolsAndSaysNothingIsSent(t *testing.T) {
	for _, want := range []string{"inbox_reply_draft", "mail_draft", "Nothing is sent"} {
		if !strings.Contains(MailHint, want) {
			t.Fatalf("hint lacks %q", want)
		}
	}
	if len(MailHint) > 600 {
		t.Fatalf("the hint grew to %d bytes; it is paid for on every first turn", len(MailHint))
	}
}

func TestWithMailHintOnlyWhenToolsAreAttachedAndKeepsTheUsersWordsLast(t *testing.T) {
	SetMailHint(false)
	if WithMailHint("do it") != "do it" {
		t.Fatal("the note went in with no tools attached: it would send the model looking for tools that are not there")
	}
	SetMailHint(true)
	defer SetMailHint(false)
	out := WithMailHint("do it")
	if !strings.HasPrefix(out, "Dispatch note:") || !strings.HasSuffix(out, "\n\ndo it") {
		t.Fatalf("%q", out)
	}
	if WithMailHint("  ") != "  " {
		t.Fatal("an empty prompt was changed")
	}
}
