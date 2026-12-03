package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Sleep hides idle, ungrouped sessions, writes an event for each, and Undo
 * restores exactly those. Run against a fake session service (no jcode here).
 */
func TestSleepArchivesIdleSessionsLogsEachAndUndoRestoresThem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	srv.InsightsRoot = &insights.Root{Dir: filepath.Join(home, ".jcode"), Home: home}
	ctx := context.Background()
	now := time.Now()
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	day := 24 * time.Hour

	sums := []sessions.Summary{
		{SessionID: "session_old", Title: "old chat", UpdatedAt: ago(20 * day), State: sessions.StateIdle},
		{SessionID: "session_older", Title: "older chat", UpdatedAt: ago(40 * day), State: sessions.StateIdle},
		{SessionID: "session_recent", Title: "recent", UpdatedAt: ago(2 * day), State: sessions.StateIdle},
		{SessionID: "session_running", Title: "running", UpdatedAt: ago(20 * day), State: sessions.StateRunning},
		{SessionID: "session_asking", Title: "has a question", UpdatedAt: ago(20 * day), State: sessions.StateIdle, Attention: []sessions.AttentionReason{sessions.AttentionError}},
		{SessionID: "session_grouped", Title: "in a group", UpdatedAt: ago(20 * day), State: sessions.StateIdle},
		{SessionID: "session_done", Title: "already archived", UpdatedAt: ago(20 * day), Archived: true},
	}
	g, err := srv.Store.CreateGroup(ctx, "local", "G", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.AssignSession(ctx, "local", "session_grouped", g.ID, nil); err != nil {
		t.Fatal(err)
	}

	archived := map[string]bool{}
	oldSum, oldArc, oldRes := sleepSummaries, sleepArchive, sleepRestore
	t.Cleanup(func() { sleepSummaries, sleepArchive, sleepRestore = oldSum, oldArc, oldRes })
	sleepSummaries = func(*Server, context.Context) ([]sessions.Summary, error) { return sums, nil }
	sleepArchive = func(_ *Server, _ context.Context, id string) error {
		if id == "session_older" {
			return errors.New("jcode refused")
		}
		archived[id] = true
		return nil
	}
	sleepRestore = func(_ *Server, _ context.Context, id string) error { delete(archived, id); return nil }

	// A dry run lists and touches nothing.
	plan, err := srv.SleepRun(ctx, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Archive) != 2 || plan.Archive[0].ID != "session_older" {
		t.Fatalf("plan picked %+v, want session_older then session_old", plan.Archive)
	}
	if len(archived) != 0 {
		t.Fatal("a dry run archived something")
	}

	rep, err := srv.sleepRunAs(ctx, now, false, "nightly")
	if err != nil || rep.Run == "" {
		t.Fatalf("run: %v %+v", err, rep)
	}
	if !archived["session_old"] || len(archived) != 1 {
		t.Fatalf("archived %v, want only session_old", archived)
	}
	if len(rep.Archive) != 1 || rep.Archive[0].ID != "session_old" {
		t.Fatalf("report says %+v", rep.Archive)
	}

	// History: a run row, with its trigger and counts, and an event for each item, the refusal too.
	runs, _ := srv.Store.SleepRuns(ctx, 10)
	if len(runs) != 1 || runs[0].Trigger != "nightly" || runs[0].Archived != 1 || runs[0].Failed != 1 {
		t.Fatalf("history row: %+v", runs)
	}
	evs, _ := srv.Store.SleepEvents(ctx, rep.Run, "session_archived", 0, 50)
	if len(evs) != 2 {
		t.Fatalf("want 2 events, got %+v", evs)
	}
	outcomes := map[string]string{}
	for _, e := range evs {
		outcomes[e.Target] = e.Outcome
	}
	if outcomes["session_old"] != "done" || outcomes["session_older"] != "failed" {
		t.Fatalf("event outcomes: %v", outcomes)
	}
	// The nightly run is also in the audit trail, as the system.
	log, _ := srv.Store.AuditLog(ctx, store.AuditFilter{Area: "sleep"})
	if len(log) != 1 || log[0].Via != "system" || log[0].Outcome != "partial" {
		t.Fatalf("audit: %+v", log)
	}

	// Undo restores what it archived, and says so in the run's events.
	if _, err := srv.SleepUndo(ctx, ""); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if len(archived) != 0 {
		t.Fatalf("undo left %v archived", archived)
	}
	runs, _ = srv.Store.SleepRuns(ctx, 10)
	if runs[0].UndoneAt == "" {
		t.Error("the run is not marked undone")
	}
	evs, _ = srv.Store.SleepEvents(ctx, rep.Run, "session_archived", 0, 50)
	restored := 0
	for _, e := range evs {
		if e.Outcome == "restored" && e.Target == "session_old" {
			restored++
		}
	}
	if restored != 1 {
		t.Fatalf("undo left no restored event: %+v", evs)
	}
}

// A manual run with nothing to do is still in the history.
func TestSleepNothingToDoStillLeavesAHistoryRow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, _ := newTestServer(t)
	srv.InsightsRoot = &insights.Root{Dir: filepath.Join(home, ".jcode"), Home: home}
	oldSum := sleepSummaries
	t.Cleanup(func() { sleepSummaries = oldSum })
	sleepSummaries = func(*Server, context.Context) ([]sessions.Summary, error) { return nil, nil }
	if _, err := srv.SleepRun(context.Background(), time.Now(), false); err != nil {
		t.Fatal(err)
	}
	runs, _ := srv.Store.SleepRuns(context.Background(), 10)
	if len(runs) != 1 || runs[0].Trigger != "manual" || runs[0].Tasks+runs[0].Archived+runs[0].Sessions != 0 {
		t.Fatalf("history: %+v", runs)
	}
}

/**
 * The audit trail: a change leaves a row with who and how, a read does not,
 * a refused or failed change is marked, and no body is kept.
 */
func TestAuditRecordsChangesNotReadsAndNeverBodies(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DISPATCH_HOME", filepath.Join(home, ".dispatch"))
	srv, h := newTestServer(t)
	srv.LocalTrust = true
	srv.InsightsRoot = &insights.Root{Dir: filepath.Join(home, ".jcode"), Home: home}
	ctx := context.Background()

	call := func(method, path, body string) *httptest.ResponseRecorder { return do(h, method, path, "", body) }
	call("GET", "/api/v1/sleep", "")
	call("POST", "/api/v1/sleep/run", `{"dryRun":true,"secret":"hunter2-body"}`)
	call("POST", "/api/v1/diagnostics/typing", `{}`) // a quiet route
	call("POST", "/api/v1/no/such/route", `{}`)

	rows, err := srv.Store.AuditLog(ctx, store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var run, missing *store.AuditEntry
	for i := range rows {
		switch {
		case rows[i].Action == "/sleep/run":
			run = &rows[i]
		case strings.Contains(rows[i].Target, "no/such"):
			missing = &rows[i]
		case rows[i].Area == "diagnostics":
			t.Errorf("a quiet route was logged: %+v", rows[i])
		case rows[i].Action == "/sleep":
			t.Errorf("a read was logged: %+v", rows[i])
		}
	}
	if run == nil || run.Outcome != "ok" || run.Via != "app" || run.Actor == "" || run.Area != "sleep" || run.RequestID == "" {
		t.Fatalf("the change was not recorded properly: %+v", run)
	}
	if missing == nil || missing.Outcome != "failed" {
		t.Fatalf("a failed change should be marked: %+v", missing)
	}
	for _, r := range rows {
		if strings.Contains(r.Detail+r.Target+r.Action, "hunter2") {
			t.Fatalf("a request body leaked into the log: %+v", r)
		}
	}

	// The log is readable through the API, and filtered by area.
	rec := call("GET", "/api/v1/audit?area=sleep", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"/sleep/run"`) || strings.Contains(rec.Body.String(), "no/such") {
		t.Fatalf("audit endpoint: %d %s", rec.Code, rec.Body.String())
	}
}
