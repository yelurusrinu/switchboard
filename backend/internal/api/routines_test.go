package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

var made = time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC)

func routine(o func(*store.Routine)) store.Routine {
	r := store.Routine{ID: "r1", Name: "OB", Space: "HDFC", Issue: "Onboarding follow-ups", AgentSession: "s1", Instruction: "draft a reply", Enabled: true, CreatedAt: made.Format(time.RFC3339Nano)}
	if o != nil {
		o(&r)
	}
	return r
}

func mail(id string, o func(*routineMail)) routineMail {
	m := routineMail{ID: id, Title: id, Pending: true, Created: made.Add(time.Hour), Space: "HDFC", Issue: "Onboarding follow-ups", AIAllowed: true}
	if o != nil {
		o(&m)
	}
	return m
}

func idsOf(ms []routineMail) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func never(string) bool { return false }

// What a routine takes: waiting mail, filed in its group (and sub-group), that arrived after the routine was
// made, that it has not taken, on an account where AI is allowed.
func TestPlanRoutinePicksOnlyWhatBelongsToIt(t *testing.T) {
	r := routine(nil)
	cases := []struct {
		name string
		m    routineMail
		want bool
	}{
		{"new mail in the sub-group", mail("a", nil), true},
		{"older than the routine (never swept up)", mail("b", func(m *routineMail) { m.Created = made.Add(-time.Hour) }), false},
		{"already handled (done)", mail("c", func(m *routineMail) { m.Pending = false }), false},
		{"another sub-group", mail("d", func(m *routineMail) { m.Issue = "UAN verification" }), false},
		{"another group", mail("e", func(m *routineMail) { m.Space = "WeWork" }), false},
		{"AI off for that account", mail("f", func(m *routineMail) { m.AIAllowed = false }), false},
	}
	for _, c := range cases {
		got := planRoutine(r, []routineMail{c.m}, never, 5)
		if (len(got) == 1) != c.want {
			t.Errorf("%s: taken=%v, want %v", c.name, len(got) == 1, c.want)
		}
	}
	// A routine on the whole group takes any of its sub-groups.
	whole := routine(func(r *store.Routine) { r.Issue = "" })
	if got := planRoutine(whole, []routineMail{mail("g", func(m *routineMail) { m.Issue = "UAN verification" })}, never, 5); len(got) != 1 {
		t.Error("a group routine should take mail in any of its sub-groups")
	}
	// Paused takes nothing; one already taken is skipped; newest first and capped by room.
	if got := planRoutine(routine(func(r *store.Routine) { r.Enabled = false }), []routineMail{mail("h", nil)}, never, 5); len(got) != 0 {
		t.Error("a paused routine took mail")
	}
	if got := planRoutine(r, []routineMail{mail("i", nil)}, func(id string) bool { return id == "i" }, 5); len(got) != 0 {
		t.Error("a mail already taken was taken again")
	}
	ms := []routineMail{mail("old", func(m *routineMail) { m.Created = made.Add(time.Hour) }), mail("mid", func(m *routineMail) { m.Created = made.Add(2 * time.Hour) }), mail("new", func(m *routineMail) { m.Created = made.Add(3 * time.Hour) })}
	if got := idsOf(planRoutine(r, ms, never, 2)); strings.Join(got, ",") != "new,mid" {
		t.Errorf("newest first, capped by room: %v", got)
	}
	if got := planRoutine(r, ms, never, 0); len(got) != 0 {
		t.Error("no room, but mail was taken")
	}
}

func TestRoutineBriefIsDraftsOnly(t *testing.T) {
	b := routineBrief(routine(nil), "gmail-thread-1", "Subject: Kit\n\nhello")
	for _, want := range []string{"draft a reply", "inbox_reply_draft", "gmail-thread-1", "Never send anything", "Subject: Kit"} {
		if !strings.Contains(b, want) {
			t.Errorf("brief lacks %q:\n%s", want, b)
		}
	}
}

// fake sets up a server with a fake Gmail (does the thread have a draft?) and a recorded hand-over.
type routineRig struct {
	srv     *Server
	handed  []string
	mu      sync.Mutex
	draftOn atomic.Bool
	// draftOnlyFor limits the fake's draft to one thread id ("" = every thread).
	draftOnlyFor string
	sendCode     int
}

func newRoutineRig(t *testing.T) *routineRig {
	t.Helper()
	rig := &routineRig{sendCode: 200}
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/threads/T") {
			msgs := []map[string]any{{"id": "m1", "threadId": "T1", "labelIds": []string{"INBOX"}, "internalDate": "1790000000000",
				"payload": map[string]any{"headers": []map[string]string{{"name": "From", "value": "Mamta <m@hdfc.bank.in>"}, {"name": "To", "value": "me@x.in"}, {"name": "Subject", "value": "Kit"}}}}}
			if rig.draftOn.Load() && (rig.draftOnlyFor == "" || strings.HasSuffix(r.URL.Path, "/threads/"+rig.draftOnlyFor)) {
				msgs = append(msgs, map[string]any{"id": "d1", "threadId": "T1", "labelIds": []string{"DRAFT"}, "internalDate": "1790000001000",
					"payload": map[string]any{"headers": []map[string]string{{"name": "To", "value": "m@hdfc.bank.in"}, {"name": "Subject", "value": "Re: Kit"}}}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(gm.Close)
	inbox.SetGmailBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGmailBaseForTest("") })
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "me@x.in"})
	_ = inbox.SaveTokens(srv.Inbox.Secrets, "gmail", inbox.Tokens{AccessToken: "tok", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
	srv.routineSend = func(_ context.Context, sessionID, text string) (int, []byte) {
		rig.mu.Lock()
		defer rig.mu.Unlock()
		rig.handed = append(rig.handed, sessionID+"|"+text)
		return rig.sendCode, nil
	}
	rig.srv = srv
	return rig
}

// file puts a mail in the group, as the filing pass would, arriving after the routine.
func (g *routineRig) file(t *testing.T, id, space, issue string) {
	t.Helper()
	ctx := context.Background()
	time.Sleep(3 * time.Millisecond) // after the routine was made, as mail that arrives later
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: id, Title: "Kit " + id, Sender: "Mamta", ExternalID: "m1", SourceTime: time.Now(), FullContent: "--- d ---\nFrom: Mamta <m@hdfc.bank.in>\nTo: me@x.in\n\nplease check my kit"}}, false)
	_ = g.srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: id, Space: space, Issue: issue})
}

func (g *routineRig) saveRoutine(t *testing.T) store.Routine {
	t.Helper()
	r, err := g.srv.Store.SaveRoutine(context.Background(), store.Routine{Space: "HDFC", Issue: "Onboarding follow-ups", AgentSession: "sess-ob", AgentTitle: "OB - Data", Instruction: "analyse it and draft a reply", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runsOf(t *testing.T, srv *Server) []store.RoutineRun {
	t.Helper()
	rs, _ := srv.Store.Routines(context.Background())
	if len(rs) == 0 || rs[0].Last == nil {
		return nil
	}
	var out []store.RoutineRun
	for _, st := range []string{store.RunRunning, store.RunDraftReady, store.RunNoDraft, store.RunFailed, store.RunTimedOut} {
		_ = st
	}
	out = append(out, *rs[0].Last)
	return out
}

// The whole routine, as the app runs it: new mail lands in the group, the sweep hands it to the agent with a
// drafts-only brief, the agent's turn ends, and the run becomes "draft ready" because a draft is on the thread.
func TestRoutineHandsNewMailToTheAgentAndFindsTheDraft(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.saveRoutine(t)
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	g.file(t, "gmail-thread-T2", "HDFC", "UAN verification") // another sub-group: not taken

	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	if len(g.handed) != 1 || !strings.HasPrefix(g.handed[0], "sess-ob|") {
		g.mu.Unlock()
		t.Fatalf("hand-overs: %v", g.handed)
	}
	brief := g.handed[0]
	g.mu.Unlock()
	for _, want := range []string{"analyse it and draft a reply", "inbox_reply_draft", "gmail-thread-T1", "Never send anything", "please check my kit"} {
		if !strings.Contains(brief, want) {
			t.Fatalf("brief lacks %q:\n%s", want, brief)
		}
	}
	if strings.Contains(brief, "gmail-thread-T2") {
		t.Fatal("took mail from another sub-group")
	}
	if rs := runsOf(t, g.srv); len(rs) != 1 || rs[0].State != store.RunRunning {
		t.Fatalf("run: %+v", rs)
	}
	// A second sweep does not hand the same mail over again.
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	n := len(g.handed)
	g.mu.Unlock()
	if n != 1 {
		t.Fatalf("handed the same mail twice: %d", n)
	}
	// The agent finishes and has left a draft.
	g.draftOn.Store(true)
	runID, ok := g.srv.routines.take("sess-ob")
	if !ok {
		t.Fatal("the engine is not waiting on the agent's turn")
	}
	g.srv.finishRoutineRunNow(ctx, runID)
	rs := runsOf(t, g.srv)
	if len(rs) != 1 || rs[0].State != store.RunDraftReady {
		t.Fatalf("after the turn: %+v", rs)
	}
	// Told once: the pet's list has it, and seeing it clears it.
	unseen, _ := g.srv.Store.RoutineRunsUnseen(ctx)
	if len(unseen) != 1 || unseen[0].RoutineName == "" {
		t.Fatalf("unseen: %+v", unseen)
	}
	_ = g.srv.Store.MarkRoutineRunSeen(ctx, unseen[0].ID)
	if u, _ := g.srv.Store.RoutineRunsUnseen(ctx); len(u) != 0 {
		t.Fatal("still unseen after it was seen")
	}
}

// An agent that finishes without a draft is reported as that, not as success.
func TestRoutineWithNoDraftSaysSo(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.saveRoutine(t)
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx)
	runID, _ := g.srv.routines.take("sess-ob")
	g.srv.finishRoutineRunNow(ctx, runID) // no draft on the thread
	if rs := runsOf(t, g.srv); len(rs) != 1 || rs[0].State != store.RunNoDraft {
		t.Fatalf("%+v", rs)
	}
}

// If the agent cannot be reached, the run says failed (and the person is told), it is not silently dropped.
func TestRoutineThatCannotReachTheAgentFails(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.sendCode = 404
	g.saveRoutine(t)
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx)
	rs := runsOf(t, g.srv)
	if len(rs) != 1 || rs[0].State != store.RunFailed || !strings.Contains(rs[0].Note, "OB - Data") {
		t.Fatalf("%+v", rs)
	}
	if _, waiting := g.srv.routines.take("sess-ob"); waiting {
		t.Fatal("waiting on an agent that was never reached")
	}
}

// Few and slow: at most 3 runs per routine per hour and 2 agents at once.
func TestRoutineRateLimits(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.saveRoutine(t)
	for _, id := range []string{"gmail-thread-A", "gmail-thread-B", "gmail-thread-C", "gmail-thread-D", "gmail-thread-E"} {
		g.file(t, id, "HDFC", "Onboarding follow-ups")
	}
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	first := len(g.handed)
	g.mu.Unlock()
	if first != routineMaxAtOnce {
		t.Fatalf("started %d at once, want %d", first, routineMaxAtOnce)
	}
	// Finish them; the next sweep may take one more (3 per hour in all), never more.
	for i := 0; i < first; i++ {
		runs, _ := g.srv.Store.RoutineRunning(ctx)
		for _, r := range runs {
			_ = g.srv.Store.FinishRoutineRun(ctx, r.ID, store.RunNoDraft, "")
		}
	}
	g.srv.sweepRoutines(ctx)
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	total := len(g.handed)
	g.mu.Unlock()
	if total != routineMaxPerHour {
		t.Fatalf("handed over %d in the hour, want at most %d", total, routineMaxPerHour)
	}
}

// A paused routine hands nothing over; a run that never finishes is marked timed out.
func TestRoutinePausedAndTimedOut(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	r := g.saveRoutine(t)
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	r.Enabled = false
	_, _ = g.srv.Store.SaveRoutine(ctx, r)
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	n := len(g.handed)
	g.mu.Unlock()
	if n != 0 {
		t.Fatalf("a paused routine handed over %d", n)
	}
	r.Enabled = true
	_, _ = g.srv.Store.SaveRoutine(ctx, r)
	g.srv.sweepRoutines(ctx)
	run, _, _ := func() (store.RoutineRun, bool, error) {
		rs, _ := g.srv.Store.RoutineRunning(ctx)
		return rs[0], true, nil
	}()
	// Make it old.
	g.srv.expireRoutineRunsAt(ctx, time.Now().Add(routineRunTimeout+time.Minute))
	rs := runsOf(t, g.srv)
	if len(rs) != 1 || rs[0].ID != run.ID || rs[0].State != store.RunTimedOut {
		t.Fatalf("%+v", rs)
	}
}

// The routes: save (with its checks), list with last run, delete.
func TestRoutineRoutes(t *testing.T) {
	srv, h := mcpTestServer(t)
	put := func(b string) *httptest.ResponseRecorder { return do(h, "PUT", "/api/v1/routines", "", b) }
	good := `{"space":"HDFC","issue":"Onboarding follow-ups","agentSession":"sess-ob","agentTitle":"OB - Data","instruction":"draft a reply","enabled":true}`
	res := put(good)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var saved struct {
		Routine store.Routine `json:"routine"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &saved)
	if saved.Routine.ID == "" || saved.Routine.Name != "HDFC > Onboarding follow-ups" {
		t.Fatalf("%+v", saved.Routine)
	}
	for _, bad := range []string{
		`{"space":"","agentSession":"s","instruction":"x"}`,
		`{"space":"No group","agentSession":"s","instruction":"x"}`,
		`{"space":"Other","agentSession":"s","instruction":"x"}`,
		`{"space":"HDFC","agentSession":"","instruction":"x"}`,
		`{"space":"HDFC","agentSession":"a/b","instruction":"x"}`,
		`{"space":"HDFC","agentSession":"s","instruction":""}`,
		`{"space":"HDFC","agentSession":"s","instruction":"` + strings.Repeat("x", 1501) + `"}`,
	} {
		if c := put(bad).Code; c != 400 {
			t.Errorf("%q accepted: %d", bad[:40], c)
		}
	}
	list := do(h, "GET", "/api/v1/routines", "", "")
	if !strings.Contains(list.Body.String(), saved.Routine.ID) {
		t.Fatalf("not listed: %s", list.Body.String())
	}
	if c := do(h, "DELETE", "/api/v1/routines/"+saved.Routine.ID, "", "").Code; c != 200 {
		t.Fatal(c)
	}
	if rs, _ := srv.Store.Routines(context.Background()); len(rs) != 0 {
		t.Fatal("not deleted")
	}
}

// Two runs at once: finishing one ends only that run, and with the outcome of ITS mail (the other's thread
// has no draft). Different mails, so a mix-up shows in the result and not only in what is left running.
func TestRoutineFinishingOneRunEndsOnlyThatRunWithItsOwnOutcome(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.saveRoutine(t)
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	g.file(t, "gmail-thread-T9", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx)
	running, _ := g.srv.Store.RoutineRunning(ctx)
	if len(running) != 2 {
		t.Fatalf("expected two runs, %d", len(running))
	}
	var forT1, forT9 store.RoutineRun
	for _, r := range running {
		if r.ItemID == "gmail-thread-T1" {
			forT1 = r
		} else {
			forT9 = r
		}
	}
	// Only T1's thread has a draft (the fake serves the draft for thread T1 alone).
	g.draftOnlyFor = "T1"
	g.draftOn.Store(true)
	g.srv.finishRoutineRunNow(ctx, forT1.ID)
	left, _ := g.srv.Store.RoutineRunning(ctx)
	if len(left) != 1 || left[0].ID != forT9.ID {
		t.Fatalf("finishing T1's run changed T9's: %+v", left)
	}
	var done store.RoutineRun
	rs, _ := g.srv.Store.RoutineRunsUnseen(ctx)
	for _, r := range rs {
		if r.ID == forT1.ID {
			done = r
		}
	}
	if done.State != store.RunDraftReady {
		t.Fatalf("T1's run ended as %q, want draft_ready", done.State)
	}
	g.srv.finishRoutineRunNow(ctx, forT9.ID)
	rs, _ = g.srv.Store.RoutineRunsUnseen(ctx)
	for _, r := range rs {
		if r.ID == forT9.ID && r.State != store.RunNoDraft {
			t.Fatalf("T9's run ended as %q, want no_draft (its thread has none)", r.State)
		}
	}
}

// An agent that cannot be reached three times in a row pauses the routine (it stops taking mail), and the
// person is told so on the run they are shown. A run that finished without a draft is not a failure.
func TestRoutinePausesAfterThreeFailuresInARow(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.sendCode = 404
	r := g.saveRoutine(t)
	for _, id := range []string{"gmail-thread-A", "gmail-thread-B"} {
		g.file(t, id, "HDFC", "Onboarding follow-ups")
	}
	g.srv.sweepRoutines(ctx) // two failures
	enabled := func() bool {
		rs, _ := g.srv.Store.Routines(ctx)
		return rs[0].Enabled
	}
	if !enabled() {
		t.Fatal("paused after two failures")
	}
	g.file(t, "gmail-thread-C", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx) // the third
	if enabled() {
		t.Fatal("not paused after three failures in a row")
	}
	// It now takes nothing more.
	g.mu.Lock()
	before := len(g.handed)
	g.mu.Unlock()
	g.file(t, "gmail-thread-D", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx)
	g.mu.Lock()
	after := len(g.handed)
	g.mu.Unlock()
	if after != before {
		t.Fatalf("a paused routine handed over %d more", after-before)
	}
	// And the person is told, in the words of the run they will be shown.
	unseen, _ := g.srv.Store.RoutineRunsUnseen(ctx)
	told := false
	for _, u := range unseen {
		if strings.Contains(u.Note, "paused after 3 problems in a row") {
			told = true
		}
	}
	if !told {
		t.Fatalf("nobody is told the routine paused: %+v", unseen)
	}
	_ = r
}

func TestRoutineWithoutDraftsDoesNotPauseItself(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.saveRoutine(t)
	for _, id := range []string{"gmail-thread-A", "gmail-thread-B", "gmail-thread-C"} {
		g.file(t, id, "HDFC", "Onboarding follow-ups")
	}
	for i := 0; i < 3; i++ {
		g.srv.sweepRoutines(ctx)
		runs, _ := g.srv.Store.RoutineRunning(ctx)
		for _, r := range runs {
			g.srv.finishRoutineRunNow(ctx, r.ID) // no draft each time
			g.srv.pauseIfFailing(ctx, r.RoutineID)
		}
	}
	rs, _ := g.srv.Store.Routines(ctx)
	if !rs[0].Enabled {
		t.Fatal("paused because the agent chose not to draft: that is not a failure")
	}
}

// Three failures with a success between them is not "in a row".
func TestRoutineSuccessBetweenFailuresKeepsItRunning(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	r := g.saveRoutine(t)
	for i, st := range []string{store.RunFailed, store.RunDraftReady, store.RunFailed, store.RunFailed} {
		run, _, _ := g.srv.Store.StartRoutineRun(ctx, r.ID, "item"+strconv.Itoa(i), "s")
		_ = g.srv.Store.FinishRoutineRun(ctx, run.ID, st, "")
		time.Sleep(2 * time.Millisecond)
	}
	g.srv.pauseIfFailing(ctx, r.ID)
	rs, _ := g.srv.Store.Routines(ctx)
	if !rs[0].Enabled {
		t.Fatal("paused although the last three were not all failures")
	}
}

// Agents that never finish count as failures too: three timeouts in a row pause the routine.
func TestRoutinePausesAfterThreeTimeoutsInARow(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	r := g.saveRoutine(t)
	for i := 0; i < routinePauseAfter; i++ {
		g.file(t, "gmail-thread-X"+strconv.Itoa(i), "HDFC", "Onboarding follow-ups")
	}
	// Free the at-once limit between sweeps by expiring each batch, as the 5-minute check would.
	for i := 0; i < routinePauseAfter; i++ {
		g.srv.sweepRoutines(ctx)
		g.srv.expireRoutineRunsAt(ctx, time.Now().Add(routineRunTimeout+time.Minute))
	}
	rs, _ := g.srv.Store.Routines(ctx)
	if rs[0].Enabled {
		t.Fatalf("three timeouts in a row did not pause it (last: %+v)", rs[0].Last)
	}
	_ = r
}
