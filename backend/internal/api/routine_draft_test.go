package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The suggestion put in "the message is about" must be about the KIND of message. Whatever the model writes, a plain
// scrubber takes out what only fits one message (emails, ids, numbers, who is named in brackets), so that "no ids" does not
// depend on the model obeying.
func TestGenericDescriptionRemovesWhatOnlyFitsOneMessage(t *testing.T) {
	// The very line the person complained about.
	bad := "HDFC (Kavisha Jain, escalating Swapnali Bhoir and Ritama Dey): Equal checks not triggered for RH648396. Legal checks pending for RH211611, RH580386 and RH655469. RH670580 (a fresher) gets a concealment check error on make offer. Asks the team to resolve."
	got := genericDescription(bad)
	for _, leak := range []string{"Kavisha", "Swapnali", "Ritama", "RH648396", "RH211611", "RH580386", "RH655469", "RH670580", "fresher"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q survived in %q", leak, got)
		}
	}
	if !strings.HasPrefix(got, "HDFC") || !strings.Contains(got, "Equal checks not triggered") {
		t.Errorf("the kind of message was lost: %q", got)
	}
	for in, want := range map[string]string{
		"HDFC: mentions Equal checks not triggered, or checks pending, or a concealment error": "HDFC: mentions Equal checks not triggered, or checks pending, or a concealment error",
		"Invoice from billing@acme.example for INV-20931 due 12/11/2026":                       "Invoice from for due",
		"Priya (priya@x.in) asks about ticket #4821":                                           "Priya asks about ticket #4821",
		"a vendor invoice": "a vendor invoice",
	} {
		g := genericDescription(in)
		if strings.Contains(g, "@") || strings.Contains(g, "20931") || strings.Contains(g, "(") || strings.Contains(g, "  ") || strings.Contains(g, "45,") || strings.Contains(g, "000") {
			t.Errorf("%q -> %q still carries something specific", in, g)
		}
		if in == want && g != want {
			t.Errorf("a good line was changed: %q -> %q", in, g)
		}
	}
	// A line left with a dangling word or a stray mark is a bug: nothing may end on a preposition, "#" or a slash.
	for _, in := range []string{"Invoice from billing@acme.example for INV-20931 due 12/11/2026", "Priya (priya@x.in) asks about ticket #4821", "Payment of Rs 45,000 due 12-11-2026 from Acme", "HDFC (A B): checks not triggered for RH648396. Asks the team to resolve."} {
		g := genericDescription(in)
		if strings.HasSuffix(g, " for") || strings.HasSuffix(g, " due") || strings.HasSuffix(g, " from") || strings.HasSuffix(g, "#") || strings.HasSuffix(g, "/") || strings.HasSuffix(g, ",") || strings.Contains(g, "Asks the team") {
			t.Errorf("%q -> %q ends badly", in, g)
		}
	}
	// The number pattern must run before the id pattern, or "45,000" loses only its "000".
	if g := genericDescription("Total 45,000 pending and ref 1,23,456 open"); strings.Contains(g, "45") || strings.Contains(g, "456") || strings.Contains(g, ",") {
		t.Errorf("a grouped number was half removed: %q", g)
	}
	if g := genericDescription("RH648396"); g != "" {
		t.Errorf("a line that is only an id must become empty so the fallback is used: %q", g)
	}
}

// The fallback (no model): the subject with its Re:/Fwd: and its ids taken off, and nothing is left that names the message.
// The first sentence is the kind; an abbreviation's dot is not the end of it, and an id's is.
func TestFirstSentenceStopsAtTheEndNotAtAnAbbreviation(t *testing.T) {
	for in, want := range map[string]string{
		"HDFC: checks not triggered for RH648396. Asks the team to resolve.": "HDFC: checks not triggered for",
		"Payment of Rs. 5 lakh pending. Please pay":                          "Payment of Rs. 5 lakh pending",
		"Dr. Rao asks about the offer. Needs a reply":                        "Dr. Rao asks about the offer",
		"A vendor invoice with no full stop":                                 "A vendor invoice with no full stop",
		"Checks pending for the candidate stage. Escalated twice. Urgent":    "Checks pending for the candidate stage",
	} {
		g := genericDescription(in)
		if !strings.HasPrefix(g, strings.TrimSuffix(want, " for")) || strings.Contains(g, "Asks") || strings.Contains(g, "Please") || strings.Contains(g, "Needs a reply") || strings.Contains(g, "Escalated") {
			t.Errorf("%q -> %q, want about %q", in, g, want)
		}
	}
}

// Words that were only linking removed ids are tidied, and ordinary phrases are never damaged by it.
func TestLinkingWordsAreTidiedAndRealPhrasesAreKept(t *testing.T) {
	for in, want := range map[string]string{
		"HDFC: checks not triggered for RH648396 or pending for RH211611": "HDFC: checks not triggered or pending",
		// A "for" left before an ordinary word stays: it cannot be told from "checks for the offer", and a leftover "for"
		// is harmless while cutting a real word is not. The model is told not to write ids in the first place.
		"Ticket #4821 for RH648396 pending":                "Ticket for pending",
		"Offer for the new joiner and onboarding of staff": "Offer for the new joiner and onboarding of staff",
		"Request to check the status of the offer":         "Request to check the status of the offer",
		"Approval from the vendor or the client":           "Approval from the vendor or the client",
	} {
		if got := genericDescription(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestFallbackDescriptionIsTheSubjectWithoutTheIdsAndPrefixes(t *testing.T) {
	for in, want := range map[string]string{
		"RE: Pending checks for RH648396":    "Pending checks",
		"Fwd: RE: Invoice INV-20931":         "Invoice",
		"RITM7894491 - RH654664 : RED Error": "RED Error",
		"RH648396":                           "",
		"Weekly sync notes":                  "Weekly sync notes",
	} {
		if got := fallbackDescription(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestGenericStepsKeepTheListButNotTheValues(t *testing.T) {
	in := "1. Extract the candidate details (id RH648396, stage) from the message.\n2. Check if checks were triggered for candidate RH648396.\n3. Email ops@x.in if it is ours.\n4. Draft a reply for my review."
	got := genericSteps(in)
	for _, leak := range []string{"RH648396", "ops@x.in"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q survived: %q", leak, got)
		}
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "1. ") || !strings.HasPrefix(lines[3], "4. ") {
		t.Fatalf("the list was damaged: %q", got)
	}
	if !strings.Contains(lines[3], "Draft a reply for my review") {
		t.Fatalf("the last step was lost: %q", lines[3])
	}
}

func draftRig(t *testing.T, aiOff bool) (*Server, http.Handler, string) {
	t.Helper()
	srv, h := newTestServer(t)
	tok := adminToken(t, srv)
	ctx := context.Background()
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{
		ID: "gmail-thread-d1", Title: "RE: Pending checks for RH648396", Sender: "Kavisha Jain <kavisha@hdfc.bank.in>",
		Summary: "Equal checks not triggered for RH648396", FullContent: "Hi team, Equal checks not triggered for RH648396. Please resolve.", ExternalID: "m1", SourceTime: time.Now(),
	}}, true)
	if aiOff {
		_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
		_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	}
	return srv, h, tok
}

type draftReply struct {
	Description, Instruction, By, Why string
}

func getDraft(t *testing.T, h http.Handler, tok string) draftReply {
	t.Helper()
	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-d1/routine/draft", tok, "{}")
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var out draftReply
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return out
}

func TestRoutineDraftIsGenericEvenWhenTheModelIsNot(t *testing.T) {
	_, h, tok := draftRig(t, false)
	var asked string
	routineDrafter = func(_ context.Context, m mailText, space, issue string) (string, string, error) {
		asked = m.state()
		// A model that ignored the instruction and copied the message.
		return "HDFC (Kavisha Jain): checks not triggered for RH648396, asks the team to resolve", "1. Extract the candidate details (RH648396).\n2. Check whether checks were triggered.\n3. Draft a reply for my review.", nil
	}
	t.Cleanup(func() { routineDrafter = draftRoutineWithModel })
	d := getDraft(t, h, tok)
	if d.By != "model" {
		t.Fatalf("by %q", d.By)
	}
	if !strings.Contains(asked, "RH648396") {
		t.Fatalf("the model was not shown the message: %q", asked)
	}
	for _, leak := range []string{"Kavisha", "RH648396"} {
		if strings.Contains(d.Description, leak) || strings.Contains(d.Instruction, leak) {
			t.Fatalf("%q reached the form: %+v", leak, d)
		}
	}
	if !strings.Contains(d.Instruction, "Draft a reply for my review") {
		t.Fatalf("steps: %q", d.Instruction)
	}
}

func TestRoutineDraftPromptAsksForTheRightThing(t *testing.T) {
	_, h, tok := draftRig(t, false)
	var prompt string
	// The real drafter's prompt, captured by stubbing the assistant it calls.
	old := runAssistant
	runAssistant = func(_ context.Context, _ string, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: `{"description":"HDFC: mentions Equal checks not triggered, or checks pending","instruction":"1. Extract the candidate details.\n2. Draft a reply for my review."}`}, nil
	}
	t.Cleanup(func() { runAssistant = old })
	d := getDraft(t, h, tok)
	for _, want := range []string{"KIND of message", "NOT contain any person's name", "joined by \"or\"", "numbered list", "draft a reply for my review", "never by value", "RH648396"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the model was not told %q", want)
		}
	}
	if d.Description != "HDFC: mentions Equal checks not triggered, or checks pending" || !strings.HasPrefix(d.Instruction, "1. Extract") {
		t.Fatalf("%+v", d)
	}
}

func TestRoutineDraftFallsBackHonestly(t *testing.T) {
	_, h, tok := draftRig(t, false)
	routineDrafter = func(context.Context, mailText, string, string) (string, string, error) {
		return "", "", errors.New("model down")
	}
	t.Cleanup(func() { routineDrafter = draftRoutineWithModel })
	d := getDraft(t, h, tok)
	if d.By != "you" || d.Why == "" || d.Instruction != defaultRoutineSteps {
		t.Fatalf("%+v", d)
	}
	if strings.Contains(d.Description, "RH648396") {
		t.Fatalf("the fallback carried an id: %q", d.Description)
	}
	// A model that returns only ids and names gives the fallback too, not an empty box.
	routineDrafter = func(context.Context, mailText, string, string) (string, string, error) {
		return "RH648396", "RH648396", nil
	}
	if d := getDraft(t, h, tok); d.By != "you" || d.Description == "" || d.Instruction == "" {
		t.Fatalf("empty after scrubbing: %+v", d)
	}
}

func TestRoutineDraftNeverAsksAModelForAnAccountWithAIOff(t *testing.T) {
	_, h, tok := draftRig(t, true)
	called := false
	routineDrafter = func(context.Context, mailText, string, string) (string, string, error) {
		called = true
		return "x", "y", nil
	}
	t.Cleanup(func() { routineDrafter = draftRoutineWithModel })
	d := getDraft(t, h, tok)
	if called {
		t.Fatal("the message was sent to a model although AI is off for the account")
	}
	if d.By != "you" || d.Why == "" || d.Instruction != defaultRoutineSteps {
		t.Fatalf("%+v", d)
	}
}

func TestRoutineDraftForAMessageThatIsNotThere(t *testing.T) {
	_, h, tok := draftRig(t, false)
	if res := do(h, "POST", "/api/v1/inbox/items/nope/routine/draft", tok, "{}"); res.Code != http.StatusNotFound {
		t.Fatalf("%d", res.Code)
	}
}
