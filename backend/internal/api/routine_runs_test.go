package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type runsReply struct {
	Runs []struct {
		ID, RoutineID, ItemID, Subject, State, Note, StartedAt, FinishedAt, RoutineName, AgentSession string
	} `json:"runs"`
	Total int `json:"total"`
}

func getRuns(t *testing.T, h http.Handler, query string) runsReply {
	t.Helper()
	res := do(h, "GET", "/api/v1/routines/runs"+query, "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("runs%s = %d %s", query, res.Code, res.Body)
	}
	var out runsReply
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The executions list: newest first, filterable by routine and by how it ended, paged, with names filled in, and
// a deleted routine's runs are kept (the history is a record of what happened).
func TestRoutineExecutionsList(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	a, _ := srv.Store.SaveRoutine(ctx, store.Routine{Name: "PR review", Space: "HDFC", AgentSession: "s-a", AgentTitle: "A", Instruction: "x", Enabled: true})
	b, _ := srv.Store.SaveRoutine(ctx, store.Routine{Name: "Kit follow-up", Space: "RBI", AgentSession: "s-b", AgentTitle: "B", Instruction: "x", Enabled: true})
	mk := func(rid, item, subject, state, note string) {
		run, ok, err := srv.Store.StartRoutineRun(ctx, rid, item, subject)
		if err != nil || !ok {
			t.Fatalf("start %s: %v %v", item, ok, err)
		}
		if state != store.RunRunning {
			_ = srv.Store.FinishRoutineRun(ctx, run.ID, state, note)
		}
		time.Sleep(3 * time.Millisecond) // distinct start times: the order is what is under test
	}
	mk(a.ID, "i1", "PR 520", store.RunReported, "reported")
	mk(b.ID, "i2", "Kit for Ravi", store.RunDraftReady, "")
	mk(a.ID, "i3", "PR 521", store.RunFailed, "could not reach the agent")
	mk(a.ID, "i4", "PR 522", store.RunRunning, "")

	all := getRuns(t, h, "")
	if all.Total != 4 || len(all.Runs) != 4 {
		t.Fatalf("all: total %d, %d rows", all.Total, len(all.Runs))
	}
	// Newest first.
	if all.Runs[0].Subject != "PR 522" || all.Runs[3].Subject != "PR 520" {
		t.Fatalf("not newest first: %v %v", all.Runs[0].Subject, all.Runs[3].Subject)
	}
	// Names and the agent come from the routine, so the list needs no second lookup.
	// Order is PR 522, PR 521, Kit for Ravi, PR 520.
	if all.Runs[0].RoutineName != "PR review" || all.Runs[0].AgentSession != "s-a" || all.Runs[2].RoutineName != "Kit follow-up" || all.Runs[2].AgentSession != "s-b" {
		t.Fatalf("names not filled in: %+v", all.Runs)
	}
	// Notes survive (they are sealed at rest) and a running one has no finish time.
	if all.Runs[1].Note != "could not reach the agent" {
		t.Fatalf("a note was lost: %+v", all.Runs[1])
	}
	if all.Runs[0].FinishedAt != "" || all.Runs[3].FinishedAt == "" {
		t.Fatalf("finish times wrong: running=%q done=%q", all.Runs[0].FinishedAt, all.Runs[3].FinishedAt)
	}

	// By routine, by state, and both.
	if r := getRuns(t, h, "?routine="+b.ID); r.Total != 1 || r.Runs[0].Subject != "Kit for Ravi" {
		t.Fatalf("by routine: %+v", r)
	}
	if r := getRuns(t, h, "?state=failed"); r.Total != 1 || r.Runs[0].Subject != "PR 521" {
		t.Fatalf("by state: %+v", r)
	}
	if r := getRuns(t, h, "?routine="+a.ID+"&state=reported"); r.Total != 1 || r.Runs[0].Subject != "PR 520" {
		t.Fatalf("both: %+v", r)
	}
	if r := getRuns(t, h, "?routine="+b.ID+"&state=failed"); r.Total != 0 || len(r.Runs) != 0 {
		t.Fatalf("no such run should be empty, not an error: %+v", r)
	}

	// Paging: total stays the whole count while rows are a page.
	p1 := getRuns(t, h, "?limit=3")
	p2 := getRuns(t, h, "?limit=3&offset=3")
	if p1.Total != 4 || len(p1.Runs) != 3 || len(p2.Runs) != 1 || p2.Runs[0].Subject != "PR 520" {
		t.Fatalf("paging: %d/%d rows, last %v", len(p1.Runs), len(p2.Runs), p2.Runs)
	}
	// A silly limit is clamped, not an error and not unbounded.
	if r := getRuns(t, h, "?limit=100000"); len(r.Runs) != 4 {
		t.Fatalf("clamped limit lost rows: %d", len(r.Runs))
	}

	// Deleting a routine keeps its history, shown without a name.
	if err := srv.Store.DeleteRoutine(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	after := getRuns(t, h, "")
	if after.Total != 4 {
		t.Fatalf("deleting a routine erased %d runs of history", 4-after.Total)
	}
	if after.Runs[0].RoutineName != "" {
		t.Fatalf("a deleted routine's name came back: %q", after.Runs[0].RoutineName)
	}
}
