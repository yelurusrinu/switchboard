package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type handoverRig struct {
	sent    []string
	started []string
}

func newHandoverRig(t *testing.T) (*Server, http.Handler, *handoverRig) {
	t.Helper()
	srv, h := mcpTestServer(t)
	rig := &handoverRig{}
	srv.handoverSendFn = func(_ context.Context, sid, text string) error {
		rig.sent = append(rig.sent, sid+"|"+text)
		return nil
	}
	srv.handoverStartFn = func(_ context.Context, dir, text string) (string, error) {
		rig.started = append(rig.started, dir+"|"+text)
		return "session_new_1", nil
	}
	_, _, _ = srv.Store.UpsertInboxItems(context.Background(), "github", []store.InboxItem{
		{ID: "github-77", Title: "changed the colour marking of MCA non-listed companies", Sender: "pranay276", Channel: "inifity-tech/idg-integration-hub", ExternalID: "g1", ExternalURL: "https://github.com/inifity-tech/idg-integration-hub/pull/520", FullContent: "PR #520: RED to AMBER for MCA not listed", SourceTime: time.Now()},
	}, true)
	return srv, h, rig
}

// The pet can hand an inbox item to an agent from ANY page: the tool needs no page, sends the instruction first and
// the conversation after, links the item to the agent, records the hand-over and lists it in the Sent tab.
func TestInboxHandoverToolWorksFromAnyPage(t *testing.T) {
	srv, h, rig := newHandoverRig(t)
	ctx := context.Background()
	res := do(h, "POST", "/api/v1/tools/inbox_handover", "", `{"args":{"id":"github-77","instruction":"Review PR 520 and check every comment is addressed. Do not approve.","session_id":"session_wolf_1"}}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Handed over") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(rig.sent) != 1 || len(rig.started) != 0 {
		t.Fatalf("sent %v started %v", rig.sent, rig.started)
	}
	msg := rig.sent[0]
	if !strings.HasPrefix(msg, "session_wolf_1|Review PR 520") {
		t.Fatalf("the instruction must come first: %q", msg)
	}
	for _, want := range []string{"I'm handing you a GitHub notification in inifity-tech/idg-integration-hub from pranay276", "https://github.com/inifity-tech/idg-integration-hub/pull/520", "--- Conversation ---", "PR #520: RED to AMBER"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the agent's message lacks %q:\n%s", want, msg)
		}
	}
	if it, _ := srv.Store.InboxItem(ctx, "github-77"); it.SessionID != "session_wolf_1" {
		t.Errorf("the item was not linked to the agent: %q", it.SessionID)
	}
	acts, _ := srv.Store.InboxActivitySince(ctx, time.Now().Add(-time.Hour), 10)
	found := false
	for _, a := range acts {
		found = found || (a.ItemID == "github-77" && a.Action == "handover" && a.SessionID == "session_wolf_1")
	}
	if !found {
		t.Error("the hand-over was not recorded")
	}
	if sent, _ := srv.Store.PetSentList(ctx, petOwner(nil), 10); len(sent) == 0 {
		t.Error("it is not in the Sent tab")
	}
}

// Without a session it starts a new agent in the workspace, with the same brief.
func TestInboxHandoverStartsANewAgentWhenNoneIsNamed(t *testing.T) {
	srv, h, rig := newHandoverRig(t)
	res := do(h, "POST", "/api/v1/tools/inbox_handover", "", `{"args":{"id":"github-77","instruction":"Review this PR."}}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "a new agent") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if len(rig.started) != 1 || len(rig.sent) != 0 || !strings.Contains(rig.started[0], "Review this PR.") || !strings.Contains(rig.started[0], "--- Conversation ---") {
		t.Fatalf("started %v sent %v", rig.started, rig.sent)
	}
	if it, _ := srv.Store.InboxItem(context.Background(), "github-77"); it.SessionID != "session_new_1" {
		t.Fatalf("not linked to the new agent: %q", it.SessionID)
	}
}

// Refusals: no instruction, an item that is not there, and an account where AI is off. Nothing is sent in any of them.
func TestInboxHandoverRefusals(t *testing.T) {
	srv, h, rig := newHandoverRig(t)
	for _, c := range []struct{ name, body, want string }{
		{"no instruction", `{"args":{"id":"github-77","instruction":"  "}}`, "instruction"},
		{"no such item", `{"args":{"id":"github-nope","instruction":"x"}}`, "not in the Inbox"},
	} {
		res := do(h, "POST", "/api/v1/tools/inbox_handover", "", c.body)
		if res.Code == http.StatusOK || !strings.Contains(strings.ToLower(res.Body.String()), strings.ToLower(c.want)) {
			t.Errorf("%s: %d %s", c.name, res.Code, res.Body.String())
		}
	}
	_ = srv.Store.PutInboxIntegration(context.Background(), store.InboxIntegration{Source: "github"})
	_ = srv.Store.PutInboxSettings(context.Background(), "github", store.InboxSettings{NoAI: true})
	if res := do(h, "POST", "/api/v1/tools/inbox_handover", "", `{"args":{"id":"github-77","instruction":"x"}}`); res.Code == http.StatusOK {
		t.Errorf("an AI-off account's mail was handed to an agent")
	}
	if len(rig.sent)+len(rig.started) != 0 {
		t.Fatalf("something was sent: %v %v", rig.sent, rig.started)
	}
}

// It is a SEND: a client that may only read cannot use it, and it is offered to the pet from any page as a card.
func TestInboxHandoverIsASendOfferedToThePet(t *testing.T) {
	srv, h, rig := newHandoverRig(t)
	found := false
	for _, a := range srv.toolActions() {
		found = found || a.Type == "tool.inbox_handover"
	}
	if !found {
		t.Fatal("the pet is not offered tool.inbox_handover")
	}
	do(h, "POST", "/api/v1/tools/inbox_snooze", "", `{"args":{"ids":["gmail-thread-t9"],"until":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}}`) // makes the assistant's own client
	c, err := srv.Store.MCPClientByName(context.Background(), assistantClientName)
	if err != nil {
		t.Fatal(err)
	}
	_ = srv.Store.SetMCPClientRisk(context.Background(), c.ID, "read")
	if res := do(h, "POST", "/api/v1/tools/inbox_handover", "", `{"args":{"id":"github-77","instruction":"x"}}`); res.Code != http.StatusForbidden {
		t.Fatalf("a read-only assistant handed something over: %d", res.Code)
	}
	if len(rig.sent)+len(rig.started) != 0 {
		t.Fatal("something was sent")
	}
}
