package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Routines do more than hand a message to an agent: done, ignore, snooze or make a task, chosen by a group, a filter
 * (the search box's language), a description, or any of them. This replaces the separate "rules".
 */

func actionMail(g *routineRig, id, from, title string) {
	time.Sleep(3 * time.Millisecond) // after the routine was made
	_, _, _ = g.srv.Store.UpsertInboxItems(context.Background(), "gmail", []store.InboxItem{{ID: id, Title: title, Sender: "S", ExternalID: id + "-m", SourceTime: time.Now(),
		FullContent: "--- d ---\nFrom: S <" + from + ">\nTo: me@x.in\n\nhello"}}, false)
}

func TestRoutineActionsDoTheirThingOnMatchingMail(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	mk := func(r store.Routine) store.Routine {
		r.Enabled = true
		saved, err := g.srv.Store.SaveRoutine(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	done := mk(store.Routine{Match: "from:digest@news.example", Action: store.RoutineDone})
	ign := mk(store.Routine{Match: "from:noise@spam.example", Action: store.RoutineIgnore})
	snz := mk(store.Routine{Match: "from:later@x.example", Action: store.RoutineSnooze, SnoozeHours: 48})
	tsk := mk(store.Routine{Match: "from:todo@x.example", Action: store.RoutineTask})
	actionMail(g, "gmail-thread-d", "digest@news.example", "Digest")
	actionMail(g, "gmail-thread-i", "noise@spam.example", "Noise")
	actionMail(g, "gmail-thread-s", "later@x.example", "Later")
	actionMail(g, "gmail-thread-t", "todo@x.example", "Todo")
	actionMail(g, "gmail-thread-o", "someone@else.example", "Unrelated")
	g.srv.sweepRoutines(ctx)

	get := func(id string) *store.InboxItem { it, _ := g.srv.Store.InboxItem(ctx, id); return it }
	if it := get("gmail-thread-d"); it.Status != store.InboxDone {
		t.Errorf("done: %s", it.Status)
	}
	if it := get("gmail-thread-i"); it.Status != store.InboxDone || !it.Read {
		t.Errorf("ignore must be done AND read: %s read=%v", it.Status, it.Read)
	}
	if it := get("gmail-thread-s"); it.Status != store.InboxSnoozed {
		t.Errorf("snooze: %s", it.Status)
	} else if until, err := time.Parse(time.RFC3339, it.SnoozeUntil); err != nil || time.Until(until) < 47*time.Hour || time.Until(until) > 49*time.Hour {
		t.Errorf("snoozed until %q (want 48 hours from now)", it.SnoozeUntil)
	}
	if it := get("gmail-thread-t"); it.TaskID == "" || it.Status != store.InboxPending {
		t.Errorf("task: %+v", it)
	}
	if it := get("gmail-thread-o"); it.Status != store.InboxPending || it.TaskID != "" {
		t.Errorf("an unrelated message was touched: %+v", it)
	}
	// Each says so on the message, and no agent was involved.
	tri, _ := g.srv.Store.InboxTriageAll(ctx)
	for id, want := range map[string]string{"gmail-thread-d": "Marked done by your routine", "gmail-thread-i": "Ignored by your routine", "gmail-thread-s": "Snoozed for 2 days by your routine", "gmail-thread-t": "Made a task by your routine"} {
		if tri[id] == nil || !strings.Contains(tri[id].Auto, want) {
			t.Errorf("%s: the message does not say what happened: %+v (want %q)", id, tri[id], want)
		}
	}
	g.mu.Lock()
	handed := len(g.handed)
	g.mu.Unlock()
	if handed != 0 {
		t.Errorf("a direct routine handed %d messages to an agent", handed)
	}
	// Each run is recorded as applied, not left "running", and once only.
	runs, total, _ := g.srv.Store.RoutineRunList(ctx, "", "", 20, 0)
	if total != 4 {
		t.Fatalf("runs: %d %+v", total, runs)
	}
	for _, r := range runs {
		if r.State != store.RunApplied {
			t.Errorf("run %s is %s, want applied", r.ID, r.State)
		}
	}
	if running, _ := g.srv.Store.RoutineRunning(ctx); len(running) != 0 {
		t.Errorf("%d runs left waiting", len(running))
	}
	// The pet is not told about each one (the message says it); they are in Executions.
	if unseen, _ := g.srv.Store.RoutineRunsUnseen(ctx); len(unseen) != 0 {
		t.Errorf("the pet would announce %d direct runs", len(unseen))
	}
	g.srv.sweepRoutines(ctx)
	if _, total, _ := g.srv.Store.RoutineRunList(ctx, "", "", 20, 0); total != 4 {
		t.Errorf("a second sweep acted again: %d", total)
	}
	_ = done
	_ = ign
	_ = snz
	_ = tsk
}

// A routine with only a filter and an action needs no AI: "mute this sender" works on an account where AI is off.
// One that is chosen by what the message is ABOUT does need it.
func TestFilterOnlyRoutineWorksWithAIOffButADescribedOneDoesNot(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	_ = g.srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	asked := 0
	routineMatcher = func(context.Context, mailText, []store.Routine) (string, string, error) {
		asked++
		return "", "none", nil
	}
	t.Cleanup(func() { routineMatcher = matchWithModel })
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Match: "from:digest@news.example", Action: store.RoutineDone, Enabled: true})
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Match: "from:digest@news.example", Description: "an offer", Action: store.RoutineIgnore, Enabled: true})
	actionMail(g, "gmail-thread-d", "digest@news.example", "Digest")
	g.srv.sweepRoutines(ctx)
	if it, _ := g.srv.Store.InboxItem(ctx, "gmail-thread-d"); it.Status != store.InboxDone {
		t.Errorf("the filter-only routine did not act with AI off: %s", it.Status)
	}
	if asked != 0 {
		t.Errorf("a model was asked about a message on an account where AI is off (%d times)", asked)
	}
}

// A filter has to be satisfied together with the group, and an unreadable filter takes nothing.
func TestRoutineFilterAndGroupMustBothPass(t *testing.T) {
	it := &store.InboxItem{Source: "gmail", Title: "Digest", FullContent: "--- d ---\nFrom: S <digest@news.example>\n\nhi"}
	for _, c := range []struct {
		match string
		item  *store.InboxItem
		want  bool
	}{
		{"", it, true}, {"", nil, true},
		{"from:digest@news.example", it, true}, {"from:other@x.example", it, false},
		{"from:digest@news.example", nil, false}, {"   ", it, true}, {"from:", it, false},
	} {
		if got := passesFilter(c.match, c.item); got != c.want {
			t.Errorf("passesFilter(%q) = %v, want %v", c.match, got, c.want)
		}
	}
	r := store.Routine{Enabled: true, Space: "HDFC", Match: "from:digest@news.example", Action: store.RoutineDone, CreatedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)}
	m := routineMail{ID: "x", Pending: true, AIAllowed: true, Created: time.Now(), Space: "HDFC", Item: it}
	if !routineCandidate(r, m) {
		t.Error("group and filter both pass, but it was refused")
	}
	m.Space = "Other"
	if routineCandidate(r, m) {
		t.Error("the filter passed but the group did not, and it was accepted")
	}
	m.Space = "HDFC"
	r.Match = "from:nobody@x.example"
	if routineCandidate(r, m) {
		t.Error("the group passed but the filter did not, and it was accepted")
	}
}

// Saving: an action must be one a routine can do; snooze needs a time; only an agent action needs an agent; a
// filter must be readable; and saving the form never erases what a routine learned.
func TestRoutineSaveRulesForActions(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)
	put := func(body string) (int, map[string]any) {
		res := do(h, "PUT", "/api/v1/routines", tok, body)
		var out map[string]any
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out
	}
	for body, want := range map[string]int{
		`{"match":"from:a@b.example","action":"done","enabled":true}`:                                       http.StatusOK,
		`{"match":"from:a@b.example","action":"ignore","enabled":true}`:                                     http.StatusOK,
		`{"match":"from:a@b.example","action":"task","enabled":true}`:                                       http.StatusOK,
		`{"match":"from:a@b.example","action":"snooze","snoozeHours":24,"enabled":true}`:                    http.StatusOK,
		`{"match":"from:a@b.example","action":"snooze","enabled":true}`:                                     http.StatusBadRequest, // no time
		`{"match":"from:a@b.example","action":"delete","enabled":true}`:                                     http.StatusBadRequest, // not an action
		`{"match":"from:a@b.example","action":"agent","enabled":true}`:                                      http.StatusBadRequest, // no agent
		`{"match":"from:","action":"done","enabled":true}`:                                                  http.StatusBadRequest, // unreadable filter
		`{"action":"done","enabled":true}`:                                                                  http.StatusBadRequest, // nothing selects anything
		`{"match":"from:a@b.example","action":"agent","agentSession":"s","instruction":"x","enabled":true}`: http.StatusOK,
	} {
		if code, out := put(body); code != want {
			t.Errorf("%s -> %d (want %d) %v", body, code, want, out)
		}
	}
	// A routine saved with no action is an agent routine, as every existing one is.
	if code, out := put(`{"space":"HDFC","agentSession":"s","agentTitle":"A","instruction":"draft it","enabled":true}`); code != http.StatusOK || out["routine"].(map[string]any)["action"] != "agent" {
		t.Errorf("default action: %d %v", code, out)
	}
	// Editing the form keeps what it learned.
	saved, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "kit problems", AgentSession: "s", Instruction: "x", Enabled: true})
	_, _ = g.srv.Store.AddRoutineNote(ctx, saved.ID, "Not for invoices")
	if code, _ := put(`{"id":"` + saved.ID + `","description":"kit problems","agentSession":"s","instruction":"changed","enabled":true,"notes":["injected"]}`); code != http.StatusOK {
		t.Fatalf("edit: %d", code)
	}
	if r := g.srv.findRoutine(ctx, saved.ID); len(r.Notes) != 1 || r.Notes[0] != "Not for invoices" || r.Instruction != "changed" {
		t.Errorf("the form changed what it learned: %+v", r)
	}
}

// The old rules become routines once, keeping their filter, action, agent and date, and the old list is emptied.
func TestOldRulesBecomeRoutines(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	made := time.Now().Add(-72 * time.Hour).UTC()
	_ = srv.saveTriageRules(ctx, []triageRule{
		{ID: "a", Match: "from:digest@news.example", Action: "done", CreatedAt: made, Applied: 7},
		{ID: "b", Match: "from:support@ripplehire.com", Action: "handover", SessionID: "session_x", Label: "Issue Debug", CreatedAt: made},
		{ID: "c", Match: "in:#alerts", Action: "task", CreatedAt: made},
	})
	if n := srv.convertRulesToRoutines(ctx); n != 3 {
		t.Fatalf("converted %d", n)
	}
	rs, _ := srv.Store.Routines(ctx)
	by := map[string]store.Routine{}
	for _, r := range rs {
		by[r.Match] = r
	}
	if r := by["from:digest@news.example"]; r.Action != store.RoutineDone || !r.Enabled || !strings.HasPrefix(r.CreatedAt, made.Format("2006-01-02T15:04")) {
		t.Errorf("done: %+v", r)
	}
	if r := by["from:support@ripplehire.com"]; r.Action != store.RoutineAgent || r.AgentSession != "session_x" || r.AgentTitle != "Issue Debug" || r.Instruction == "" {
		t.Errorf("handover: %+v", r)
	}
	if r := by["in:#alerts"]; r.Action != store.RoutineTask {
		t.Errorf("task: %+v", r)
	}
	if left := srv.triageRules(ctx); len(left) != 0 {
		t.Errorf("the old rules are still there: %+v", left)
	}
	// Again: nothing new.
	if n := srv.convertRulesToRoutines(ctx); n != 0 {
		t.Errorf("converted again: %d", n)
	}
	if rs, _ := srv.Store.Routines(ctx); len(rs) != 3 {
		t.Errorf("%d routines after a second run", len(rs))
	}
}

// A full house of agents never holds back a routine that only marks, ignores, snoozes or makes a task: those are
// instant and free. An agent routine, meanwhile, waits for room.
func TestFullHouseOfAgentsDoesNotBlockDirectRoutines(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Description: "kit", AgentSession: "sess-kit", AgentTitle: "Kit", Instruction: "draft", Enabled: true})
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Match: "from:digest@news.example", Action: store.RoutineDone, Enabled: true})
	// Every agent slot is taken.
	for i := 0; i < routineMaxAtOnce; i++ {
		_, _, _ = g.srv.Store.StartRoutineRun(ctx, kit.ID, "busy-"+string(rune('a'+i)), "busy")
	}
	if running, _ := g.srv.Store.RoutineRunning(ctx); len(running) < routineMaxAtOnce {
		t.Fatalf("setup: only %d running", len(running))
	}
	actionMail(g, "gmail-thread-d", "digest@news.example", "Digest")
	g.srv.sweepRoutines(ctx)
	if it, _ := g.srv.Store.InboxItem(ctx, "gmail-thread-d"); it.Status != store.InboxDone {
		t.Errorf("the direct routine was held back by busy agents: %s", it.Status)
	}
}

// Saving at the store, not only through the page: an action must be one a routine can do, and a form save never
// erases what a routine has learned.
func TestStoreRoutineActionAndNotesAreProtected(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	if _, err := srv.Store.SaveRoutine(ctx, store.Routine{Match: "from:a@b.example", Action: "delete", Enabled: true}); err == nil {
		t.Error("an action a routine cannot do was saved")
	}
	r, err := srv.Store.SaveRoutine(ctx, store.Routine{Description: "kit", AgentSession: "s", Instruction: "x", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = srv.Store.AddRoutineNote(ctx, r.ID, "Not for invoices")
	r.Instruction = "changed"
	r.Notes = []string{"smuggled in"}
	if _, err := srv.Store.SaveRoutine(ctx, r); err != nil {
		t.Fatal(err)
	}
	got := srv.findRoutine(ctx, r.ID)
	if len(got.Notes) != 1 || got.Notes[0] != "Not for invoices" || got.Instruction != "changed" {
		t.Errorf("saving the routine changed what it learned: %+v", got)
	}
}

// Converting is safe to repeat even when the rules list was not emptied (an interrupted start): the same filter,
// action and agent is one routine, not two.
func TestConvertingRulesTwiceMakesOneRoutine(t *testing.T) {
	srv, _ := newTestServer(t)
	ctx := context.Background()
	rules := []triageRule{{ID: "a", Match: "from:digest@news.example", Action: "done", CreatedAt: time.Now().Add(-time.Hour)}}
	_ = srv.saveTriageRules(ctx, rules)
	srv.convertRulesToRoutines(ctx)
	_ = srv.saveTriageRules(ctx, rules) // as if the list had not been emptied
	if n := srv.convertRulesToRoutines(ctx); n != 0 {
		t.Errorf("converted a rule that already has its routine: %d", n)
	}
	if rs, _ := srv.Store.Routines(ctx); len(rs) != 1 {
		t.Errorf("%d routines", len(rs))
	}
}

// Starting a direct routine from Try does the thing at once, says what it did, and leaves the message's agent alone.
func TestStartingADirectRoutineFromTryDoesItAndSaysSo(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	done, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Match: "from:digest@news.example", Action: store.RoutineSnooze, SnoozeHours: 24, Enabled: true})
	// An old message: the automatic sweep would never take it, but a person pressing Start can.
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-d", Title: "Digest", Sender: "S", ExternalID: "d", SourceTime: time.Now().Add(-96 * time.Hour),
		FullContent: "--- d ---\nFrom: S <digest@news.example>\n\nhi"}}, false)
	h, tok := g.srv.Routes(nil), adminToken(t, g.srv)
	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-d/routine/start", tok, `{"routineId":"`+done.ID+`"}`)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || out["action"] != "snooze" || !strings.Contains(out["note"].(string), "Snoozed for a day") {
		t.Fatalf("%d %v", res.Code, out)
	}
	if it, _ := g.srv.Store.InboxItem(ctx, "gmail-thread-d"); it.Status != store.InboxSnoozed || it.SessionID != "" {
		t.Errorf("%+v", it)
	}
	g.mu.Lock()
	n := len(g.handed)
	g.mu.Unlock()
	if n != 0 {
		t.Errorf("handed %d messages to an agent", n)
	}
	// Twice is refused, as for an agent routine.
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-d/routine/start", tok, `{"routineId":"`+done.ID+`"}`); res.Code != http.StatusConflict {
		t.Errorf("second press: %d", res.Code)
	}
}
