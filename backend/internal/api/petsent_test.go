package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestReplyAfterFindsWhatTheAgentSaidAfterTheSentMessage(t *testing.T) {
	turns := []convoTurn{
		{"user", "older question"}, {"assistant", "older answer"},
		{"user", "Please check the collection-app logs for RH152338"},
		{"assistant", "Looking now."}, {"assistant", "Found it: the link expired."},
	}
	r, found := replyAfter(turns, "Please check the collection-app logs for RH152338")
	if !found || r != "Found it: the link expired." {
		t.Fatalf("%q %v", r, found)
	}
	// Sent, not answered yet: found, but no reply (and the older answer is not borrowed).
	r, found = replyAfter(turns[:3], "Please check the collection-app logs for RH152338")
	if !found || r != "" {
		t.Fatalf("unanswered: %q %v", r, found)
	}
	// Scrolled out of what was read: not found, nothing guessed.
	if r, found = replyAfter(turns[:2], "Please check the collection-app logs for RH152338"); found || r != "" {
		t.Fatalf("missing: %q %v", r, found)
	}
}

// The tool records what it sent, and the route lists it for the person only.
func TestPetSentRouteListsWhatWasSent(t *testing.T) {
	_, h := mcpTestServer(t)
	res := do(h, "GET", "/api/v1/pet/sent", "", "")
	if res.Code != http.StatusOK || res.Body.String() == "" {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if got := res.Body.String(); got != "{\"items\":[]}\n" && got != "{\"items\":[]}" {
		t.Fatalf("empty list: %q", got)
	}
}

// A session the list only DEDUCES is running (from how recently it was written to) is not "working"
// once the agent has answered the message; one that is observably running still is.
func TestPetSentWorkingYieldsToAnAnswerOnlyWhenInferred(t *testing.T) {
	if sentWorking("RUNNING", true, true) || !sentWorking("RUNNING", false, true) || !sentWorking("RUNNING", true, false) || sentWorking("IDLE", false, false) {
		t.Fatal("rule changed")
	}
}

// A hand over from the pet's chat is noted through POST /pet/sent and then listed; empty input is refused.
func TestPetSentAddNotesAHandoverAndListsIt(t *testing.T) {
	_, h := mcpTestServer(t)
	if res := do(h, "POST", "/api/v1/pet/sent", "", `{"sessionId":"","text":"x"}`); res.Code != http.StatusBadRequest {
		t.Fatalf("empty session: %d", res.Code)
	}
	if res := do(h, "POST", "/api/v1/pet/sent", "", `{"sessionId":"s1","text":"  "}`); res.Code != http.StatusBadRequest {
		t.Fatalf("empty text: %d", res.Code)
	}
	if res := do(h, "POST", "/api/v1/pet/sent", "", `{"sessionId":"s1","text":"Remove his AWS access"}`); res.Code != http.StatusOK {
		t.Fatalf("add: %d %s", res.Code, res.Body.String())
	}
	got := do(h, "GET", "/api/v1/pet/sent", "", "").Body.String()
	if !strings.Contains(got, "Remove his AWS access") || !strings.Contains(got, `"sessionId":"s1"`) {
		t.Fatalf("not listed: %s", got)
	}
}
