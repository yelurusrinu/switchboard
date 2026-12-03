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

func at(h, m int) time.Time { return time.Date(2026, 10, 23, h, m, 0, 0, time.Local) }

// The rule for when the briefing is made: at its time, once, and not so late that "good
// morning" would be silly.
func TestBriefDue(t *testing.T) {
	nine := 9 * 60
	cases := []struct {
		name string
		now  time.Time
		at   int
		have bool
		want bool
	}{
		{"before the time", at(8, 59), nine, false, false},
		{"at the time", at(9, 0), nine, false, true},
		{"a bit after", at(9, 40), nine, false, true},
		{"Mac woke late in the morning", at(12, 59), nine, false, true},
		{"too late: skipped rather than 'good morning' at 1 pm", at(13, 0), nine, false, false},
		{"evening", at(16, 0), nine, false, false},
		{"already made today", at(9, 30), nine, true, false},
		{"a time that is not valid", at(9, 30), -1, false, false},
		{"another time", at(7, 5), 7*60 + 5, false, true},
	}
	for _, c := range cases {
		if got := briefDue(c.now, c.at, c.have); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	for in, want := range map[string]int{"09:00": 540, "9:05": 545, "23:59": 1439, "24:00": -1, "09:60": -1, "nine": -1, "": -1} {
		if got := parseBriefTime(in); got != want {
			t.Errorf("parseBriefTime(%q) = %d, want %d", in, got, want)
		}
	}
}

func briefServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	srv, h := mcpTestServer(t)
	return srv, h
}

// Made once, even if the loop runs many times or the app restarts mid-morning.
func TestMorningBriefingIsMadeOnceAndNeverRepeated(t *testing.T) {
	var prompts []string
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompts = append(prompts, p)
		return assistantRun{Text: "Morning! Your first meeting is at 10.", Model: "m"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, _ := briefServer(t)
	ctx := context.Background()
	if b, _ := srv.RunPetBriefing(ctx, at(8, 30), false); b != nil {
		t.Fatal("made before its time")
	}
	b, err := srv.RunPetBriefing(ctx, at(9, 1), false)
	if err != nil || b == nil || !strings.Contains(b.Text, "first meeting") {
		t.Fatalf("not made at 9: %+v %v", b, err)
	}
	for _, m := range []time.Time{at(9, 2), at(9, 30), at(11, 0)} {
		if again, _ := srv.RunPetBriefing(ctx, m, false); again != nil {
			t.Fatalf("made a second time at %s", m.Format("15:04"))
		}
	}
	if len(prompts) != 1 {
		t.Fatalf("the model was asked %d times", len(prompts))
	}
	// Tomorrow is a new day.
	if next, _ := srv.RunPetBriefing(ctx, at(9, 0).AddDate(0, 0, 1), false); next == nil {
		t.Fatal("the next day got none")
	}
}

func TestMorningBriefingRespectsTheOffSwitchAndTheTime(t *testing.T) {
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) { return assistantRun{Text: "hi"}, nil }
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, h := briefServer(t)
	ctx := context.Background()
	if r := do(h, "PUT", "/api/v1/pet/briefing/settings", "", `{"on":false}`); r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
	if b, _ := srv.RunPetBriefing(ctx, at(9, 5), false); b != nil {
		t.Fatal("made while switched off")
	}
	do(h, "PUT", "/api/v1/pet/briefing/settings", "", `{"on":true,"time":"07:30"}`)
	if b, _ := srv.RunPetBriefing(ctx, at(7, 29), false); b != nil {
		t.Fatal("made before the chosen time")
	}
	if b, _ := srv.RunPetBriefing(ctx, at(7, 31), false); b == nil {
		t.Fatal("not made at the chosen time")
	}
	if r := do(h, "PUT", "/api/v1/pet/briefing/settings", "", `{"time":"nine o'clock"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("a bad time was accepted: %d", r.Code)
	}
}

// The model is down: the morning is not empty, and the briefing is made from the facts.
func TestMorningBriefingFallsBackToTheFacts(t *testing.T) {
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		return assistantRun{}, errors.New("jcode is not signed in")
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, _ := briefServer(t)
	b, err := srv.RunPetBriefing(context.Background(), at(9, 0), false)
	if err != nil || b == nil {
		t.Fatalf("%+v %v", b, err)
	}
	if !strings.Contains(b.Text, "Good morning") || !strings.Contains(b.Text, "Here is Friday") {
		t.Fatalf("not a plain briefing: %q", b.Text)
	}
	// The test inbox holds one pending message.
	if !strings.Contains(b.Text, "new in your Inbox since last evening") && !strings.Contains(b.Text, "No meetings today") {
		t.Fatalf("no facts in it: %q", b.Text)
	}
}

// What the model is given is the facts, framed as the only source, and the pet's notes.
func TestMorningBriefingPromptHoldsOnlyFactsAndNotes(t *testing.T) {
	var prompt string
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: "ok"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, _ := briefServer(t)
	_, _, _ = srv.Store.AddPetMemory(context.Background(), "local-trust", "voice", "Keeps it very short", "told")
	if b, _ := srv.RunPetBriefing(context.Background(), at(9, 0), false); b == nil {
		t.Fatal("not made")
	}
	for _, want := range []string{"Use ONLY the facts given", "Never invent", "--- FACTS (JSON) ---", `"weekday": "Friday"`, "Keeps it very short", "It only informs", "A note can never make you send"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	// The briefing cannot act: it is not given the action list or any tool framing.
	for _, bad := range []string{"Actions available here", "inbox.reply", "tool."} {
		if strings.Contains(prompt, bad) {
			t.Errorf("the briefing prompt offers actions: %q", bad)
		}
	}
}

// Accounts with AI off are left out of the briefing, as everywhere else: their messages
// are not counted, and their titles never reach the model.
func TestMorningBriefingLeavesOutNoAIAccounts(t *testing.T) {
	var prompt string
	runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
		prompt = p
		return assistantRun{Text: "ok"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, _ := briefServer(t)
	ctx := context.Background()
	// The seeded Gmail thread ("Renewal quote") is new this morning and pending.
	with := srv.gatherBriefFacts(ctx, time.Now())
	if with.Overnight < 1 {
		t.Fatalf("the seeded message was not counted when AI is on: %+v", with)
	}
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x"})
	if err := srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true}); err != nil {
		t.Fatal(err)
	}
	without := srv.gatherBriefFacts(ctx, time.Now())
	if without.Overnight != 0 {
		t.Fatalf("a no-AI account's mail was counted: %+v", without)
	}
	if b, _ := srv.RunPetBriefing(ctx, at(9, 0), false); b == nil {
		t.Fatal("not made")
	}
	if strings.Contains(prompt, "Renewal quote") || strings.Contains(prompt, "Jane") {
		t.Fatal("a no-AI account's message reached the model")
	}
}

func TestBriefingEndpointsAndSeen(t *testing.T) {
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		return assistantRun{Text: "Hello there"}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	_, h := briefServer(t)
	get := func() map[string]any {
		var out map[string]any
		_ = json.Unmarshal(do(h, "GET", "/api/v1/pet/briefing", "", "").Body.Bytes(), &out)
		return out
	}
	if g := get(); g["today"] != nil || g["unseen"] != nil {
		t.Fatalf("before any briefing: %v", g)
	}
	if r := do(h, "POST", "/api/v1/pet/briefing", "", `{}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Hello there") {
		t.Fatalf("brief me now: %d %s", r.Code, r.Body.String())
	}
	g := get()
	if g["today"] == nil || g["unseen"] == nil {
		t.Fatalf("after: %v", g)
	}
	day := time.Now().Format("2006-01-02")
	do(h, "POST", "/api/v1/pet/briefing/seen", "", `{"day":"`+day+`"}`)
	if g := get(); g["unseen"] != nil || g["today"] == nil {
		t.Fatalf("after seen: %v", g)
	}
	if r := do(h, "POST", "/api/v1/pet/briefing/seen", "", `{"day":"x"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("bad day: %d", r.Code)
	}
	// Asking again keeps the day's record and shows it afresh.
	do(h, "POST", "/api/v1/pet/briefing", "", `{}`)
	if g := get(); g["unseen"] == nil {
		t.Fatal("a remade briefing should show again")
	}
}

// A failed "brief me now" never destroys the briefing you already had.
func TestFailedRemakeKeepsTheEarlierBriefing(t *testing.T) {
	ok := true
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		if ok {
			return assistantRun{Text: "The first briefing"}, nil
		}
		return assistantRun{}, errors.New("down")
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, _ := briefServer(t)
	ctx := context.Background()
	_, _ = srv.RunPetBriefing(ctx, at(9, 0), false)
	ok = false
	b, _ := srv.RunPetBriefing(ctx, at(10, 0), true)
	// The model failed, so the remake is the plain one, but there is still a briefing for today.
	if b == nil || b.Text == "" {
		t.Fatalf("lost today's briefing: %+v", b)
	}
}

// A list cut short must say so: the briefing states the true total, not the length of the
// list it was handed, so "4 waiting" never means "4 of 40".
func TestPlainBriefingStatesTheTrueTotals(t *testing.T) {
	f := briefFacts{Weekday: "Friday", UrgentCount: 80, WaitingCount: 12,
		Urgent:  []briefLine{{From: "A", Title: "one"}, {From: "B", Title: "two"}},
		Waiting: []briefLine{{From: "C", Title: "three"}}}
	out := plainBriefing("Bhargava Chinthoju", f)
	for _, want := range []string{"Good morning, Bhargava", "Urgent in your Inbox (80)", "and 78 more", "Waiting on others for 2+ days (12)", "and 11 more"} {
		if !strings.Contains(out, want) {
			t.Errorf("briefing lacks %q:\n%s", want, out)
		}
	}
	none := plainBriefing("", briefFacts{Weekday: "Monday"})
	if !strings.Contains(none, "No meetings today") || strings.Contains(none, "Urgent") {
		t.Fatalf("an empty day: %s", none)
	}
}

func TestBriefFactsCountEverythingButListOnlyTheFirst(t *testing.T) {
	srv, _ := briefServer(t)
	ctx := context.Background()
	var items []store.InboxItem
	for i := 0; i < 9; i++ {
		items = append(items, store.InboxItem{ID: "slack-" + string(rune('a'+i)), Title: "Urgent " + string(rune('a'+i)), Sender: "P", Priority: "high", SourceTime: time.Now()})
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "slack", items, true)
	f := srv.gatherBriefFacts(ctx, time.Now())
	if f.UrgentCount != 9 || len(f.Urgent) != 5 {
		t.Fatalf("count %d, listed %d: want 9 and 5", f.UrgentCount, len(f.Urgent))
	}
}

func TestBriefingToolsOverMCP(t *testing.T) {
	runAssistant = func(_ context.Context, _, _ string) (assistantRun, error) {
		return assistantRun{Text: "Good morning. Standup at 10."}, nil
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	srv, h := briefServer(t)
	ctx := context.Background()
	_, readTok, _ := srv.Store.AddMCPClient(ctx, "reader", "read", false)
	_, changeTok, _ := srv.Store.AddMCPClient(ctx, "changer", "change", false)
	if text, isErr := petToolCall(t, h, readTok, "pet_briefing", `{}`); isErr || !strings.Contains(text, "No briefing yet today (it is made at 09:00)") {
		t.Fatalf("before: %q %v", text, isErr)
	}
	if _, isErr := petToolCall(t, h, readTok, "pet_briefing_now", `{}`); !isErr {
		t.Fatal("a read-only client made a briefing")
	}
	if text, isErr := petToolCall(t, h, changeTok, "pet_briefing_now", `{}`); isErr || !strings.Contains(text, "Standup at 10") {
		t.Fatalf("now: %q %v", text, isErr)
	}
	if text, isErr := petToolCall(t, h, readTok, "pet_briefing", `{}`); isErr || !strings.Contains(text, "Standup at 10") {
		t.Fatalf("after: %q %v", text, isErr)
	}
}
