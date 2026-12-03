package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func descRoutine(id, desc string, o func(*store.Routine)) store.Routine {
	r := routine(func(r *store.Routine) { r.ID, r.Space, r.Issue, r.Description, r.Name = id, "", "", desc, id })
	if o != nil {
		o(&r)
	}
	return r
}

// Group and description are filters, both optional: a mail has to pass each one that is set.
func TestRoutineCandidateFilters(t *testing.T) {
	m := mail("a", nil) // HDFC > Onboarding follow-ups, after the routine, waiting, AI allowed
	cases := []struct {
		name string
		r    store.Routine
		m    routineMail
		want bool
	}{
		{"group only, in the group", routine(nil), m, true},
		{"group only, other group", routine(nil), mail("b", func(x *routineMail) { x.Space = "WeWork" }), false},
		{"description only: any group is a candidate (the words decide later)", descRoutine("d", "kit problems", nil), m, true},
		{"description only, mail not filed anywhere yet", descRoutine("d", "kit problems", nil), mail("c", func(x *routineMail) { x.Space, x.Issue = "", "" }), true},
		{"group AND description: group must match", descRoutine("g", "kit problems", func(r *store.Routine) { r.Space = "HDFC" }), mail("e", func(x *routineMail) { x.Space = "WeWork" }), false},
		{"group AND description: group matches", descRoutine("g", "kit problems", func(r *store.Routine) { r.Space = "HDFC" }), m, true},
		{"paused", descRoutine("p", "x", func(r *store.Routine) { r.Enabled = false }), m, false},
		{"older than the routine", descRoutine("o", "x", nil), mail("f", func(x *routineMail) { x.Created = made.Add(-time.Hour) }), false},
		{"AI off", descRoutine("n", "x", nil), mail("g2", func(x *routineMail) { x.AIAllowed = false }), false},
		{"already handled", descRoutine("h", "x", nil), mail("h2", func(x *routineMail) { x.Pending = false }), false},
	}
	for _, c := range cases {
		if got := routineCandidate(c.r, c.m); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A routine needs a group or a description (or both), an agent and an instruction.
func TestSaveRoutineNeedsAGroupOrADescription(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	base := store.Routine{AgentSession: "s1", AgentTitle: "A", Instruction: "draft", Enabled: true}
	if _, err := srv.Store.SaveRoutine(ctx, base); err == nil {
		t.Fatal("saved a routine with neither a group nor a description")
	}
	d := base
	d.Description = "a candidate cannot submit the pre-offer kit"
	got, err := srv.Store.SaveRoutine(ctx, d)
	if err != nil || got.Name == "" || got.Space != "" {
		t.Fatalf("description only: %+v %v", got, err)
	}
	g := base
	g.Space, g.Issue, g.Description = "HDFC", "Onboarding", "kit problems"
	both, err := srv.Store.SaveRoutine(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := srv.Store.Routines(ctx)
	byID := map[string]store.Routine{}
	for _, r := range list {
		byID[r.ID] = r
	}
	if byID[got.ID].Description != d.Description || byID[both.ID].Description != "kit problems" || byID[both.ID].Space != "HDFC" {
		t.Fatalf("not read back: %+v", byID)
	}
}

// The decision for a mail is made ONCE: the matcher is not asked again for the same mail.
func TestDecisionIsKeptSoTheModelIsAskedOnce(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	routineMatcher = func(_ context.Context, _ mailText, c []store.Routine) (string, string, error) {
		asked.Add(1)
		return c[0].ID, "fits", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel })
	rs := []store.Routine{descRoutine("a", "kit problems", nil), descRoutine("b", "invoices", nil)}
	it := &store.InboxItem{ID: "m1", Title: "Kit", Sender: "x", FullContent: "cannot submit"}
	d, ok := srv.decideMail(ctx, mail("m1", nil), rs, it)
	if !ok || d.RoutineID != "a" {
		t.Fatalf("%+v %v", d, ok)
	}
	got, found := srv.Store.RoutineMatchFor(ctx, "m1")
	if !found || got.RoutineID != "a" || got.Reason != "fits" {
		t.Fatalf("not kept: %+v", got)
	}
	// A second decision cannot overwrite the first.
	_ = srv.Store.PutRoutineMatch(ctx, store.RoutineMatch{ItemID: "m1", RoutineID: "b"})
	if again, _ := srv.Store.RoutineMatchFor(ctx, "m1"); again.RoutineID != "a" {
		t.Fatal("a later decision overwrote the first")
	}
}

// No model is asked when nothing could match, or when one group-only routine is the only candidate. A failed
// matcher keeps nothing, so the mail is asked again next time.
func TestNoModelCallWhenTheAnswerIsKnown(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	var asked atomic.Int32
	routineMatcher = func(context.Context, mailText, []store.Routine) (string, string, error) {
		asked.Add(1)
		return "", "none", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel })
	it := &store.InboxItem{ID: "m1", Title: "Kit"}
	// One group-only routine: taken without asking.
	if d, ok := srv.decideMail(ctx, mail("m1", nil), []store.Routine{routine(nil)}, it); !ok || d.RoutineID != "r1" || d.Matcher != "group" {
		t.Fatalf("%+v %v", d, ok)
	}
	// Nothing could take it: no decision, no call.
	if _, ok := srv.decideMail(ctx, mail("m2", func(x *routineMail) { x.Space = "WeWork" }), []store.Routine{routine(nil)}, &store.InboxItem{ID: "m2"}); ok {
		t.Fatal("decided a mail no routine could take")
	}
	if asked.Load() != 0 {
		t.Fatalf("the model was asked %d times for known answers", asked.Load())
	}
	// A failing matcher keeps nothing.
	routineMatcher = func(context.Context, mailText, []store.Routine) (string, string, error) {
		return "", "", errors.New("down")
	}
	if _, ok := srv.decideMail(ctx, mail("m3", nil), []store.Routine{descRoutine("a", "x", nil)}, &store.InboxItem{ID: "m3"}); ok {
		t.Fatal("kept a decision the matcher never made")
	}
	if _, found := srv.Store.RoutineMatchFor(ctx, "m3"); found {
		t.Fatal("a failed match was stored")
	}
}

// Jev: one request carrying only the sender, subject and a short excerpt, a choice among the routines plus none;
// the answer is ONE routine or none, and low confidence is none.
func TestJevMatchesOneRoutineOrNone(t *testing.T) {
	var sent map[string]any
	choice, conf := "r2", 0.95
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": map[string]any{"routine": map[string]any{"choice": choice, "confidence": conf}}})
	}))
	defer fake.Close()
	old := jevAPI
	jevAPI = fake.URL
	t.Cleanup(func() { jevAPI = old })
	cands := []store.Routine{descRoutine("A", "kit problems", nil), descRoutine("B", "invoices", nil)}
	long := strings.Repeat("word ", 1000)
	id, why, err := matchWithJev(context.Background(), "k", mailText{Sender: "HDFC", Subject: "Invoice", Body: long + "SECRET-TAIL"}, cands)
	if err != nil || id != "B" || !strings.Contains(why, "Jev") {
		t.Fatalf("%q %q %v", id, why, err)
	}
	state, _ := sent["state"].(string)
	if strings.Contains(state, "SECRET-TAIL") || len(state) > routineMatchExcerpt+200 || !strings.Contains(state, "From: HDFC") {
		t.Fatalf("what Jev was shown: %d chars", len(state))
	}
	crit := sent["questions"].(map[string]any)["routine"].(map[string]any)["criteria"].(map[string]any)
	if crit["none"] == nil || crit["r1"] != "kit problems" || crit["r2"] != "invoices" || len(crit) != 3 {
		t.Fatalf("criteria: %v", crit)
	}
	for _, c := range []struct {
		choice string
		conf   float64
	}{{"none", 1}, {"r1", 0.3}, {"r9", 1}} {
		choice, conf = c.choice, c.conf
		if id, _, err := matchWithJev(context.Background(), "k", mailText{}, cands); err != nil || id != "" {
			t.Errorf("%v should be none: %q %v", c, id, err)
		}
	}
	if _, _, err := matchWithJev(context.Background(), "bad", mailText{}, cands); err == nil {
		t.Error("a refused key was not an error")
	}
}

// Claude fallback: one id or none; an id that is not a candidate is none.
func TestClaudeMatchIsOneOfTheCandidatesOrNone(t *testing.T) {
	cands := []store.Routine{descRoutine("a", "kit", nil), descRoutine("b", "invoices", nil)}
	var prompt string
	say := func(text string) {
		runAssistant = func(_ context.Context, _, p string) (assistantRun, error) {
			prompt = p
			return assistantRun{Text: text}, nil
		}
	}
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	say(`{"routine":"b","reason":"an invoice"}`)
	if id, _, err := matchWithClaude(context.Background(), mailText{Subject: "Invoice"}, cands); err != nil || id != "b" {
		t.Fatalf("%q %v", id, err)
	}
	if !strings.Contains(prompt, "at most ONE routine") || !strings.Contains(prompt, "a: kit") {
		t.Fatalf("prompt: %s", prompt)
	}
	for _, bad := range []string{`{"routine":"none","reason":"x"}`, `{"routine":"zzz"}`, `nonsense`} {
		say(bad)
		if id, _, _ := matchWithClaude(context.Background(), mailText{}, cands); id != "" {
			t.Errorf("%s gave %q", bad, id)
		}
	}
}

// End to end: two description routines, three new mails. Each goes to one routine or none, the agents get only
// theirs, and a second sweep neither re-asks nor re-hands.
func TestSweepRoutesEachMailToOneRoutineOrNone(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	var asked atomic.Int32
	routineMatcher = func(_ context.Context, m mailText, c []store.Routine) (string, string, error) {
		asked.Add(1)
		for _, r := range c {
			if strings.Contains(m.Subject, "Kit") && strings.Contains(r.Description, "kit") {
				return r.ID, "kit", nil
			}
			if strings.Contains(m.Subject, "Invoice") && strings.Contains(r.Description, "invoice") {
				return r.ID, "invoice", nil
			}
		}
		return "", "none", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel })
	kit, err := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft the kit reply", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "an invoice reminder", AgentSession: "sess-inv", AgentTitle: "Inv", Instruction: "draft the payment reply", Enabled: true})
	g.fileTitled(t, "gmail-thread-T1", "Kit stuck", "")
	g.fileTitled(t, "gmail-thread-T2", "Invoice 88 overdue", "")
	g.fileTitled(t, "gmail-thread-T3", "Lunch on Friday?", "")

	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	handed := append([]string(nil), g.handed...)
	g.mu.Unlock()
	if len(handed) != 2 {
		t.Fatalf("hand-overs: %v", handed)
	}
	for _, h := range handed {
		switch {
		case strings.HasPrefix(h, "sess-kit|"):
			if !strings.Contains(h, "gmail-thread-T1") || strings.Contains(h, "gmail-thread-T2") || strings.Contains(h, "T3") {
				t.Errorf("kit agent got the wrong mail: %s", h)
			}
		case strings.HasPrefix(h, "sess-inv|"):
			if !strings.Contains(h, "gmail-thread-T2") || strings.Contains(h, "T1") {
				t.Errorf("invoice agent got the wrong mail: %s", h)
			}
		default:
			t.Errorf("unknown agent: %s", h)
		}
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T3"); m.RoutineID != "" {
		t.Error("the lunch mail was given a routine")
	}
	if _, found := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T3"); !found {
		t.Error("'none' was not kept, so it would be asked again")
	}
	first := asked.Load()
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	n := len(g.handed)
	g.mu.Unlock()
	if asked.Load() != first || n != 2 {
		t.Fatalf("second sweep asked %d more and handed %d total", asked.Load()-first, n)
	}
	_, _ = kit, inv
}

// fileTitled puts a mail waiting on you, arriving after the routines, with a subject, not filed in any group.
func (g *routineRig) fileTitled(t *testing.T, id, title, space string) {
	t.Helper()
	ctx := context.Background()
	time.Sleep(3 * time.Millisecond)
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: id, Title: title, Sender: "Mamta", ExternalID: "m-" + id, SourceTime: time.Now(), FullContent: "--- d ---\nFrom: Mamta <m@hdfc.bank.in>\nTo: me@x.in\n\n" + title}}, false)
	if space != "" {
		_ = g.srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: space})
	}
}

// The list a person sees carries the decision: the routine's name, or that none matched; nothing for a mail
// no decision was made for.
func TestItemsCarryTheirRoutineDecision(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	r, _ := srv.Store.SaveRoutine(ctx, store.Routine{Name: "Kit follow-up", Description: "kit problems", AgentSession: "s", Instruction: "draft", Enabled: true})
	_ = srv.Store.PutRoutineMatch(ctx, store.RoutineMatch{ItemID: "a", RoutineID: r.ID, Reason: "Jev, confidence 1.00"})
	_ = srv.Store.PutRoutineMatch(ctx, store.RoutineMatch{ItemID: "b", Reason: "none (Jev: none, confidence 1.00)"})
	items := []*store.InboxItem{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	srv.inboxDecorate(ctx, items, inbox.Me{})
	if items[0].Routine == nil || items[0].Routine.Name != "Kit follow-up" || items[0].Routine.None {
		t.Errorf("a: %+v", items[0].Routine)
	}
	if items[1].Routine == nil || !items[1].Routine.None || items[1].Routine.Name != "" {
		t.Errorf("b: %+v", items[1].Routine)
	}
	if items[2].Routine != nil {
		t.Errorf("c has a decision it never got: %+v", items[2].Routine)
	}
}

// "Try" is a dry run: it names the routine that would take a mail (even one older than the routine), starts no
// agent, saves nothing and leaves the kept decision alone; AI-off accounts are refused.
func TestTryRoutineIsADryRun(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	var asked atomic.Int32
	routineMatcher = func(_ context.Context, m mailText, c []store.Routine) (string, string, error) {
		asked.Add(1)
		for _, r := range c {
			if strings.Contains(m.Subject, "Kit") && strings.Contains(r.Description, "kit") {
				return r.ID, "kit problem", nil
			}
		}
		return "", "none", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel })
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft", Enabled: true})
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "an invoice reminder", AgentSession: "sess-inv", AgentTitle: "Inv", Instruction: "draft", Enabled: true})
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "paused one about kits", AgentSession: "sess-x", Instruction: "draft", Enabled: false})
	// A mail from BEFORE the routines were made.
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "old1", Title: "Kit stuck", Sender: "M", ExternalID: "e1", SourceTime: made.Add(-48 * time.Hour), FullContent: "kit stuck"}}, false)
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "old2", Title: "Lunch?", Sender: "M", ExternalID: "e2", SourceTime: made.Add(-48 * time.Hour), FullContent: "lunch"}}, false)
	_ = g.srv.Store.PutRoutineMatch(ctx, store.RoutineMatch{ItemID: "old1", RoutineID: "", Reason: "kept earlier"})

	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)
	var got routineTry
	res := do(h, "POST", "/api/v1/inbox/items/old1/routine/try", tok, `{}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if got.Would == nil || got.Would.ID != kit.ID || len(got.Considered) != 2 || got.Matcher != "model" {
		t.Fatalf("would: %+v", got)
	}
	_ = json.Unmarshal(do(h, "POST", "/api/v1/inbox/items/old2/routine/try", tok, `{}`).Body.Bytes(), &got)
	if got.Would != nil {
		t.Fatalf("lunch mail would be taken: %+v", got.Would)
	}
	// Nothing started, nothing changed.
	g.mu.Lock()
	handed := len(g.handed)
	g.mu.Unlock()
	if handed != 0 {
		t.Fatalf("a dry run handed %d messages to agents", handed)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "old1"); m.Reason != "kept earlier" || m.RoutineID != "" {
		t.Fatalf("the kept decision changed: %+v", m)
	}
	if _, found := g.srv.Store.RoutineMatchFor(ctx, "old2"); found {
		t.Fatal("a dry run saved a decision")
	}
	// A real sweep still does not take the old mail.
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	handed = len(g.handed)
	g.mu.Unlock()
	if handed != 0 {
		t.Fatal("a sweep took mail older than the routines")
	}
	// AI off for the account: refused, and the matcher is not asked.
	before := asked.Load()
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	if res := do(h, "POST", "/api/v1/inbox/items/old1/routine/try", tok, `{}`); res.Code != http.StatusForbidden || asked.Load() != before {
		t.Fatalf("AI off: %d, asked %d more", res.Code, asked.Load()-before)
	}
	if res := do(h, "POST", "/api/v1/inbox/items/nope/routine/try", tok, `{}`); res.Code != http.StatusNotFound {
		t.Fatalf("missing mail: %d", res.Code)
	}
}

// "Wrong routine": the person's choice replaces the model's, can be none, and an unknown routine is refused. It
// starts no run, and a new mail that the person pointed at a routine is then taken by it (once).
func TestPersonChoosesTheRoutineForAMail(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	routineMatcher = func(context.Context, mailText, []store.Routine) (string, string, error) { return "", "none", nil }
	t.Cleanup(func() { routineMatcher = matchWithModel })
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft the kit reply", Enabled: true})
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "an invoice reminder", AgentSession: "sess-inv", AgentTitle: "Inv", Instruction: "draft", Enabled: true})
	g.fileTitled(t, "gmail-thread-T1", "Something odd", "")
	g.srv.sweepRoutines(ctx) // the model says none for it
	if m, ok := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); !ok || m.RoutineID != "" {
		t.Fatalf("setup: %+v %v", m, ok)
	}
	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)
	if res := do(h, "PUT", "/api/v1/inbox/items/gmail-thread-T1/routine", tok, `{"routineId":"gone"}`); res.Code != http.StatusBadRequest {
		t.Fatalf("unknown routine: %d", res.Code)
	}
	if res := do(h, "PUT", "/api/v1/inbox/items/nope/routine", tok, `{"routineId":"`+kit.ID+`"}`); res.Code != http.StatusNotFound {
		t.Fatalf("unknown mail: %d", res.Code)
	}
	if res := do(h, "PUT", "/api/v1/inbox/items/gmail-thread-T1/routine", tok, `{"routineId":"`+kit.ID+`"}`); res.Code != http.StatusOK {
		t.Fatalf("choose: %d %s", res.Code, res.Body.String())
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != kit.ID || m.Matcher != "person" {
		t.Fatalf("not replaced: %+v", m)
	}
	// The sweep now hands it to the routine the person chose, once, and never asks the model again.
	g.srv.sweepRoutines(ctx)
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	handed := append([]string(nil), g.handed...)
	g.mu.Unlock()
	if len(handed) != 1 || !strings.HasPrefix(handed[0], "sess-kit|") {
		t.Fatalf("hand-overs: %v", handed)
	}
	// And "none" can be chosen too: the person's word is the last.
	if res := do(h, "PUT", "/api/v1/inbox/items/gmail-thread-T1/routine", tok, `{"routineId":""}`); res.Code != http.StatusOK {
		t.Fatal(res.Code)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != "" || m.Matcher != "person" {
		t.Fatalf("none not kept: %+v", m)
	}
}

// A routine acts on ANY inbox item, not only mail: a Slack message and a GitHub notification are taken like an email,
// each with the brief that fits it (a draft for mail; for the rest the agent reports and posts nothing).
func TestRoutineActsOnAnyKindOfInboxItem(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	r, err := g.srv.Store.SaveRoutine(ctx, store.Routine{Space: "HDFC", AgentSession: "sess-any", AgentTitle: "Any", Instruction: "look into it", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	add := func(source, id, title string) {
		_, _, _ = g.srv.Store.UpsertInboxItems(ctx, source, []store.InboxItem{{ID: id, Title: title, Sender: "X", ExternalID: "e-" + id, SourceTime: time.Now(), FullContent: "the conversation of " + id}}, false)
		_ = g.srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: "HDFC"})
	}
	add("gmail", "gmail-thread-T1", "An email")
	add("slack", "slack-s1", "A Slack message")
	add("github", "github-g1", "A pull request")
	add("teams", "teams-t1", "A Teams message")
	// At most 2 agents work at once, so the four items are taken as each run finishes; finish them in turn.
	taken := map[string]bool{}
	for round := 0; round < 6 && len(taken) < 3; round++ {
		g.srv.sweepRoutines(ctx)
		if runID, ok := g.srv.routines.take("sess-any"); ok {
			g.srv.finishRoutineRunNow(ctx, runID)
		}
		g.mu.Lock()
		for _, h := range g.handed {
			for _, id := range []string{"gmail-thread-T1", "slack-s1", "github-g1", "teams-t1"} {
				if strings.Contains(h, id) {
					taken[id] = true
				}
			}
		}
		g.mu.Unlock()
	}
	g.mu.Lock()
	handed := append([]string(nil), g.handed...)
	g.mu.Unlock()
	if len(taken) < 2 {
		t.Fatalf("only %d kinds of item were taken: %v", len(taken), taken)
	}
	if !(taken["slack-s1"] || taken["github-g1"] || taken["teams-t1"]) {
		t.Fatalf("no non-mail item was taken: %v", taken)
	}
	for _, h := range handed {
		switch {
		case strings.Contains(h, "gmail-thread-T1"):
			if !strings.Contains(h, "inbox_reply_draft") || !strings.Contains(h, "this email") {
				t.Errorf("the email brief lost its draft instruction:\n%s", h)
			}
		case strings.Contains(h, "slack-s1"), strings.Contains(h, "github-g1"), strings.Contains(h, "teams-t1"):
			if strings.Contains(h, "inbox_reply_draft") {
				t.Errorf("a non-mail item was told to make an email draft:\n%s", h)
			}
			for _, want := range []string{"REPORT it", "Never send, post, comment, approve, merge, react or change anything", "slack_message", "teams_message"} {
				if !strings.Contains(h, want) {
					t.Errorf("the brief lacks %q:\n%s", want, h)
				}
			}
		}
	}
	_ = r
}

// A routine's brief says what the item is; for the kinds that cannot hold a draft it never mentions one.
func TestRoutineBriefByKindOfItem(t *testing.T) {
	r := routine(nil)
	for source, noun := range map[string]string{"slack": "Slack message", "teams": "Teams message", "github": "GitHub notification", "freshdesk": "support ticket", "gmail": "email", "outlook": "email"} {
		b := routineBriefFor(r, "id-1", "conv", source)
		if !strings.Contains(b, "handed you this "+noun) {
			t.Errorf("%s: %s", source, b)
		}
		draft := strings.Contains(b, "inbox_reply_draft")
		if draft != isMailSource(source) {
			t.Errorf("%s: draft instruction present=%v", source, draft)
		}
		if !strings.Contains(b, "Never send") {
			t.Errorf("%s: no never-send rule:\n%s", source, b)
		}
	}
}

// A run on a Slack/GitHub item ends as "reported" (the honest state: there is no draft to find), not as "no draft";
// a run on mail still checks for the draft.
func TestRunOnANonMailItemEndsAsReported(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	_, err := g.srv.Store.SaveRoutine(ctx, store.Routine{Space: "HDFC", AgentSession: "sess-any", AgentTitle: "Any", Instruction: "look", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "github", []store.InboxItem{{ID: "github-g1", Title: "A pull request", Sender: "X", ExternalID: "e1", SourceTime: time.Now(), FullContent: "pr"}}, false)
	_ = g.srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "github-g1", Space: "HDFC"})
	g.srv.sweepRoutines(ctx)
	runID, ok := g.srv.routines.take("sess-any")
	if !ok {
		t.Fatal("the engine is not waiting on the agent's turn")
	}
	g.srv.finishRoutineRunNow(ctx, runID)
	rs, _ := g.srv.Store.Routines(ctx)
	if len(rs) == 0 || rs[0].Last == nil || rs[0].Last.State != store.RunReported {
		t.Fatalf("a GitHub run ended as %+v", rs[0].Last)
	}
	if rs[0].Last.Note == "" || strings.Contains(rs[0].Last.Note, "without leaving a draft") {
		t.Fatalf("note: %q", rs[0].Last.Note)
	}
	// It is not a failure, so it does not count towards pausing the routine.
	if last, _ := g.srv.Store.RoutineLastStates(ctx, rs[0].ID, 3); len(last) == 1 && (last[0] == store.RunFailed || last[0] == store.RunTimedOut) {
		t.Fatal("a reported run counted as a failure")
	}
}

// Editing a routine changes what it says but NOT when it started: it keeps taking only what arrived after it was
// first made, so an edit can never sweep up old messages. A description added by the edit is read back.
func TestEditingARoutineKeepsItsStartDate(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	r, err := srv.Store.SaveRoutine(ctx, store.Routine{Space: "HDFC", AgentSession: "s1", AgentTitle: "A", Instruction: "draft", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	edited := r
	edited.Name, edited.Instruction, edited.Description, edited.AgentSession, edited.AgentTitle = "Renamed", "review and report", "a pull request", "s2", "B"
	got, err := srv.Store.SaveRoutine(ctx, edited)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := srv.Store.Routines(ctx)
	if len(list) != 1 {
		t.Fatalf("an edit made %d routines", len(list))
	}
	e := list[0]
	if e.ID != r.ID || e.CreatedAt != r.CreatedAt || got.ID != r.ID {
		t.Fatalf("the start date or id changed: %s -> %s", r.CreatedAt, e.CreatedAt)
	}
	if e.Name != "Renamed" || e.Instruction != "review and report" || e.Description != "a pull request" || e.AgentSession != "s2" || e.AgentTitle != "B" || e.Enabled {
		t.Fatalf("edit not kept (and it must stay paused): %+v", e)
	}
	// A mail from before the first save is still not taken after the edit.
	old := mail("old", func(m *routineMail) { m.Created = time.Now().Add(-time.Hour); m.Source = "slack" })
	if planRoutine(store.Routine{ID: e.ID, Space: e.Space, Enabled: true, CreatedAt: e.CreatedAt}, []routineMail{old}, never, 5) != nil {
		t.Fatal("an edited routine took a message older than the routine")
	}
}

// "Start": the person runs a routine on a message now (after Try said which one would take it). Same hand-over as the
// sweep, so it works on old mail, but never twice, never without AI allowed, and a gone agent is said, not hidden.
func TestPersonStartsARoutineOnAMessage(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft the kit reply", Enabled: true})
	// Older than the routine: the automatic sweep would never take it.
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit stuck", Sender: "M", ExternalID: "m1", SourceTime: time.Now().Add(-72 * time.Hour), FullContent: "kit stuck"}}, false)
	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)
	start := func(id, routine string) *httptest.ResponseRecorder {
		return do(h, "POST", "/api/v1/inbox/items/"+id+"/routine/start", tok, `{"routineId":"`+routine+`"}`)
	}
	handed := func() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.handed) }

	if res := start("gmail-thread-T1", "gone"); res.Code != http.StatusBadRequest || handed() != 0 {
		t.Fatalf("unknown routine: %d, handed %d", res.Code, handed())
	}
	if res := start("nope", kit.ID); res.Code != http.StatusNotFound {
		t.Fatalf("unknown mail: %d", res.Code)
	}
	res := start("gmail-thread-T1", kit.ID)
	if res.Code != http.StatusOK || handed() != 1 {
		t.Fatalf("start: %d %s, handed %d", res.Code, res.Body.String(), handed())
	}
	if g.handed[0][:len("sess-kit|")] != "sess-kit|" || !strings.Contains(g.handed[0], "draft the kit reply") {
		t.Fatalf("the agent did not get the routine's brief: %q", g.handed[0])
	}
	if runs, total, _ := g.srv.Store.RoutineRunList(ctx, "", "", 10, 0); total != 1 || len(runs) != 1 || runs[0].ItemID != "gmail-thread-T1" {
		t.Fatalf("the run is not recorded for Executions: %+v (total %d)", runs, total)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != kit.ID || m.Matcher != "person" {
		t.Fatalf("the card would not show the routine that has it: %+v", m)
	}
	// The message shows the agent that has it (the "Agent" at the top right of the thread).
	if it, _ := g.srv.Store.InboxItem(ctx, "gmail-thread-T1"); it == nil || it.SessionID != "sess-kit" {
		t.Fatalf("the message does not show its agent: %+v", it)
	}
	// Pressed again: said so, not sent twice.
	if res := start("gmail-thread-T1", kit.ID); res.Code != http.StatusConflict || handed() != 1 {
		t.Fatalf("second press: %d, handed %d", res.Code, handed())
	}
	// AI off for the account: refused.
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T2", Title: "Other", Sender: "M", ExternalID: "m2", SourceTime: time.Now(), FullContent: "x"}}, false)
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	if res := start("gmail-thread-T2", kit.ID); res.Code != http.StatusForbidden || handed() != 1 {
		t.Fatalf("AI off: %d, handed %d", res.Code, handed())
	}
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{})
	// An agent that cannot be reached: an error the person sees, and the run is a failure, not a silent "running".
	g.sendCode = 500
	if res := start("gmail-thread-T2", kit.ID); res.Code != http.StatusBadGateway {
		t.Fatalf("unreachable agent: %d %s", res.Code, res.Body.String())
	}
	if running, _ := g.srv.Store.RoutineRunning(ctx); len(running) != 1 {
		t.Fatalf("a failed hand-over left %d runs waiting (want only the first)", len(running))
	}
}

// An agent already on a message is not replaced by a routine's agent, and the automatic sweep links it too.
func TestRoutineKeepsTheAgentAlreadyOnTheMessage(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft", Enabled: true})
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit stuck", Sender: "M", ExternalID: "m1", SourceTime: time.Now(), FullContent: "kit"}}, false)
	earlier := "sess-earlier"
	_, _ = g.srv.Store.PatchInboxItem(ctx, "gmail-thread-T1", store.InboxPatch{SessionID: &earlier})
	h := g.srv.Routes(nil)
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/routine/start", adminToken(t, g.srv), `{"routineId":"`+kit.ID+`"}`); res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if it, _ := g.srv.Store.InboxItem(ctx, "gmail-thread-T1"); it.SessionID != "sess-earlier" {
		t.Fatalf("an earlier agent was replaced: %q", it.SessionID)
	}
}

// "Wrong" teaches a routine what it is not for. Nothing is learned until the person confirms the rule; the rule
// reaches the matcher with the description; it takes this message off that routine only; and it can be removed.
func TestWrongTeachesTheRoutineOnlyWhenConfirmed(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	var asked []string
	routineMatcher = func(_ context.Context, _ mailText, c []store.Routine) (string, string, error) {
		for _, r := range c {
			asked = append(asked, whatItIsFor(r))
		}
		return "", "none", nil
	}
	routineNoteSuggester = func(_ context.Context, r store.Routine, m mailText, reason string) (string, error) {
		return "Not for general vendor invoices", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel; routineNoteSuggester = suggestRoutineNote })
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "a candidate kit problem", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft", Enabled: true})
	other, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "an invoice reminder", AgentSession: "sess-inv", AgentTitle: "Inv", Instruction: "draft", Enabled: true})
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Invoice 42 for kit courier", Sender: "Vendor", ExternalID: "m1", SourceTime: time.Now(), FullContent: "please pay invoice 42"}}, false)
	_ = g.srv.Store.SetRoutineMatch(ctx, store.RoutineMatch{ItemID: "gmail-thread-T1", RoutineID: kit.ID, Matcher: "model", Reason: "Jev, confidence 0.60"})
	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)
	post := func(path, body string) (int, map[string]any) {
		res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/routine/"+path, tok, body)
		var out map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out
	}

	// Suggesting saves nothing.
	code, out := post("wrong/suggest", `{"routineId":"`+kit.ID+`","reason":"that is a vendor bill, not a kit problem"}`)
	if code != http.StatusOK || out["note"] != "Not for general vendor invoices" || out["by"] != "model" {
		t.Fatalf("suggest: %d %v", code, out)
	}
	if r := g.srv.findRoutine(ctx, kit.ID); len(r.Notes) != 0 {
		t.Fatalf("a suggestion was learned before it was confirmed: %v", r.Notes)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != kit.ID {
		t.Fatalf("a suggestion changed the match: %+v", m)
	}

	// The model cannot be reached: the person's own words are offered, so Wrong is never a dead end.
	routineNoteSuggester = func(context.Context, store.Routine, mailText, string) (string, error) { return "", errors.New("down") }
	code, out = post("wrong/suggest", `{"routineId":"`+kit.ID+`","reason":"that is a vendor bill"}`)
	if code != http.StatusOK || out["by"] != "you" || !strings.Contains(out["note"].(string), "vendor bill") {
		t.Fatalf("fallback: %d %v", code, out)
	}

	// Confirmed (and edited by the person): learned, and this message is off that routine.
	code, out = post("wrong", `{"routineId":"`+kit.ID+`","note":"  Not for general   vendor invoices  "}`)
	if code != http.StatusOK || out["learned"] != true {
		t.Fatalf("confirm: %d %v", code, out)
	}
	if r := g.srv.findRoutine(ctx, kit.ID); len(r.Notes) != 1 || r.Notes[0] != "Not for general vendor invoices" {
		t.Fatalf("notes: %v", r.Notes)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != "" || m.Matcher != "person" {
		t.Fatalf("the message is still on the routine it was wrong for: %+v", m)
	}
	// The same rule twice is one rule.
	post("wrong", `{"routineId":"`+kit.ID+`","note":"not for general vendor invoices"}`)
	if r := g.srv.findRoutine(ctx, kit.ID); len(r.Notes) != 1 {
		t.Fatalf("a duplicate rule was added: %v", r.Notes)
	}

	// The matcher is now told, with the description, for that routine only.
	asked = nil
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T9", Title: "Another", Sender: "V", ExternalID: "m9", SourceTime: time.Now(), FullContent: "x"}}, false)
	rs, _ := g.srv.Store.Routines(ctx)
	_, _, _ = routineMatcher(ctx, mailText{}, rs)
	joined := strings.Join(asked, " | ")
	if !strings.Contains(joined, "a candidate kit problem. Not for: Not for general vendor invoices") && !strings.Contains(joined, "Not for: Not for general vendor invoices") {
		t.Fatalf("the matcher was not told what the routine is not for: %s", joined)
	}
	if strings.Contains(whatItIsFor(*g.srv.findRoutine(ctx, other.ID)), "Not for") {
		t.Fatal("another routine was taught it")
	}

	// "Wrong" about a routine that does not have the message leaves the real match alone.
	_ = g.srv.Store.SetRoutineMatch(ctx, store.RoutineMatch{ItemID: "gmail-thread-T1", RoutineID: other.ID, Matcher: "person"})
	post("wrong", `{"routineId":"`+kit.ID+`","note":"Not for payment chasers"}`)
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != other.ID {
		t.Fatalf("Wrong about another routine moved the real match: %+v", m)
	}

	// Removing what it learned; and saving the routine's form never erases it.
	code, out = func() (int, map[string]any) {
		res := do(h, "PUT", "/api/v1/routines/"+kit.ID+"/notes", tok, `{"notes":["Not for payment chasers"]}`)
		var o map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &o)
		return res.Code, o
	}()
	if code != http.StatusOK || len(g.srv.findRoutine(ctx, kit.ID).Notes) != 1 {
		t.Fatalf("remove: %d %v", code, out)
	}
	saved := *g.srv.findRoutine(ctx, kit.ID)
	saved.Instruction = "draft it differently"
	if _, err := g.srv.Store.SaveRoutine(ctx, saved); err != nil {
		t.Fatal(err)
	}
	if r := g.srv.findRoutine(ctx, kit.ID); len(r.Notes) != 1 || r.Instruction != "draft it differently" {
		t.Fatalf("editing the routine erased what it learned: %+v", r)
	}
	// Wrong with no rule written (the person cleared it): the message comes off, nothing is learned.
	before := len(g.srv.findRoutine(ctx, kit.ID).Notes)
	_ = g.srv.Store.SetRoutineMatch(ctx, store.RoutineMatch{ItemID: "gmail-thread-T1", RoutineID: kit.ID, Matcher: "person"})
	if code, out := post("wrong", `{"routineId":"`+kit.ID+`","note":"   "}`); code != http.StatusOK || out["learned"] != false {
		t.Fatalf("empty rule: %d %v", code, out)
	}
	if got := len(g.srv.findRoutine(ctx, kit.ID).Notes); got != before {
		t.Fatalf("an empty rule changed the notes: %d -> %d", before, got)
	}
	if m, _ := g.srv.Store.RoutineMatchFor(ctx, "gmail-thread-T1"); m.RoutineID != "" {
		t.Fatalf("Wrong with no rule did not take the message off: %+v", m)
	}
	_ = g.srv.Store.SetRoutineMatch(ctx, store.RoutineMatch{ItemID: "gmail-thread-T1", RoutineID: other.ID, Matcher: "person"})
	// AI off for the account: the message is never sent to a model; the person's own words are the rule.
	asking := 0
	routineNoteSuggester = func(context.Context, store.Routine, mailText, string) (string, error) {
		asking++
		return "Not for x", nil
	}
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	if code, out := post("wrong/suggest", `{"routineId":"`+kit.ID+`","reason":"a vendor bill"}`); code != http.StatusOK || asking != 0 || out["by"] != "you" || !strings.Contains(out["note"].(string), "vendor bill") {
		t.Fatalf("AI off: %d %v (asked the model %d times)", code, out, asking)
	}
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{})
	// Errors: unknown routine, unknown message.
	if code, _ := post("wrong", `{"routineId":"gone","note":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("unknown routine: %d", code)
	}
	if res := do(h, "POST", "/api/v1/inbox/items/nope/routine/wrong", tok, `{"routineId":"`+kit.ID+`"}`); res.Code != http.StatusNotFound {
		t.Fatalf("unknown message: %d", res.Code)
	}
	// Only the latest few rules are kept.
	for i := 0; i < store.RoutineNoteMax+3; i++ {
		post("wrong", fmt.Sprintf(`{"routineId":"%s","note":"Not for kind number %d"}`, kit.ID, i))
	}
	if r := g.srv.findRoutine(ctx, kit.ID); len(r.Notes) != store.RoutineNoteMax || !strings.HasSuffix(r.Notes[len(r.Notes)-1], fmt.Sprint(store.RoutineNoteMax+2)) {
		t.Fatalf("the notes were not capped to the newest: %v", r.Notes)
	}
}
