package api

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAskedQuestionRecognisesWhatAnAgentAsks(t *testing.T) {
	yes := map[string]string{
		"plain question":    "I checked the logs and found two causes.\n\nWhich one should I fix first?",
		"markdown question": "Done with the read-only pass.\n\n**Should I deactivate the IAM user now?**",
		"phrase no mark":    "The migration is ready.\n\nLet me know if you want me to run it.",
		"options":           "There are three ways to do this:\n\n1. Deactivate the user\n2. Delete the user\n3. Only remove the keys\n\nWhich do you prefer?",
	}
	for name, text := range yes {
		if _, _, ok := askedQuestion(text); !ok {
			t.Errorf("%s: not recognised as a question: %q", name, text)
		}
	}
	no := map[string]string{
		"statement":       "All 42 tests pass and the branch is pushed.",
		"plan not ask":    "Here is the plan:\n\n1. Read the logs\n2. Fix the bug\n3. Add a test",
		"empty":           "   ",
		"question buried": "Why does this fail? Because the key expired.\n\nI rotated it and the build is green.\n\nNothing else to do here.",
	}
	for name, text := range no {
		if _, _, ok := askedQuestion(text); ok {
			t.Errorf("%s: wrongly taken as a question: %q", name, text)
		}
	}
}

func TestAskedQuestionOffersTheOptionsItWasGiven(t *testing.T) {
	_, opts, ok := askedQuestion("Three ways:\n\n1. Deactivate\n2. Delete\n3. Remove keys only\n\nWhich do you prefer?")
	if !ok || strings.Join(opts, ",") != "1,2,3" {
		t.Fatalf("%v %v", opts, ok)
	}
	// One numbered line is not a choice.
	if _, opts, _ := askedQuestion("Step 1. Read the file.\n\nShould I continue?"); len(opts) != 0 {
		t.Fatalf("one option offered: %v", opts)
	}
	// Letters work too.
	_, opts, _ = askedQuestion("Pick one:\n\nA) Keep it\nB) Drop it\n\nWhich?")
	if strings.Join(opts, ",") != "A,B" {
		t.Fatalf("%v", opts)
	}
}

func TestAskedQuestionOnlyReadsTheEndOfALongMessage(t *testing.T) {
	long := strings.Repeat("Did the build pass? It did.\n\n", 400) + "Everything is finished."
	if _, _, ok := askedQuestion(long); ok {
		t.Fatal("a question far up a long message was shown")
	}
}

func TestPetAskBookKeepsNewestFirstAndForgets(t *testing.T) {
	var b petAskBook
	b.put(petAsk{SessionID: "a", Question: "q1", At: time.Now().Add(-time.Minute)})
	b.put(petAsk{SessionID: "b", Question: "q2", At: time.Now()})
	b.put(petAsk{SessionID: "a", Question: "q1 again", At: time.Now().Add(-time.Second)})
	got := b.list()
	if len(got) != 2 || got[0].SessionID != "b" || got[1].Question != "q1 again" {
		t.Fatalf("%+v", got)
	}
	b.drop("b")
	if got := b.list(); len(got) != 1 || got[0].SessionID != "a" {
		t.Fatalf("%+v", got)
	}
}

func TestPetAsksRouteListsOnlyVisibleSessionsAndDismisses(t *testing.T) {
	srv, h := mcpTestServer(t)
	srv.petAsks.put(petAsk{SessionID: "not-a-session", Question: "q", At: time.Now()})
	res := do(h, "GET", "/api/v1/pet/asks", "", "")
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "not-a-session") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if res := do(h, "DELETE", "/api/v1/pet/asks/not-a-session", "", ""); res.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", res.Code)
	}
	if len(srv.petAsks.list()) != 0 {
		t.Fatal("not dismissed")
	}
}

// Only the last two paragraphs count: a question higher up was answered by what came after it.
// Short enough that the 6000-character cut plays no part, so this is the paragraph rule alone.
func TestAskedQuestionIgnoresAQuestionAboveTheLastTwoParagraphs(t *testing.T) {
	text := "Which one should I fix first?\n\nI fixed the login one.\n\nThen the signup one.\n\nBoth are done and tested."
	if _, _, ok := askedQuestion(text); ok {
		t.Fatal("a question three paragraphs up was shown")
	}
	// The same question as the second to last paragraph still counts.
	if _, _, ok := askedQuestion("I fixed the login one.\n\nWhich one should I fix first?\n\nI will wait."); !ok {
		t.Fatal("a question in the last two paragraphs was missed")
	}
}

// Options come with the question, and only a real choice (two or more) is offered as buttons.
func TestAskedQuestionOffersNoOptionsForASingleNumberedLine(t *testing.T) {
	_, opts, ok := askedQuestion("1. Read the file\n\nShould I continue?")
	if !ok || len(opts) != 0 {
		t.Fatalf("one numbered line gave options %v (ok=%v)", opts, ok)
	}
}

// The card shows one paragraph of lead-in above what decided it, so options make sense.
func TestAskedQuestionShowsTheLeadInToTheOptions(t *testing.T) {
	q, opts, ok := askedQuestion("There are two ways to proceed:\n\n1. Deactivate the user\n2. Delete the user\n\nWhich do you prefer?")
	if !ok || !strings.HasPrefix(q, "There are two ways to proceed:") || len(opts) != 2 {
		t.Fatalf("%q %v %v", q, opts, ok)
	}
}

// A long message is cut from the start: the question at the end must survive, and the cut is marked.
func TestAskedQuestionKeepsTheEndOfALongMessage(t *testing.T) {
	long := strings.Repeat("I looked into the user and the keys and the roles in detail. ", 40) + "\n\nShould I deactivate the IAM user now?"
	q, _, ok := askedQuestion(long)
	if !ok || !strings.HasSuffix(q, "Should I deactivate the IAM user now?") || !strings.HasPrefix(q, "…") || len(q) > askShownMax+10 {
		t.Fatalf("ok=%v len=%d start=%q end=%q", ok, len(q), q[:min(20, len(q))], q[max(0, len(q)-50):])
	}
	// A short one is shown whole, with no mark.
	if q, _, _ := askedQuestion("Which one?"); q != "Which one?" {
		t.Fatalf("%q", q)
	}
}

func TestKeepEndNeverSplitsACharacter(t *testing.T) {
	s := strings.Repeat("é", 700) + " end?"
	got := keepEnd(s, 101)
	if !strings.HasSuffix(got, "end?") || strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("%q", got)
	}
}
