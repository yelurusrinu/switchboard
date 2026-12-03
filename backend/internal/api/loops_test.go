package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// loopRig replaces the agents: each created session is "s1", "s2"..., what is sent to a session is recorded,
// and replies[session] is the queue of what that agent "says" at the end of each turn.
type loopRig struct {
	tok     string
	created []string
	sent    map[string][]string
	replies map[string][]string
}

func newLoopRig(t *testing.T) (*Server, http.Handler, *loopRig) {
	oldRetry, oldReply := loopRetryWait, loopReplyWait
	loopRetryWait, loopReplyWait = time.Millisecond, time.Millisecond
	t.Cleanup(func() { loopRetryWait, loopReplyWait = oldRetry, oldReply })
	srv, h := newTestServer(t)
	rig := &loopRig{tok: adminToken(t, srv), sent: map[string][]string{}, replies: map[string][]string{}}
	srv.loopCreate = func(_ context.Context, _ string, prompt string) (string, error) {
		id := fmt.Sprintf("s%d", len(rig.created)+1)
		rig.created = append(rig.created, id)
		rig.sent[id] = append(rig.sent[id], prompt)
		return id, nil
	}
	srv.routineSend = func(_ context.Context, id, text string) (int, []byte) {
		rig.sent[id] = append(rig.sent[id], text)
		return 200, nil
	}
	srv.loopLastReply = func(_ context.Context, id string) string {
		q := rig.replies[id]
		if len(q) == 0 {
			return ""
		}
		rig.replies[id] = q[1:]
		return q[0]
	}
	return srv, h, rig
}

func startTestLoop(t *testing.T, h http.Handler, rig *loopRig, maxRounds int) store.Loop {
	t.Helper()
	body := fmt.Sprintf(`{"name":"PR 42","brief":"Add the export button","workdir":"/tmp/x","maxRounds":%d,"roles":[{"name":"Author","instruction":"Write the change."},{"name":"Reviewer","instruction":"Review it."}]}`, maxRounds)
	res := do(h, "POST", "/api/v1/loops", rig.tok, body)
	if res.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", res.Code, res.Body)
	}
	var l store.Loop
	if err := json.Unmarshal(res.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func getLoop(t *testing.T, h http.Handler, rig *loopRig, id string) store.Loop {
	t.Helper()
	res := do(h, "GET", "/api/v1/loops/"+id, rig.tok, "")
	var out struct {
		Loop store.Loop `json:"loop"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Loop
}

func TestLoopStartsOnlyTheFirstRole(t *testing.T) {
	_, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	if len(rig.created) != 1 || l.Roles[0].SessionID != "s1" || l.Roles[1].SessionID != "" {
		t.Fatalf("created %v roles %+v", rig.created, l.Roles)
	}
	first := rig.sent["s1"][0]
	for _, want := range []string{"Author", "Write the change.", "Add the export button", "VERDICT: handoff"} {
		if !strings.Contains(first, want) {
			t.Errorf("first brief lacks %q:\n%s", want, first)
		}
	}
	if l.State != store.LoopRunning {
		t.Errorf("state = %s", l.State)
	}
}

func TestLoopHandsOverThenBack(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	ctx := context.Background()
	rig.replies["s1"] = []string{"Done, added the button.\nVERDICT: handoff", "Fixed the two comments.\nVERDICT: handoff"}
	rig.replies["s2"] = []string{"Two things to fix: naming, a test.\nVERDICT: handoff"}

	srv.loopTurnEnded(ctx, "s1")
	l = getLoop(t, h, rig, l.ID)
	if l.Turn != 1 || l.Roles[1].SessionID != "s2" || l.State != store.LoopRunning {
		t.Fatalf("after author: %+v", l)
	}
	if got := rig.sent["s2"][0]; !strings.Contains(got, "Reviewer") || !strings.Contains(got, "Done, added the button.") {
		t.Errorf("reviewer was not given the author's report:\n%s", got)
	}

	srv.loopTurnEnded(ctx, "s2")
	l = getLoop(t, h, rig, l.ID)
	if l.Turn != 2 || l.Round() != 2 {
		t.Fatalf("after reviewer: turn %d round %d", l.Turn, l.Round())
	}
	if n := len(rig.sent["s1"]); n != 2 || !strings.Contains(rig.sent["s1"][1], "naming, a test") {
		t.Fatalf("author did not get the review (sent %d):\n%v", n, rig.sent["s1"])
	}
	if len(rig.created) != 2 {
		t.Errorf("a session was made twice: %v", rig.created)
	}
}

func TestLoopStopsForTheApprovalGate(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	ctx := context.Background()
	rig.replies["s1"] = []string{"Done.\nVERDICT: handoff"}
	rig.replies["s2"] = []string{"Looks good, nothing open.\nVERDICT: approve"}
	srv.loopTurnEnded(ctx, "s1")
	srv.loopTurnEnded(ctx, "s2")
	l = getLoop(t, h, rig, l.ID)
	if l.State != store.LoopApproval {
		t.Fatalf("state = %s", l.State)
	}
	before := len(rig.sent["s1"])
	srv.loopTurnEnded(ctx, "s2") // a late event on a stopped loop does nothing
	if len(rig.sent["s1"]) != before {
		t.Error("a stopped loop kept handing work over")
	}
	res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"accept"}`)
	if res.Code != 200 || getLoop(t, h, rig, l.ID).State != store.LoopDone {
		t.Fatalf("accept = %d %s", res.Code, res.Body)
	}
	if res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"continue"}`); res.Code != http.StatusConflict {
		t.Errorf("deciding on an ended loop = %d, want 409", res.Code)
	}
}

func TestLoopStopsWhenRolesDisagree(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	ctx := context.Background()
	rig.replies["s1"] = []string{"Done.\nVERDICT: handoff", "I will not rename it, the API is public.\nVERDICT: disagree"}
	rig.replies["s2"] = []string{"Rename it.\nVERDICT: handoff"}
	srv.loopTurnEnded(ctx, "s1")
	srv.loopTurnEnded(ctx, "s2")
	srv.loopTurnEnded(ctx, "s1")
	l = getLoop(t, h, rig, l.ID)
	if l.State != store.LoopDisagree {
		t.Fatalf("state = %s", l.State)
	}
	// The person says carry on: it goes to the role whose turn it is, with their words.
	res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"continue","message":"Keep the name."}`)
	if res.Code != 200 {
		t.Fatalf("continue = %d %s", res.Code, res.Body)
	}
	last := rig.sent["s2"][len(rig.sent["s2"])-1]
	if !strings.Contains(last, "Keep the name.") {
		t.Errorf("the person's words did not reach the reviewer:\n%s", last)
	}
	if got := getLoop(t, h, rig, l.ID); got.State != store.LoopRunning {
		t.Errorf("state after continue = %s", got.State)
	}
}

func TestLoopStopsAtMaxRounds(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 1)
	ctx := context.Background()
	rig.replies["s1"] = []string{"x\nVERDICT: handoff"}
	rig.replies["s2"] = []string{"y"} // some words but no verdict line: counts as a hand-off
	srv.loopTurnEnded(ctx, "s1")
	srv.loopTurnEnded(ctx, "s2")
	l = getLoop(t, h, rig, l.ID)
	if l.State != store.LoopMaxRounds || l.Turn != 2 {
		t.Fatalf("state %s turn %d", l.State, l.Turn)
	}
	// Continue gives it another set of rounds instead of stopping again at once.
	do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"continue"}`)
	l = getLoop(t, h, rig, l.ID)
	if l.State != store.LoopRunning || l.MaxRounds <= 2 {
		t.Fatalf("after continue: state %s max %d", l.State, l.MaxRounds)
	}
}

func TestLoopIgnoresSessionsThatAreNotItsRolesAndWrongTurns(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	ctx := context.Background()
	srv.loopTurnEnded(ctx, "unrelated")
	// A second reply from the author while it is the reviewer's turn is not a hand-off.
	rig.replies["s1"] = []string{"a\nVERDICT: handoff", "b\nVERDICT: handoff"}
	srv.loopTurnEnded(ctx, "s1")
	srv.loopTurnEnded(ctx, "s1")
	if got := getLoop(t, h, rig, l.ID); got.Turn != 1 {
		t.Errorf("turn = %d, want 1", got.Turn)
	}
}

func TestLoopNeedsTwoRolesAndAName(t *testing.T) {
	_, h, rig := newLoopRig(t)
	for _, body := range []string{
		`{"name":"x","workdir":"/tmp","roles":[{"name":"Only"}]}`,
		`{"name":"","workdir":"/tmp","roles":[{"name":"A"},{"name":"B"}]}`,
		`{"name":"x","workdir":"/tmp","roles":[{"name":"A"},{"name":""}]}`,
	} {
		if res := do(h, "POST", "/api/v1/loops", rig.tok, body); res.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, res.Code)
		}
	}
}

func TestParseVerdict(t *testing.T) {
	for in, want := range map[string]string{
		"all good\nVERDICT: approve":               verdictApprove,
		"no line at all":                           verdictHandoff,
		"**VERDICT: disagree** x\n":                verdictDisagree,
		"VERDICT: approve\nthen\nverdict: handoff": verdictHandoff,
		"I said VERDICT: approve earlier but":      verdictHandoff,
	} {
		if got := parseVerdict(in); got != want {
			t.Errorf("parseVerdict(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestGitHubReviewRoutesRefuseWhatIsNotGitHub(t *testing.T) {
	_, h, rig := newLoopRig(t)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/inbox/items/gmail-thread-1/github/review", `{"event":"approve"}`},
		{"POST", "/api/v1/inbox/items/gmail-thread-1/github/review-reply", `{"commentId":1,"text":"x"}`},
		{"GET", "/api/v1/inbox/items/gmail-thread-1/github/review-state", ""},
	} {
		if res := do(h, c.method, c.path, rig.tok, c.body); res.Code != http.StatusBadRequest {
			t.Errorf("%s %s = %d, want 400", c.method, c.path, res.Code)
		}
	}
	// Without a token nothing is allowed.
	if res := do(h, "POST", "/api/v1/inbox/items/github-1/github/review", "", `{"event":"approve"}`); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
		t.Errorf("no token = %d", res.Code)
	}
}

func gateTask(t *testing.T, srv *Server, l store.Loop) *store.Task {
	t.Helper()
	got, err := srv.Store.Loop(context.Background(), l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.GateTask == "" {
		return nil
	}
	task, err := srv.Store.Task(context.Background(), got.GateTask)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestEachStopOpensANeedsYouTaskAndDecidingClosesIt(t *testing.T) {
	for name, c := range map[string]struct {
		r1, r2, title string
		state         string
	}{
		"approve":  {"a\nVERDICT: handoff", "ok\nVERDICT: approve", "ready for your yes", store.LoopApproval},
		"disagree": {"a\nVERDICT: handoff", "no\nVERDICT: disagree", "the roles disagree", store.LoopDisagree},
		"rounds":   {"a\nVERDICT: handoff", "b\nVERDICT: handoff", "out of rounds", store.LoopMaxRounds},
	} {
		t.Run(name, func(t *testing.T) {
			srv, h, rig := newLoopRig(t)
			l := startTestLoop(t, h, rig, 1)
			rig.replies["s1"], rig.replies["s2"] = []string{c.r1}, []string{c.r2}
			srv.loopTurnEnded(context.Background(), "s1")
			srv.loopTurnEnded(context.Background(), "s2")
			task := gateTask(t, srv, l)
			if task == nil || !task.NeedsYou || !strings.Contains(task.Title, c.title) || task.SessionID != "s1" {
				t.Fatalf("task %+v", task)
			}
			if res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"stop"}`); res.Code != 200 {
				t.Fatal(res.Body)
			}
			if got, _ := srv.Store.Task(context.Background(), task.ID); got.NeedsYou || got.Status != store.TaskDone {
				t.Errorf("task still open after deciding: %+v", got)
			}
			if gateTask(t, srv, l) != nil {
				t.Error("loop still points at a gate task")
			}
		})
	}
}

func TestAFailedContinueLeavesTheGateOpen(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	rig.replies["s1"], rig.replies["s2"] = []string{"a\nVERDICT: handoff"}, []string{"no\nVERDICT: disagree"}
	srv.loopTurnEnded(context.Background(), "s1")
	srv.loopTurnEnded(context.Background(), "s2")
	srv.routineSend = func(context.Context, string, string) (int, []byte) { return 502, nil }
	if res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"continue"}`); res.Code != http.StatusBadGateway {
		t.Fatalf("continue = %d", res.Code)
	}
	if task := gateTask(t, srv, l); task == nil || !task.NeedsYou {
		t.Errorf("gate closed although nothing was decided: %+v", task)
	}
	if got := getLoop(t, h, rig, l.ID); got.State != store.LoopDisagree {
		t.Errorf("state = %s", got.State)
	}
}

// A routine whose action is "loop": new mail in the group starts a loop on it, once, with the message as the work.
func TestRoutineStartsALoopFromAMessage(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	var created []string
	g.srv.loopCreate = func(_ context.Context, dir, prompt string) (string, error) {
		created = append(created, dir+"|"+prompt)
		return "ls1", nil
	}
	rt, err := g.srv.Store.SaveRoutine(ctx, store.Routine{Space: "HDFC", Issue: "Onboarding follow-ups", Action: store.RoutineLoop, Enabled: true,
		Loop: &store.RoutineLoopSpec{Workdir: "/tmp/w", Roles: []store.LoopRole{{Name: "Drafter", Instruction: "Draft the reply."}, {Name: "Checker", Instruction: "Check it."}}}})
	if err != nil {
		t.Fatal(err)
	}
	if rt.Loop == nil || rt.Loop.MaxRounds != store.DefaultLoopRounds {
		t.Fatalf("saved %+v", rt.Loop)
	}
	g.file(t, "gmail-thread-T1", "HDFC", "Onboarding follow-ups")
	g.srv.sweepRoutines(ctx)
	g.srv.sweepRoutines(ctx) // a second sweep must not start a second loop on the same mail

	if len(created) != 1 || !strings.HasPrefix(created[0], "/tmp/w|") {
		t.Fatalf("sessions made: %v", created)
	}
	for _, want := range []string{"Drafter", "Draft the reply.", "gmail-thread-T1", "please check my kit", "VERDICT: handoff"} {
		if !strings.Contains(created[0], want) {
			t.Errorf("first role's brief lacks %q:\n%s", want, created[0])
		}
	}
	loops, _ := g.srv.Store.Loops(ctx)
	if len(loops) != 1 || loops[0].ItemID != "gmail-thread-T1" || loops[0].State != store.LoopRunning || loops[0].Roles[0].SessionID != "ls1" {
		t.Fatalf("loops: %+v", loops)
	}
	if rs := runsOf(t, g.srv); len(rs) != 1 || rs[0].State != store.RunReported {
		t.Errorf("run: %+v", rs)
	}
	if len(g.handed) != 0 {
		t.Errorf("a loop routine also handed the mail to a plain agent: %v", g.handed)
	}
}

func TestLoopRoutineNeedsRolesButNoFolder(t *testing.T) {
	g := newRoutineRig(t)
	for name, spec := range map[string]*store.RoutineLoopSpec{
		"none":        nil,
		"one role":    {Workdir: "/w", Roles: []store.LoopRole{{Name: "A"}}},
		"unnamed one": {Workdir: "/w", Roles: []store.LoopRole{{Name: "A"}, {Name: " "}}},
	} {
		if _, err := g.srv.Store.SaveRoutine(context.Background(), store.Routine{Space: "HDFC", Action: store.RoutineLoop, Loop: spec, Enabled: true}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A folder is not asked for: it is found when a message starts the loop.
	if _, err := g.srv.Store.SaveRoutine(context.Background(), store.Routine{Space: "HDFC", Action: store.RoutineLoop, Enabled: true,
		Loop: &store.RoutineLoopSpec{Roles: []store.LoopRole{{Name: "A"}, {Name: "B"}}}}); err != nil {
		t.Errorf("a routine loop with no folder was refused: %v", err)
	}
}

func TestLoopThatCannotStartFailsTheRunAndStartsNothingElse(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.srv.loopCreate = func(context.Context, string, string) (string, error) { return "", fmt.Errorf("no agent") }
	_, _ = g.srv.Store.SaveRoutine(ctx, store.Routine{Space: "HDFC", Issue: "x", Action: store.RoutineLoop, Enabled: true,
		Loop: &store.RoutineLoopSpec{Workdir: "/w", Roles: []store.LoopRole{{Name: "A"}, {Name: "B"}}}})
	g.file(t, "gmail-thread-T1", "HDFC", "x")
	g.srv.sweepRoutines(ctx)
	if rs := runsOf(t, g.srv); len(rs) != 1 || rs[0].State != store.RunFailed || !strings.Contains(rs[0].Note, "no agent") {
		t.Fatalf("run: %+v", rs)
	}
}

func finishLoop(t *testing.T, srv *Server, h http.Handler, rig *loopRig, action string) store.Loop {
	t.Helper()
	l := startTestLoop(t, h, rig, 3)
	rig.replies["s1"] = []string{"Added it.\nVERDICT: handoff"}
	rig.replies["s2"] = []string{"Fine.\nVERDICT: approve"}
	srv.loopTurnEnded(context.Background(), "s1")
	srv.loopTurnEnded(context.Background(), "s2")
	if res := do(h, "POST", "/api/v1/loops/"+l.ID+"/decide", rig.tok, `{"action":"`+action+`"}`); res.Code != 200 {
		t.Fatal(res.Body)
	}
	return l
}

func TestNightlyReadingKeepsLessonsOncePerFinishedLoop(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	reads := 0
	old := distillLoop
	t.Cleanup(func() { distillLoop = old })
	distillLoop = func(_ context.Context, transcript string, have []store.LoopMemoryNote) ([]string, error) {
		reads++
		if !strings.Contains(transcript, "Added it.") || !strings.Contains(transcript, "Add the export button") {
			t.Errorf("the reading did not see the loop:\n%s", transcript)
		}
		return []string{"The export API is public: never rename its fields.", "  ", "The export API is public: never rename its fields."}, nil
	}
	l := finishLoop(t, srv, h, rig, "accept")
	n, err := srv.DistillLoops(ctx)
	if err != nil || n != 1 {
		t.Fatalf("kept %d, %v (blank and repeated lessons must not count)", n, err)
	}
	notes, _ := srv.Store.LoopMemory(ctx, "/tmp/x")
	if len(notes) != 1 || notes[0].LoopID != l.ID || !strings.Contains(notes[0].Note, "never rename") {
		t.Fatalf("notes: %+v", notes)
	}
	// A second night does not read it again.
	if n, _ := srv.DistillLoops(ctx); n != 0 || reads != 1 {
		t.Errorf("read again: kept %d, reads %d", n, reads)
	}
}

func TestLoopStillWaitingForYouIsNotReadYet(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	old := distillLoop
	t.Cleanup(func() { distillLoop = old })
	distillLoop = func(context.Context, string, []store.LoopMemoryNote) ([]string, error) {
		t.Error("read a loop that has not ended")
		return nil, nil
	}
	l := startTestLoop(t, h, rig, 3)
	rig.replies["s1"] = []string{"x\nVERDICT: handoff"}
	rig.replies["s2"] = []string{"ok\nVERDICT: approve"}
	srv.loopTurnEnded(context.Background(), "s1")
	srv.loopTurnEnded(context.Background(), "s2")
	if getLoop(t, h, rig, l.ID).State != store.LoopApproval {
		t.Fatal("setup")
	}
	if n, _ := srv.DistillLoops(context.Background()); n != 0 {
		t.Errorf("kept %d", n)
	}
}

func TestAFailedReadingIsTriedAgainTheNextNight(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	old := distillLoop
	t.Cleanup(func() { distillLoop = old })
	fail := true
	distillLoop = func(context.Context, string, []store.LoopMemoryNote) ([]string, error) {
		if fail {
			return nil, fmt.Errorf("model unavailable")
		}
		return []string{"Tests live next to the code."}, nil
	}
	finishLoop(t, srv, h, rig, "stop")
	if n, _ := srv.DistillLoops(context.Background()); n != 0 {
		t.Fatal("kept something from a failed reading")
	}
	fail = false
	if n, _ := srv.DistillLoops(context.Background()); n != 1 {
		t.Errorf("second night kept %d, want 1", n)
	}
}

// The point of it: a new loop in the same folder starts every role with the lessons, and another folder does not.
func TestNewLoopsStartWithTheFoldersLessons(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	_, _ = srv.Store.AddLoopMemory(ctx, "/tmp/x", "", []string{"The export API is public: never rename its fields."})
	_, _ = srv.Store.AddLoopMemory(ctx, "/tmp/other", "", []string{"Other folder's lesson."})
	l := startTestLoop(t, h, rig, 3)
	first := rig.sent["s1"][0]
	if !strings.Contains(first, "never rename its fields") || strings.Contains(first, "Other folder") {
		t.Fatalf("first role's brief:\n%s", first)
	}
	rig.replies["s1"] = []string{"done\nVERDICT: handoff"}
	srv.loopTurnEnded(ctx, "s1")
	if second := rig.sent["s2"][0]; !strings.Contains(second, "never rename its fields") {
		t.Errorf("a role that starts later was not given the lessons:\n%s", second)
	}
	// And a loop with no lessons says nothing about them.
	if strings.Contains(roleBrief(l, l.Roles[0], "", ""), "earlier loops learned") {
		t.Error("an empty memory still added a heading")
	}
}

func TestLessonsAreCappedDeduplicatedAndForgettable(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	ctx := context.Background()
	for i := 0; i < store.LoopMemoryMax+5; i++ {
		_, _ = srv.Store.AddLoopMemory(ctx, "/tmp/x", "", []string{fmt.Sprintf("Lesson number %d.", i)})
	}
	if n, _ := srv.Store.AddLoopMemory(ctx, "/tmp/x", "", []string{"lesson number 24."}); n != 0 {
		t.Error("a repeat (different case) was added")
	}
	notes, _ := srv.Store.LoopMemory(ctx, "/tmp/x")
	if len(notes) != store.LoopMemoryMax || notes[0].Note != "Lesson number 5." || notes[len(notes)-1].Note != "Lesson number 24." {
		t.Fatalf("kept %d, first %q last %q", len(notes), notes[0].Note, notes[len(notes)-1].Note)
	}
	l := startTestLoop(t, h, rig, 3)
	res := do(h, "GET", "/api/v1/loops/"+l.ID+"/memory", rig.tok, "")
	var got struct{ Notes []store.LoopMemoryNote }
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if len(got.Notes) != store.LoopMemoryMax {
		t.Fatalf("memory route: %d", len(got.Notes))
	}
	if res := do(h, "DELETE", "/api/v1/loops/memory/"+got.Notes[0].ID, rig.tok, ""); res.Code != 200 {
		t.Fatal(res.Body)
	}
	if after, _ := srv.Store.LoopMemory(ctx, "/tmp/x"); len(after) != store.LoopMemoryMax-1 {
		t.Errorf("after forgetting: %d", len(after))
	}
}

// Seen on the real app: a turn can end before its reply is readable. Nothing said is not a hand-off.
func TestATurnThatSaysNothingIsNotPassedOn(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	ctx := context.Background()
	rig.replies["s1"] = nil // never says anything
	srv.loopTurnEnded(ctx, "s1")
	got := getLoop(t, h, rig, l.ID)
	if got.State != store.LoopDisagree || got.Turn != 0 || len(rig.created) != 1 {
		t.Fatalf("state %s turn %d sessions %v", got.State, got.Turn, rig.created)
	}
	if !strings.Contains(got.Note, "without saying anything") {
		t.Errorf("note: %q", got.Note)
	}
	if ev, _ := srv.Store.LoopEvents(ctx, l.ID); len(ev) != 0 {
		t.Errorf("an empty hand-off was recorded: %+v", ev)
	}
	if task := gateTask(t, srv, l); task == nil || !task.NeedsYou {
		t.Errorf("the person was not asked: %+v", task)
	}
}

func TestAReplyThatIsWrittenALittleLateIsStillRead(t *testing.T) {
	srv, h, rig := newLoopRig(t)
	l := startTestLoop(t, h, rig, 3)
	reads := 0
	srv.loopLastReply = func(context.Context, string) string {
		reads++
		if reads < 3 {
			return ""
		}
		return "Added it.\nVERDICT: handoff"
	}
	srv.loopTurnEnded(context.Background(), "s1")
	if got := getLoop(t, h, rig, l.ID); got.State != store.LoopRunning || got.Turn != 1 {
		t.Fatalf("state %s turn %d after %d reads", got.State, got.Turn, reads)
	}
}

// Seen on the real app: a second session in the same folder within seconds is refused with 429.
func TestStartingASessionWaitsOutTheTooSoonRefusal(t *testing.T) {
	srv, _, _ := newLoopRig(t)
	srv.loopCreate = nil
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"sessionId":"s9"}`))
	})
	srv.routes = mux
	id, err := srv.createLoopSession(context.Background(), "/tmp/x", "hi")
	if err != nil || id != "s9" || calls != 3 {
		t.Fatalf("id %q err %v calls %d", id, err, calls)
	}
	calls = -100 // always refused
	if _, err := srv.createLoopSession(context.Background(), "/tmp/x", "hi"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("gave up wrongly: %v", err)
	}
}
