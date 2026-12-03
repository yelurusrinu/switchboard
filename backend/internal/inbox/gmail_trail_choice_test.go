package inbox

import (
	"context"
	"strings"
	"testing"
)

/**
 * The person chooses whether the earlier emails go under a reply. The default is with them (clients lost context
 * without); "no trail" sends exactly what was written, on the same thread.
 */

func TestReplyWithoutTheTrailSendsOnlyTheNewText(t *testing.T) {
	var sent map[string]string
	g := replyServer(t, trailThread(), &sent)
	body := PlainBody("About 4 lakh a year.")
	body.NoTrail = true
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", body); err != nil {
		t.Fatal(err)
	}
	msg := rawOf(t, sent)
	if !strings.Contains(msg, "About 4 lakh a year.") {
		t.Fatalf("the new text is missing:\n%s", msg)
	}
	for _, not := range []string{"wrote:", "What will it cost?", "We need Okta."} {
		if strings.Contains(msg, not) {
			t.Errorf("the trail was sent although it was switched off (%q):\n%s", not, msg)
		}
	}
	// Still the same reply, on the same thread.
	for _, want := range []string{"In-Reply-To: <p3@acme>", "Subject: Re: SSO?"} {
		if !strings.Contains(msg, want) {
			t.Errorf("lost %q:\n%s", want, msg)
		}
	}
}

func TestFormattedReplyWithoutTheTrailHasNoQuoteBlock(t *testing.T) {
	var sent map[string]string
	g := replyServer(t, trailThread(), &sent)
	body := MailBody{Text: "About 4 lakh.", HTML: "<div>About <b>4 lakh</b>.</div>", NoTrail: true}
	if _, err := g.Reply(context.Background(), "T1", "me@equal.in", body); err != nil {
		t.Fatal(err)
	}
	msg := rawOf(t, sent)
	if strings.Contains(msg, "gmail_quote") || strings.Contains(msg, "wrote:") {
		t.Errorf("a quote block went out although the trail was switched off:\n%s", msg)
	}
}

func TestSavedDraftSentWithoutTheTrailGoesAsWritten(t *testing.T) {
	var put, send string
	g := draftTrailServer(t, &put, &send)
	body := PlainBody("Only about 4 lakh a year.")
	body.NoTrail = true
	if _, err := g.SaveDraft(context.Background(), "T1", "dm1", "me@equal.in", body, ReplyRecipients{To: []string{"priya@acme.example"}}, true); err != nil {
		t.Fatal(err)
	}
	msg := rawFromPut(t, put)
	if !strings.Contains(msg, "Only about 4 lakh a year.") || strings.Contains(msg, "wrote:") || strings.Contains(msg, "What will it cost?") {
		t.Errorf("the draft sent without the trail carried it (or lost its text):\n%s", msg)
	}
	if !strings.Contains(send, `"r1"`) {
		t.Errorf("not sent: %q", send)
	}
}

func TestDraftSentAsItIsWithoutTheTrailIsNotRewritten(t *testing.T) {
	var put, send string
	g := draftTrailServer(t, &put, &send)
	if err := g.SendDraftAsIs(context.Background(), "T1", "dm1", true); err != nil {
		t.Fatal(err)
	}
	if put != "" {
		t.Errorf("the draft was rewritten with a trail although it was switched off: %q", put)
	}
	if !strings.Contains(send, `"r1"`) {
		t.Errorf("not sent: %q", send)
	}
}

// What the person sees under the editor is what goes out: the preview and the sent trail come from one rule.
func TestTrailPreviewIsWhatIsSent(t *testing.T) {
	msgs := trailThread()
	kept, cut := trailParts(msgs)
	if cut != 0 || len(kept) != 3 {
		t.Fatalf("kept %d cut %d", len(kept), cut)
	}
	sentText, _ := quoteThread(msgs)
	for _, p := range kept {
		if !strings.Contains(sentText, p.lead) || !strings.Contains(sentText, strings.Split(p.text, "\n")[0]) {
			t.Errorf("the preview shows something that is not sent: %q", p.lead)
		}
	}
	// Newest first, drafts left out.
	if !strings.Contains(kept[0].text, "Great. What will it cost?") || strings.Contains(sentText, "DRAFT TEXT NOT SENT YET") {
		t.Errorf("order or drafts wrong: %+v", kept)
	}
}

func TestTrailPreviewSaysHowManyOldOnesWereCut(t *testing.T) {
	var msgs []gmailMessage
	for i := 0; i < 40; i++ {
		msgs = append(msgs, textMsg("m"+string(rune('a'+i%26))+string(rune('a'+i/26)), "T1", []string{"INBOX"}, map[string]string{"From": "P <p@x.example>", "Date": "Mon, 26 Oct 2026 17:30:45 +0530"}, strings.Repeat("x", 4000)))
	}
	kept, cut := trailParts(msgs)
	if cut == 0 || len(kept)+cut != 40 {
		t.Errorf("kept %d cut %d of 40", len(kept), cut)
	}
}
