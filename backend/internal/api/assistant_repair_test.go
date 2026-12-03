package api

import (
	"strings"
	"testing"
)

var repairAllowed = []assistantAction{{Type: "session.send"}}

// The exact answer that showed up as raw JSON: a comma after the last field of "params".
func TestAssistantReplyRepairsTheTrailingCommaAnswer(t *testing.T) {
	raw := "{\"reply\":\"I can't read the logs, but the OB - Data agent can.\\n\\nApprove it to send.\",\"actions\":[{\"type\":\"session.send\",\"params\":{\"text\":\"Please check the \\\"Experience letter\\\" case.\",},\"label\":\"Ask agent\"}]}"
	got := parseAssistantReply(raw, repairAllowed)
	if !strings.HasPrefix(got.Reply, "I can't read the logs") || strings.Contains(got.Reply, `{"`) {
		t.Fatalf("reply: %q", got.Reply)
	}
	if len(got.Actions) != 1 || got.Actions[0].Type != "session.send" || got.Actions[0].Label != "Ask agent" || !strings.Contains(got.Actions[0].Params["text"].(string), `"Experience letter"`) {
		t.Fatalf("actions: %+v", got.Actions)
	}
}

func TestAssistantReplyRepairsRawNewlinesAndCutOffAnswers(t *testing.T) {
	got := parseAssistantReply("{\"reply\":\"Line one\nLine two\",\"actions\":[]}", repairAllowed)
	if got.Reply != "Line one\nLine two" {
		t.Fatalf("raw newline: %q", got.Reply)
	}
	// Cut off in the middle of the actions: the reply is still shown as words, not as JSON.
	got = parseAssistantReply("{\"reply\":\"Done, all clear.\",\"actions\":[{\"type\":\"session.sen", repairAllowed)
	if got.Reply != "Done, all clear." {
		t.Fatalf("cut off: %q", got.Reply)
	}
}

func TestAssistantReplyUnparseableJSONNeverShowsTheBraces(t *testing.T) {
	got := parseAssistantReply(`{"reply": "Hello there" "actions": nonsense}`, repairAllowed)
	if got.Reply != "Hello there" {
		t.Fatalf("%q", got.Reply)
	}
	// Plain words are still shown as they are.
	if got := parseAssistantReply("Just words, no JSON.", repairAllowed); got.Reply != "Just words, no JSON." {
		t.Fatalf("%q", got.Reply)
	}
}

// The pet is told that session.draft is only for the session on screen and that another agent
// gets tool.session_send, and that it has no AWS or shell of its own.
func TestAssistantPromptSaysHowToWriteToAnotherSession(t *testing.T) {
	p := buildAssistantPrompt(assistantRequest{Question: "x"})
	for _, want := range []string{`"session.draft" only fills the message box of the session that is on screen`, `"tool.session_send"`, "no AWS, shell or file access", `use "inbox.handover"`, `"tool.inbox_handover" (it needs no page)`, "propose the \"tool.\" version of the same action", "Do not tell the user to pick"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt lacks %q", want)
		}
	}
}
