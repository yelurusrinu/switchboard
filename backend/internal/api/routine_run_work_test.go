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
 * A message shows how its routine is going and links to the work: each run remembers the agent session that took the
 * message (and the loop, for a loop routine), and the start answers with the run so the card needs no second look.
 */

func runsFor(t *testing.T, h http.Handler, tok, item string) []store.RoutineRun {
	t.Helper()
	res := do(h, "GET", "/api/v1/inbox/items/"+item+"/routine/runs", tok, "")
	if res.Code != http.StatusOK {
		t.Fatalf("runs: %d %s", res.Code, res.Body.String())
	}
	var out struct{ Runs []store.RoutineRun }
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Runs
}

func TestStartAnswersWithTheRunAndItsAgentSession(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Name: "Kit problems", Description: "a kit problem", AgentSession: "session_kit_1", AgentTitle: "Kit agent", Instruction: "draft", Enabled: true})
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit stuck", Sender: "M", ExternalID: "m1", SourceTime: time.Now(), FullContent: "kit"}}, false)
	h := g.srv.Routes(nil)
	tok := adminToken(t, g.srv)

	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/routine/start", tok, `{"routineId":"`+kit.ID+`"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	var got struct {
		Started bool
		Run     *store.RoutineRun
	}
	_ = json.Unmarshal(res.Body.Bytes(), &got)
	if !got.Started || got.Run == nil || got.Run.State != store.RunRunning || got.Run.SessionID != "session_kit_1" || got.Run.LoopID != "" {
		t.Fatalf("the start did not say where the work is: %+v", got.Run)
	}

	// The message's runs say the same, with the routine's name, and the second start is still refused.
	runs := runsFor(t, h, tok, "gmail-thread-T1")
	if len(runs) != 1 || runs[0].RoutineName != "Kit problems" || runs[0].SessionID != "session_kit_1" || runs[0].State != store.RunRunning {
		t.Fatalf("runs: %+v", runs)
	}
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-T1/routine/start", tok, `{"routineId":"`+kit.ID+`"}`); res.Code != http.StatusConflict {
		t.Errorf("a second start of the same routine on the same message: %d", res.Code)
	}
	// Nothing for a message no routine took.
	if other := runsFor(t, h, tok, "gmail-thread-NONE"); len(other) != 0 {
		t.Errorf("runs for a message no routine took: %+v", other)
	}
}

func TestALoopRoutineRunRemembersTheLoopAndItsFirstAgent(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	g.srv.loopCreate = func(context.Context, string, string) (string, error) { return "session_loop_first", nil }
	rt, err := g.srv.Store.SaveRoutine(ctx, store.Routine{Name: "Review loop", Space: "HDFC", Issue: "x", Action: store.RoutineLoop, Enabled: true,
		Loop: &store.RoutineLoopSpec{Workdir: "/tmp/w", Roles: []store.LoopRole{{Name: "Drafter"}, {Name: "Checker"}}}})
	if err != nil {
		t.Fatal(err)
	}
	g.file(t, "gmail-thread-T1", "HDFC", "x")
	g.srv.sweepRoutines(ctx)
	h := g.srv.Routes(nil)
	runs := runsFor(t, h, adminToken(t, g.srv), "gmail-thread-T1")
	loops, _ := g.srv.Store.Loops(ctx)
	if len(runs) != 1 || len(loops) != 1 || runs[0].RoutineID != rt.ID || runs[0].LoopID != loops[0].ID || runs[0].SessionID != "session_loop_first" {
		t.Fatalf("runs %+v loops %+v", runs, loops)
	}
}

// A run made before runs remembered their agent still links to the routine's own agent.
func TestAnOlderRunFallsBackToTheRoutinesAgent(t *testing.T) {
	g := newRoutineRig(t)
	ctx := context.Background()
	kit, _ := g.srv.Store.SaveRoutine(ctx, store.Routine{Name: "Kit", Description: "kit", AgentSession: "session_old_agent", AgentTitle: "Kit", Instruction: "draft", Enabled: true})
	_, _, _ = g.srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{{ID: "gmail-thread-T1", Title: "Kit", Sender: "M", ExternalID: "m1", SourceTime: time.Now(), FullContent: "kit"}}, false)
	if _, _, err := g.srv.Store.StartRoutineRun(ctx, kit.ID, "gmail-thread-T1", "Kit"); err != nil { // no session recorded
		t.Fatal(err)
	}
	runs := runsFor(t, g.srv.Routes(nil), adminToken(t, g.srv), "gmail-thread-T1")
	if len(runs) != 1 || runs[0].SessionID != "session_old_agent" || !strings.Contains(runs[0].RoutineName, "Kit") {
		t.Fatalf("%+v", runs)
	}
}
