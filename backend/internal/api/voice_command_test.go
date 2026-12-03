package api

import (
	"strings"
	"testing"
)

// The people a user deals with (from Slack and the Inbox).
var testContacts = []string{"Srijan", "Srijan Mukherjee", "Sricharan", "Srikanth", "Dhoorjati", "Sarath", "Simon", "Swapnali", "Sandy", "Rajvi", "Priya", "Ravi", "Shruti", "Sri"}

// A spoken command read the way this app means it: "<x> message" can only be
// a Slack, Teams or email message; a name after "to"/"from"/"ask" is one of
// the user's people, matched by how it sounds (numbers read out as words).
func TestFixCommandReadsAgainstTheApp(t *testing.T) {
	cases := map[string]string{
		// The reported one.
		"send a flag message to 310":                        "send a Slack message to Srijan",
		"Send a flag message to 310.":                       "Send a Slack message to Srijan.",
		"Send a Slack message to Srajan.":                   "Send a Slack message to Srijan.",
		"send a black message to srijan saying build is ok": "send a Slack message to Srijan saying build is ok",
		"Send a themes message to Ravi.":                    "Send a Teams message to Ravi.",
		"Ask Shree Charan on flag about the RH report.":     "Ask Sricharan on Slack about the RH report.",
		"Reply to the email from Dojiti.":                   "Reply to the email from Dhoorjati.",
		"Reply to the email from Dhurjati.":                 "Reply to the email from Dhoorjati.",
		"Snooz this until tomorrow.":                        "snooze this until tomorrow.",
		"Hand this overtone agent.":                         "Hand this over to an agent.",
		"Send it to Saarath":                                "Send it to Sarath",
		// Seen from real Whisper on Indian-English speech.
		"Send a team's message to Switnali.": "Send a Teams message to Swapnali.",
		"Mark all from Ripple hire done.":    "Mark all from RippleHire done.",
		"Send a Slack message to Shrijan.":   "Send a Slack message to Srijan.",
		"Reply to the email from Dhorjiti.":  "Reply to the email from Dhoorjati.",
		"Fing-sree-jian onslaught":           "Ping Srijan on Slack",
		"Ask Dhoorjati about the Fendancy.":  "Ask Dhoorjati about the pendency.",
		"Send it by e-mail to Ravi":          "Send it by e-mail to Ravi",
		"Set up a follow-up for next week":   "Set up a follow-up for next week",
		"Reply to the check-in thread":       "Reply to the check-in thread",
		// From the user's own voice.
		"Thank this list to Srijan.":         "Send this list to Srijan.",
		"Send a sample flag message to 310.": "Send a sample Slack message to Srijan.",
		"Thank you for the update":           "Thank you for the update",
		// From the unseen set.
		"Message Shajan on Slack.":             "Message Srijan on Slack.",
		"Ask Swapanali for the Fandancy list.": "Ask Swapnali for the pendency list.",
		"Snooze this for two hours.":           "Snooze this for two hours.",
		"Send a Teams message to Shrikant.":    "Send a Teams message to Srikanth.",
		// Left alone: already right, not a name, or not sure.
		"Send a Slack message to Srijan.":    "Send a Slack message to Srijan.",
		"Snooze this until tomorrow.":        "Snooze this until tomorrow.",
		"Mark all from RippleHire done.":     "Mark all from RippleHire done.",
		"What is waiting on me?":             "What is waiting on me?",
		"Move it to the HDFC folder":         "Move it to the HDFC folder",
		"Send a red flag to the team":        "Send a red flag to the team",
		"Reply to the email from Kubernetes": "Reply to the email from Kubernetes",
	}
	for in, want := range cases {
		if got := fixCommand(in, testContacts); got != want {
			t.Errorf("%q\n  got  %q\n  want %q", in, got, want)
		}
	}
}

// Two people who sound equally like it: no guess.
func TestFixCommandDoesNotGuessBetweenTwo(t *testing.T) {
	if got := fixCommand("send it to Rami", []string{"Ravi", "Rani"}); got != "send it to Rami" {
		t.Fatalf("guessed: %q", got)
	}
}

// The hint tells Whisper how commands are said and who might be named.
func TestCommandHint(t *testing.T) {
	h := commandHint([]string{"Srijan", "Srijan Mukherjee", "Dhoorjati"})
	for _, want := range []string{"Send a Slack message to", "Srijan", "Dhoorjati"} {
		if !contains(h, want) {
			t.Fatalf("hint lacks %q: %s", want, h)
		}
	}
	if contains(h, "Mukherjee") {
		t.Fatalf("full names crowd the hint: %s", h)
	}
	long := make([]string, 0, 500)
	for i := 0; i < 500; i++ {
		long = append(long, "Personname")
	}
	if n := len(commandHint(long)); n > 900 {
		t.Fatalf("hint too long: %d", n)
	}
}

// Dictation and voice notes get the name and app-word help too, but not the
// command readings: in a sentence "flag", "thank" and "black" can be meant.
func TestFixSpeechHelpsNamesWithoutCommandReadings(t *testing.T) {
	cases := map[string]string{
		// Names after to / from / ask / tell / with, by sound.
		"I spoke to Dojiti about the RH report.":         "I spoke to Dhoorjati about the RH report.",
		"Need to check with Shree Charan before Friday.": "Need to check with Shree Charan before Friday.",
		"Got a mail from Swapanali about the pendency.":  "Got a mail from Swapnali about the pendency.",
		"Tell Shrijan the build is green.":               "Tell Srijan the build is green.",
		"Fing-sree-jian was on the call too.":            "Fing sree jian was on the call too.",
		// App words.
		"The Ripple hire candidates have a Fendancy.": "The RippleHire candidates have a pendency.",
		"Status on RipleHire and Ripple Haya.":        "Status on RippleHire and RippleHire.",
		// A sentence that opens with a misheard person.
		"Shrijan will share the report by Friday.":  "Srijan will share the report by Friday.",
		"Sopnali asked about the candidate status.": "Swapnali asked about the candidate status.",
		"Notes. Sarat and Simon joined the call.":   "Notes. Sarath and Simon joined the call.",
		"Someone will share the report by Friday.":  "Someone will share the report by Friday.",
		"Please check with the team.":               "Please check with the team.",
		"Kubernetes will restart the pod.":          "Kubernetes will restart the pod.",
		// Command readings stay out of prose.
		"Thank this team for the quick turnaround.": "Thank this team for the quick turnaround.",
		"Send a flag message if it fails.":          "Send a flag message if it fails.",
		"We need to raise a red flag to the team.":  "We need to raise a red flag to the team.",
		"Talk to them tomorrow morning.":            "Talk to them tomorrow morning.",
		"Move it to the HDFC folder.":               "Move it to the HDFC folder.",
		"Reply to the email from Kubernetes.":       "Reply to the email from Kubernetes.",
		"Thank you for the update.":                 "Thank you for the update.",
	}
	for in, want := range cases {
		if got := fixSpeech(in, testContacts); got != want {
			t.Errorf("%q\n  got  %q\n  want %q", in, got, want)
		}
	}
}

func TestSpeechHintPeopleThenTermsThenVocabulary(t *testing.T) {
	h := speechHint(testContacts, "RH, EPFO, idg-integration-hub")
	if !strings.HasPrefix(h, "People: Srijan, Sricharan") || !strings.Contains(h, "RippleHire") || !strings.HasSuffix(h, "RH, EPFO, idg-integration-hub") {
		t.Fatalf("hint: %q", h)
	}
	if strings.Contains(h, "Send a Slack message") {
		t.Fatalf("speech hint must not carry command examples: %q", h)
	}
}

// Whisper's loops over silence (seen in a real recording) are dropped; real
// speech, even with a repeated word, is kept.
func TestLooksLikeLoop(t *testing.T) {
	loops := []string{
		"Terms: I'm not sure how to do this. I'm not sure how to do this. I'm not sure how to do this.",
		"I'm not sure how to do this, but I'm not sure how to do this, but I'm not sure how to do this, but I'm",
		"The video. The video. The video.",
		"Terms: Hi, hi, hi, hi.",
	}
	for _, s := range loops {
		if !looksLikeLoop(s) {
			t.Errorf("should drop: %q", s)
		}
	}
	keep := []string{
		"Srijan will go from this field.",
		"So everything has to be in the machine by then. 50 hours. 50 hours.",
		"Yes, yes, I agree with the plan and we should ship it on Monday.",
		"Thank you.",
	}
	for _, s := range keep {
		if looksLikeLoop(s) {
			t.Errorf("should keep: %q", s)
		}
	}
}

// Whisper repeating a phrase you said once: kept once, not dropped.
func TestCollapseRepeats(t *testing.T) {
	cases := map[string]string{
		"Looks fine. Looks fine. Looks fine.": "Looks fine.",
		"I'm not sure how to do this, but I'm not sure how to do this, but I'm not sure how to do this.": "I'm not sure how to do this",
		"The video. The video. The video. Then we ship it.":                                              "The video. Then we ship it.",
		"So everything has to be in the machine by then. 50 hours. 50 hours.":                            "So everything has to be in the machine by then. 50 hours.",
		"Yes, I agree. Let's ship on Monday.":                                                            "Yes, I agree. Let's ship on Monday.",
		"Thank you.":                                                                                     "Thank you.",
	}
	for in, want := range cases {
		if got := collapseRepeats(in); got != want {
			t.Errorf("%q\n  got  %q\n  want %q", in, got, want)
		}
	}
}
