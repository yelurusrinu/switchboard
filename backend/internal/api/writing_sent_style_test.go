package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestOwnWordsCutsTheQuotedTrail(t *testing.T) {
	got := ownWords("Thanks Asha, will do by Friday.\n\nOn Mon, 12 Oct 2026 at 10:00, Asha <asha@x.in> wrote:\n> please send the report\n> secret figure 42", 500)
	if got != "Thanks Asha, will do by Friday." {
		t.Fatalf("%q", got)
	}
	if strings.Contains(ownWords("Fine.\n\n-----Original Message-----\nFrom: x\nconfidential", 500), "confidential") {
		t.Fatal("an Outlook-style trail was kept")
	}
	if got := ownWords(strings.Repeat("word ", 400), 100); len(got) > 110 {
		t.Fatalf("not cut: %d", len(got))
	}
}

// What the model is given is only the person's own words, not the people they wrote to; an excluded
// recipient's mail is left out; the call proposes rules and saves none until the person accepts.
func TestStyleFromSentProposesAndSavesNothing(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.SetPreference(ctx, writingExcludePref, `["private@x.in"]`)
	var msgs []sentMessage
	for i := 0; i < 8; i++ {
		msgs = append(msgs, sentMessage{ID: fmt.Sprint(i), To: "a@x.in", Text: fmt.Sprintf("Hi A, short answer number %d, thanks.\n\nOn Mon, Asha <asha@x.in> wrote:\n> QUOTED-SECRET", i)})
	}
	msgs = append(msgs, sentMessage{ID: "p", To: "private@x.in", Text: "This is a private message for the excluded person."})
	src := func(context.Context, string) ([]sentMessage, string, error) { return msgs, "", nil }

	var prompt string
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: `{"rules":["Keep replies to one short line","Keep replies to one short line","Sign off with Thanks"]}`}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })

	samples, read, err := srv.sampleOwnWords(ctx, src, styleSampleMax)
	if err != nil || read != 9 || len(samples) != 8 {
		t.Fatalf("samples: %d read %d err %v", len(samples), read, err)
	}
	rules, err := srv.proposeStyle(ctx, samples)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prompt, "QUOTED-SECRET") || strings.Contains(prompt, "private message") || strings.Contains(prompt, "asha@x.in") {
		t.Fatalf("the model saw something it must not:\n%s", prompt)
	}
	if !strings.Contains(prompt, "short answer number 3") {
		t.Fatal("the person's own words did not reach the model")
	}
	// Duplicates from the model are folded, and nothing is saved by proposing.
	if len(rules) != 2 {
		t.Fatalf("%+v", rules)
	}
	if kept := srv.styleRules(ctx); len(kept) != 0 {
		t.Fatalf("proposing saved rules: %+v", kept)
	}
	// A rule already kept is not proposed again.
	_, _, _ = srv.addStyleRules(ctx, []styleRule{{Text: "Sign off with Thanks"}})
	again, _ := srv.proposeStyle(ctx, samples)
	for _, r := range again {
		if r.Text == "Sign off with Thanks" {
			t.Fatal("proposed a rule that is already kept")
		}
	}
	b, _ := json.Marshal(again)
	_ = b
}

// Too little to learn from: no model call, no rules.
func TestStyleFromSentWithTooFewMessagesAsksNothing(t *testing.T) {
	srv, _ := mcpTestServer(t)
	called := false
	runAssistant = func(context.Context, string, string) (assistantRun, error) {
		called = true
		return assistantRun{}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	src := func(context.Context, string) ([]sentMessage, string, error) {
		return []sentMessage{{ID: "1", To: "a@x.in", Text: "Hi A, a message with enough words in it."}}, "", nil
	}
	samples, _, _ := srv.sampleOwnWords(context.Background(), src, styleSampleMax)
	if len(samples) >= 5 || called {
		t.Fatalf("samples %d called %v", len(samples), called)
	}
}
