package sessions

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

// Pagination is a public contract: the documented maximum must actually be
// returnable. limit=200 previously fell through to the default of 50, so a client
// asking for the largest allowed page silently got the smallest.
func TestListClampsPageSizeRatherThanResetting(t *testing.T) {
	const available = 600

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			list := make([]map[string]any, 0, available)
			for i := 0; i < available; i++ {
				list = append(list, map[string]any{
					"session_id":       fmt.Sprintf("session_%03d", i),
					"status":           "idle",
					"working_dir":      "/work",
					"transcript_bytes": available - i,
				})
			}
			return []map[string]any{{"ev": "sessions", "sessions": list}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cases := []struct {
		name      string
		requested int
		want      int
	}{
		{"zero uses the default", 0, 50},
		{"below the cap is honoured", 120, 120},
		{"at the documented cap is honoured", MaxPageSize, MaxPageSize},
		{"above the cap is clamped, not reset", MaxPageSize + 1000, MaxPageSize},
	}
	for _, tc := range cases {
		page, err := svc.List(ctx, ListOptions{Limit: tc.requested})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(page.Items) != tc.want {
			t.Errorf("%s: limit %d returned %d items, want %d",
				tc.name, tc.requested, len(page.Items), tc.want)
		}
		if page.Total != available {
			t.Errorf("%s: total = %d, want %d", tc.name, page.Total, available)
		}
	}
}

func TestListPaginatesWithACursor(t *testing.T) {
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			list := []map[string]any{}
			for i := 0; i < 5; i++ {
				list = append(list, map[string]any{
					"session_id":       fmt.Sprintf("session_%d", i),
					"status":           "idle",
					"transcript_bytes": 5 - i,
				})
			}
			return []map[string]any{{"ev": "sessions", "sessions": list}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	first, err := svc.List(ctx, ListOptions{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || first.NextCursor == nil {
		t.Fatalf("first page should report more: %+v", first)
	}

	second, err := svc.List(ctx, ListOptions{Limit: 2, Cursor: *first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 2 {
		t.Fatalf("second page = %d items", len(second.Items))
	}
	// The pages must not overlap, or a caller walking the cursor sees duplicates.
	if second.Items[0].SessionID == first.Items[0].SessionID {
		t.Errorf("cursor did not advance: both pages start at %s", first.Items[0].SessionID)
	}
}

// newTestService builds a Service pointed at a mock bridge.
//
// The supervisor is given the mock socket, so Ensure finds it already reachable
// and never launches anything.
func newTestService(t *testing.T, socket string) *Service {
	t.Helper()

	sup := harness.NewSupervisor(harness.SupervisorOptions{
		SocketPath: socket,
		Logger:     quietLogger(),
	})
	svc := NewService(sup, events.NewBus(), quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("start service: %v", err)
	}
	t.Cleanup(svc.Shutdown)
	return svc
}

// The harness sends no timestamp with a session, so creation time is recovered
// from the id. These cases pin down when that is trustworthy and when it is not.
func TestCreatedFromID(t *testing.T) {
	// 1786552523134 is 2026-08-14 in local time; assert on the epoch value rather
	// than a formatted date so the test does not depend on the runner's zone.
	created, ok := createdFromID("session_turkey_1786552523134_af811bcc9e8")
	if !ok {
		t.Fatal("a real jcode id should carry a creation time")
	}
	if created.UnixMilli() != 1786552523134 {
		t.Errorf("got %d, want 1786552523134", created.UnixMilli())
	}

	for _, id := range []string{
		"imported_cc_f6e64ff1-87ae-404d-b13a-10f00ab8e451", // imported, different scheme
		"session_turkey_af811bcc9e8",                       // no timestamp
		"session_turkey_0000000000000_abc",                 // zero
		"session_turkey_1000000000000_abc",                 // 2001, implausible
		"custom-name",                                      // renamed or hand-made
	} {
		if _, ok := createdFromID(id); ok {
			t.Errorf("%q should not yield a creation time", id)
		}
	}
}

// Ordering must put today's work first. Transcript size used to stand in for
// recency, which ranked one long-running old session above everything current.
func TestDefaultSortPrefersNewestOverLargest(t *testing.T) {
	old := time.Now().Add(-30 * 24 * time.Hour)
	recent := time.Now().Add(-10 * time.Minute)

	items := []Summary{
		{SessionID: "big-and-old", TranscriptBytes: 11_000_000, CreatedAt: &old},
		{SessionID: "small-and-new", TranscriptBytes: 1_200, CreatedAt: &recent},
		{SessionID: "no-timestamp", TranscriptBytes: 5_000_000},
	}
	sortSessions(items, "")

	if items[0].SessionID != "small-and-new" {
		t.Errorf("newest should lead, got %q", items[0].SessionID)
	}
	// A session with no recoverable time sorts after those that have one, rather
	// than being promoted by its size.
	if items[2].SessionID != "no-timestamp" {
		t.Errorf("unknown-time session should sort last, got %q", items[2].SessionID)
	}
}

// The active filter exists because jcode keeps every session ever created. It must
// hide the debris without ever hiding something that is doing work.
func TestOnlyActiveHidesEmptyShellsButNeverLiveWork(t *testing.T) {
	items := []Summary{
		{SessionID: "empty", TranscriptBytes: 120},
		{SessionID: "real", TranscriptBytes: 50_000},
		{SessionID: "empty-but-running", TranscriptBytes: 0, State: StateRunning},
		{SessionID: "empty-but-needs-me", TranscriptBytes: 0, Attention: []AttentionReason{"error"}},
		{SessionID: "empty-but-open", TranscriptBytes: 0, Watched: true},
		{SessionID: "empty-but-named", TranscriptBytes: 0, Title: "Keep me"},
		{SessionID: "empty-but-filed", TranscriptBytes: 0, GroupID: "grp_1"},
	}

	kept := filterSessions(items, ListOptions{OnlyActive: true}, nil)
	got := map[string]bool{}
	for _, it := range kept {
		got[it.SessionID] = true
	}

	if got["empty"] {
		t.Error("an unused empty session should be hidden")
	}
	for _, id := range []string{
		"real", "empty-but-running", "empty-but-needs-me",
		"empty-but-open", "empty-but-named", "empty-but-filed",
	} {
		if !got[id] {
			t.Errorf("%q must never be hidden by the active filter", id)
		}
	}

	// Off by request, the debris comes back rather than being unreachable.
	if len(filterSessions(items, ListOptions{OnlyActive: false}, nil)) != len(items) {
		t.Error("with the filter off every session should be listed")
	}
}

// The recency window must never hide work in progress. A long task started days
// ago is exactly what the user is looking for when they open the Manager.
func TestRecencyWindowNeverHidesRunningOrAttentionSessions(t *testing.T) {
	old := time.Now().Add(-30 * 24 * time.Hour)
	recent := time.Now().Add(-1 * time.Hour)

	items := []Summary{
		{SessionID: "old-idle", TranscriptBytes: 9_000, CreatedAt: &old},
		{SessionID: "old-running", TranscriptBytes: 9_000, CreatedAt: &old, State: StateRunning},
		{SessionID: "old-needs-me", TranscriptBytes: 9_000, CreatedAt: &old, Attention: []AttentionReason{"error"}},
		{SessionID: "recent-idle", TranscriptBytes: 9_000, CreatedAt: &recent},
		// No recoverable time: keeping it is the honest choice, since the Manager
		// cannot prove it is old.
		{SessionID: "unknown-age", TranscriptBytes: 9_000},
	}

	kept := map[string]bool{}
	for _, it := range filterSessions(items, ListOptions{SinceHours: 24}, nil) {
		kept[it.SessionID] = true
	}

	if kept["old-idle"] {
		t.Error("an old idle session should fall outside a 24h window")
	}
	for _, id := range []string{"old-running", "old-needs-me", "recent-idle", "unknown-age"} {
		if !kept[id] {
			t.Errorf("%q must survive the recency window", id)
		}
	}
}

// Asking for archived sessions must actually show them. The size and recency
// filters would otherwise hide a small or old archived session, leaving the
// Restore action on its row permanently unreachable.
func TestIncludeArchivedOverridesTheHidingFilters(t *testing.T) {
	old := time.Now().Add(-60 * 24 * time.Hour)
	items := []Summary{
		{SessionID: "tiny-old-archived", TranscriptBytes: 300, Archived: true, CreatedAt: &old},
		{SessionID: "tiny-old-live", TranscriptBytes: 300, CreatedAt: &old},
	}

	kept := filterSessions(items, ListOptions{OnlyActive: true, SinceHours: 24, IncludeArchived: true}, nil)
	if len(kept) != 1 || kept[0].SessionID != "tiny-old-archived" {
		t.Fatalf("expected only the archived session, got %+v", kept)
	}

	// Without the flag it stays hidden, so the default view is unchanged.
	if len(filterSessions(items, ListOptions{OnlyActive: true, SinceHours: 24}, nil)) != 0 {
		t.Error("neither session should appear in the default view")
	}
}

// Hiding sessions that were never used is the difference between a usable list
// and 1,358 rows. Getting it wrong in the other direction hides someone's work,
// so these pin both sides.
func TestOnlyActiveHidesArtefactsByTranscriptShapeNotSize(t *testing.T) {
	items := []Summary{
		// A large artefact. Size alone would have shown it: the largest on this
		// machine is 4,577 bytes, well past the old 2,000-byte threshold.
		{SessionID: "artefact", TranscriptBytes: 4577, State: StateIdle},
		// A small but genuine session. Size alone would have hidden it: the
		// smallest real one here is 1,358 bytes.
		{SessionID: "real", TranscriptBytes: 1358, State: StateIdle},
	}
	started := func(id string) insights.SessionUse {
		return insights.SessionUse{Started: id == "real", Known: true}
	}

	kept := filterSessions(items, ListOptions{OnlyActive: true}, started)
	if len(kept) != 1 || kept[0].SessionID != "real" {
		t.Fatalf("kept %+v, want only the session that was actually used", kept)
	}
}

// A session doing something is never hidden, whatever its transcript says.
func TestOnlyActiveNeverHidesALiveSession(t *testing.T) {
	items := []Summary{
		{SessionID: "running", TranscriptBytes: 10, State: StateRunning},
		{SessionID: "needs-me", TranscriptBytes: 10, State: StateIdle, Attention: []AttentionReason{AttentionWaiting}},
		{SessionID: "watched", TranscriptBytes: 10, State: StateIdle, Watched: true},
		{SessionID: "named", TranscriptBytes: 10, State: StateIdle, DisplayName: "My work"},
	}
	// Every one classified as never used, which must not be enough to hide them.
	started := func(string) insights.SessionUse {
		return insights.SessionUse{Started: false, Known: true}
	}

	if kept := filterSessions(items, ListOptions{OnlyActive: true}, started); len(kept) != len(items) {
		t.Fatalf("kept %d of %d; a live or named session must never be hidden", len(kept), len(items))
	}
}

// An unreadable transcript is not evidence that a session was never used, so the
// size fallback decides and errs towards showing it.
func TestUnreadableTranscriptFallsBackToSize(t *testing.T) {
	items := []Summary{
		{SessionID: "big", TranscriptBytes: EmptyTranscriptBytes + 1, State: StateIdle},
		{SessionID: "tiny", TranscriptBytes: 10, State: StateIdle},
	}
	unknown := func(string) insights.SessionUse { return insights.SessionUse{} }

	kept := filterSessions(items, ListOptions{OnlyActive: true}, unknown)
	if len(kept) != 1 || kept[0].SessionID != "big" {
		t.Fatalf("kept %+v, want the size fallback to keep the larger one", kept)
	}
}

// The reported bug, at the level the browser sees it: a session generating in a
// terminal window was listed as idle.
//
// The bridge reports "idle" for every session it has ever seen, so the list
// frame's status can never produce a running session on its own. Recency of
// writes is the signal, and the state it produces must be labelled as inferred
// so the UI can say how it knows.
func TestListInfersRunningFromRecentWrites(t *testing.T) {
	now := time.Now()
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{
				{
					// Generating right now, but the bridge still says idle.
					"session_id": "session_live_1786552523134_aaaaaaaaaaa",
					"status":     "idle", "working_dir": "/work", "transcript_bytes": 9000,
					"updated_at_ms": now.Add(-3 * time.Second).UnixMilli(),
					// Deliberately stale: the user's last turn was an hour ago,
					// which is why last_active_at_ms must not be the signal.
					"last_active_at_ms": now.Add(-time.Hour).UnixMilli(),
				},
				{
					"session_id": "session_old_1786552523135_bbbbbbbbbbb",
					"status":     "idle", "working_dir": "/work", "transcript_bytes": 9000,
					"updated_at_ms": now.Add(-6 * time.Hour).UnixMilli(),
				},
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	page, err := svc.List(ctx, ListOptions{Limit: 50})
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	byID := map[string]Summary{}
	for _, item := range page.Items {
		byID[item.SessionID] = item
	}

	live, ok := byID["session_live_1786552523134_aaaaaaaaaaa"]
	if !ok {
		t.Fatal("the live session is missing from the list")
	}
	if live.State != StateRunning {
		t.Errorf("live session state = %q, want RUNNING (it was written to 3s ago)", live.State)
	}
	if live.StateSource != StateSourceInferred {
		t.Errorf("state source = %q, want INFERRED: this was deduced, not observed", live.StateSource)
	}
	if live.UpdatedAt == nil {
		t.Error("updatedAt was dropped; the UI cannot say how fresh the state is")
	}

	old := byID["session_old_1786552523135_bbbbbbbbbbb"]
	if old.State == StateRunning {
		t.Error("a session last written 6 hours ago must not be running")
	}
	if old.StateSource != StateSourceObserved {
		t.Errorf("idle state source = %q, want OBSERVED", old.StateSource)
	}
}

// A deep link must resolve regardless of where the session falls in the list.
//
// The single-session lookup used to ask List for 1,000 items and search the
// page it got back. MaxPageSize clamps that to 500, so on a machine with 1,500
// sessions any URL for a session outside the first page answered 404 while the
// harness knew about it perfectly well.
func TestSummaryForFindsASessionBeyondAPage(t *testing.T) {
	const total = MaxPageSize * 3
	// Last in the list, and with the smallest transcript, so it sorts to the end
	// under every ordering the sidebar offers.
	const wanted = "session_needle_1780000000000_ffffffffff0"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			list := make([]map[string]any, 0, total+1)
			for i := 0; i < total; i++ {
				list = append(list, map[string]any{
					"session_id":       fmt.Sprintf("session_bulk_17865525%05d_aaaaaaaaaaa", i),
					"status":           "idle",
					"working_dir":      "/work",
					"transcript_bytes": 100000 + total - i,
				})
			}
			list = append(list, map[string]any{
				"session_id": wanted, "status": "idle",
				"working_dir": "/work/needle", "transcript_bytes": 1233,
			})
			return []map[string]any{{"ev": "sessions", "sessions": list}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// It is genuinely outside the largest page the API will return, which is the
	// condition that used to make it unreachable.
	page, err := svc.List(ctx, ListOptions{Limit: MaxPageSize})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, item := range page.Items {
		if item.SessionID == wanted {
			t.Fatal("the fixture no longer reproduces the bug: the session is inside the first page")
		}
	}

	summary, found, err := svc.SummaryFor(ctx, wanted)
	if err != nil {
		t.Fatalf("SummaryFor: %v", err)
	}
	if !found {
		t.Fatal("a session the harness reports was not found by id; a deep link to it would 404")
	}
	if summary.WorkingDir != "/work/needle" {
		t.Errorf("working dir = %q, want the needle's own", summary.WorkingDir)
	}
}

// An id nobody has heard of is still absent, so a genuine 404 stays a 404.
func TestSummaryForReportsAnUnknownSession(t *testing.T) {
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{
				{"session_id": "session_real_1786552523134_aaaaaaaaaaa", "status": "idle"},
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, found, err := svc.SummaryFor(ctx, "session_ghost_1786552523134_bbbbbbbbbbb"); err != nil {
		t.Fatalf("SummaryFor: %v", err)
	} else if found {
		t.Error("an unknown id must not resolve")
	}
}

// Opening a session that is already mid-turn must not say Idle.
//
// The reported bug had two halves and this is the second: the sidebar said
// running while the session's own page said Idle. The attach reply carries the
// same stubbed "idle" as everything else, so the watcher opened at Idle and
// stayed there until the next frame arrived, which for a long tool call is
// minutes.
//
// The evidence has to be read before attaching, because attaching writes to the
// session and moves updated_at_ms to now. The mock reproduces exactly that: the
// list reports a session written to seconds ago, and the attach reply reports
// "now" with the same stubbed status.
func TestOpenSeesASessionThatWasAlreadyRunning(t *testing.T) {
	const sessionID = "session_live_1786552523134_aaaaaaaaaaa"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"transcript_bytes": 90000,
				// Generating right now.
				"updated_at_ms": time.Now().Add(-4 * time.Second).UnixMilli(),
			}}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				// Attaching wrote to the session, so this is "now" regardless of
				// what the session was doing. Verified against the live bridge.
				"updated_at_ms": time.Now().UnixMilli(),
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	w, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer w.Stop()

	if got := w.Snapshot().State; got != StateRunning {
		t.Errorf("state on open = %q, want RUNNING: the list already knew it was working", got)
	}
}

// The same path must not invent activity for a session that is merely open.
//
// This is the failure mode of reading the attach reply's own timestamp, which
// is always "now": every session would look busy the moment it was opened.
func TestOpenDoesNotInventRunningForAnIdleSession(t *testing.T) {
	const sessionID = "session_calm_1786552523134_bbbbbbbbbbb"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"transcript_bytes": 90000,
				// Untouched for hours.
				"updated_at_ms": time.Now().Add(-6 * time.Hour).UnixMilli(),
			}}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"updated_at_ms": time.Now().UnixMilli(),
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	w, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer w.Stop()

	if got := w.Snapshot().State; got == StateRunning {
		t.Error("a session last written to six hours ago must not open as RUNNING")
	}
}

// The attach acknowledgement must not undo the running state it follows.
//
// Observed live, and the reason the previous fix looked like it did nothing:
// the seed was applied correctly, and roughly a millisecond later the bridge's
// `session_status: "attached"` normalized to IDLE and overwrote it. The mock
// reproduces the whole sequence, which is the only way to catch an ordering bug
// like this: each half was individually correct.
func TestOpenSurvivesTheAttachAcknowledgement(t *testing.T) {
	const sessionID = "session_live_1786552523134_ccccccccccc"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"transcript_bytes": 90000,
				"updated_at_ms":    time.Now().Add(-3 * time.Second).UnixMilli(),
			}}}}
		case "attach_session":
			return []map[string]any{
				{"ev": "attached", "session": map[string]any{
					"session_id": sessionID, "status": "idle", "working_dir": "/work",
					"updated_at_ms": time.Now().UnixMilli(),
				}},
				// Exactly what the live bridge sends next.
				{"ev": "session_status", "session_id": sessionID, "status": "attached", "__event": true},
			}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	w, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer w.Stop()

	// Give the acknowledgement time to arrive and do its damage.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if w.Snapshot().State != StateRunning {
			t.Fatalf("state fell to %q: the attach acknowledgement overwrote the running state",
				w.Snapshot().State)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Opening a session must not make it look like it is working.
//
// Reported: sessions showed as running that plainly were not. The cause was the
// Manager reading its own footprints. Attaching writes to a session, jcode moves
// updated_at_ms to now, and running state is inferred from exactly that
// timestamp, so opening anything marked it RUNNING for the length of the window
// afterwards.
func TestOpeningASessionDoesNotMakeItLookBusy(t *testing.T) {
	const sessionID = "session_quiet_1786552523134_ddddddddddd"
	var attachedAt atomic.Int64

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			// Before the attach it is hours old. After, it holds the instant of
			// the attach and stays there: verified against the live bridge, whose
			// updated_at_ms froze at the attach and did not move over 12 seconds
			// of polling. An earlier version of this mock returned time.Now() on
			// every list, which is not what jcode does and made the fixture
			// unfalsifiable.
			updated := time.Now().Add(-6 * time.Hour).UnixMilli()
			if at := attachedAt.Load(); at != 0 {
				updated = at
			}
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"transcript_bytes": 90000, "updated_at_ms": updated,
			}}}}
		case "attach_session":
			now := time.Now().UnixMilli()
			attachedAt.Store(now)
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"updated_at_ms": now,
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	w, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Closed, so the list has to fall back to inference rather than the watcher.
	w.Stop()
	svc.Close(sessionID)

	page, err := svc.List(ctx, ListOptions{Limit: 50})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, item := range page.Items {
		if item.SessionID != sessionID {
			continue
		}
		if item.State == StateRunning {
			t.Fatalf("a session nobody is running reports %q: the Manager read its own attach as activity",
				item.State)
		}
		return
	}
	t.Fatal("the session vanished from the list")
}

// The suppression must not hide a session that really did start working after
// the Manager attached to it, which is the case the whole inference exists for.
func TestActivityAfterOurAttachIsStillSeen(t *testing.T) {
	const sessionID = "session_busy_1786552523134_eeeeeeeeeee"
	var generating atomic.Bool

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			updated := time.Now().Add(-6 * time.Hour).UnixMilli()
			if generating.Load() {
				// The agent started generating after our attach, so the timestamp
				// has moved past our footprint and is no longer ours.
				updated = time.Now().UnixMilli()
			}
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
				"transcript_bytes": 90000, "updated_at_ms": updated,
			}}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work",
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	w, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	w.Stop()
	svc.Close(sessionID)

	// Our attach is now several seconds in the past, and the session has been
	// written to since.
	time.Sleep(2500 * time.Millisecond)
	generating.Store(true)

	page, err := svc.List(ctx, ListOptions{Limit: 50})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, item := range page.Items {
		if item.SessionID == sessionID {
			if item.State != StateRunning {
				t.Errorf("state = %q, want RUNNING: this write was the agent, not us", item.State)
			}
			return
		}
	}
	t.Fatal("the session vanished from the list")
}

// A session created weeks ago but worked in today belongs in "the last 3 days".
//
// Reported against the running Manager: a session whose id timestamp was 17 days
// old, and whose file had been written minutes earlier, was missing from the
// 3-day filter. The window was measured from the id, which records when the
// session was born, not when it was last touched. "Last 3 days" asks what you
// have been working on, and a session you return to was being hidden by its own
// birthday.
func TestRecencyUsesLastActivityNotCreation(t *testing.T) {
	old := time.Now().Add(-17 * 24 * time.Hour)
	fresh := time.Now().Add(-30 * time.Minute)
	stale := time.Now().Add(-10 * 24 * time.Hour)

	items := []Summary{
		// The reported case: born long ago, used today.
		{SessionID: "returned-to", TranscriptBytes: 9_000, CreatedAt: &old, UpdatedAt: &fresh},
		// Born long ago and untouched since: still correctly hidden.
		{SessionID: "abandoned", TranscriptBytes: 9_000, CreatedAt: &old, UpdatedAt: &stale},
		// Born recently, so a missing UpdatedAt must fall back to creation rather
		// than dropping the session or keeping it forever.
		{SessionID: "no-update-recent", TranscriptBytes: 9_000, CreatedAt: &fresh},
		{SessionID: "no-update-old", TranscriptBytes: 9_000, CreatedAt: &old},
	}

	kept := map[string]bool{}
	for _, it := range filterSessions(items, ListOptions{SinceHours: 72}, nil) {
		kept[it.SessionID] = true
	}

	if !kept["returned-to"] {
		t.Error("a session worked in 30 minutes ago must appear in a 3-day window, whatever its age")
	}
	if kept["abandoned"] {
		t.Error("a session untouched for 10 days should stay outside a 3-day window")
	}
	if !kept["no-update-recent"] {
		t.Error("with no UpdatedAt the creation time should decide, and it is recent")
	}
	if kept["no-update-old"] {
		t.Error("with no UpdatedAt an old creation time should still fall outside the window")
	}
}

// Re-opening a session that has already finished must not report it as running.
//
// Every attach writes to the session, so jcode's updated_at_ms moves to now.
// Open a finished session, close it, open it again, and the second attach found
// the *first* attach's footprint sitting there freshly dated and seeded RUNNING
// from it. A probe session that answered "ok" and stopped showed as running for
// a minute and a half after every reconnect, with zero tokens and no events.
func TestReopeningAFinishedSessionIsNotRunning(t *testing.T) {
	const sessionID = "s1"
	// The bridge reports a session whose last write is right now, which is what
	// our own previous attach leaves behind. It sends no frames after attaching,
	// because the agent is done.
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []any{map[string]any{
				"session_id":    sessionID,
				"status":        "idle",
				"updated_at_ms": time.Now().UnixMilli(),
			}}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle",
			}}}
		}
		return nil
	})

	svc := newTestService(t, socket)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// First open: nothing has touched it yet, so this is a genuine reading.
	first, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	first.Stop()
	svc.Close(sessionID)

	// Second open: the only recent write is the one we just made.
	second, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer svc.Close(sessionID)

	if got := second.Snapshot().State; got == StateRunning {
		t.Errorf("state after reopening = %q, want IDLE: the only recent write was our own attach", got)
	}
}

// A session mid-tool-call must stay RUNNING.
//
// The transcript rule that stops a finished session looking busy nearly broke
// the case it exists to serve. Its first threshold was RunningWindow, 90
// seconds, and a real session generating right then had gone 115 seconds
// without writing a message while jcode kept advancing its updated_at: a long
// tool call produces writes with no message behind them. The rule suppressed
// it, so the one session actually working showed as idle.
func TestALongToolCallStillCountsAsRunning(t *testing.T) {
	svc := &Service{}

	lastTurn := time.Now().Add(-3 * time.Minute)
	// jcode says it was written to a moment ago, which is what a tool call in
	// flight looks like.
	updatedAt := time.Now().UnixMilli()

	if got := time.UnixMilli(updatedAt).Sub(lastTurn); got <= RunningWindow {
		t.Fatalf("test setup is not exercising the bug: gap %v is inside RunningWindow", got)
	}
	if time.UnixMilli(updatedAt).Sub(lastTurn) > finishedGap {
		t.Errorf("a 3-minute gap counts as finished; finishedGap (%v) is too tight for a long tool call", finishedGap)
	}
	_ = svc

	// And the other side: bookkeeping writes on a session that stopped half an
	// hour ago must still be recognised.
	stale := time.Now().Add(-35 * time.Minute)
	if time.UnixMilli(updatedAt).Sub(stale) <= finishedGap {
		t.Errorf("a 35-minute gap does not count as finished; finishedGap (%v) is too wide", finishedGap)
	}
}

// A missing jcode must be remembered, not just returned.
//
// The Manager keeps serving without jcode so onboarding can explain the
// situation, and the screen it shows depends on telling "not installed" apart
// from a bridge that merely could not be reached.
func TestStartRemembersAMissingJcode(t *testing.T) {
	sup := harness.NewSupervisor(harness.SupervisorOptions{
		SocketPath: filepath.Join(t.TempDir(), "absent.sock"),
		Binary:     "definitely-not-a-real-binary-xyz",
		Logger:     quietLogger(),
	})
	svc := NewService(sup, events.NewBus(), quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := svc.Start(ctx); err == nil {
		t.Fatal("expected Start to fail without jcode")
	}
	if !errors.Is(svc.StartError(), harness.ErrJcodeNotInstalled) {
		t.Errorf("StartError = %v, want ErrJcodeNotInstalled", svc.StartError())
	}
	// The service itself must stay usable: every read has to answer rather than
	// panic, because the API is still serving.
	if state := svc.ServerInfo().ConnectionState; state != "DISCONNECTED" {
		t.Errorf("connectionState = %q, want DISCONNECTED", state)
	}
	if version := svc.ServerInfo().JcodeVersion; version != "" {
		t.Errorf("jcodeVersion = %q, want empty when the binary is absent", version)
	}
}

// Reconnect is what a "Recheck" button drives, so it must clear the remembered
// failure once jcode is reachable, not only set it.
func TestReconnectClearsTheStartError(t *testing.T) {
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		return nil
	})

	sup := harness.NewSupervisor(harness.SupervisorOptions{
		SocketPath: socket,
		Binary:     "definitely-not-a-real-binary-xyz",
		Logger:     quietLogger(),
	})
	svc := NewService(sup, events.NewBus(), quietLogger())
	t.Cleanup(svc.Shutdown)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// The bridge is already listening, so Ensure never needs the binary: this is
	// the ordinary case of a jcode the user started themselves.
	if err := svc.Reconnect(ctx); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if svc.StartError() != nil {
		t.Errorf("StartError = %v, want nil after a successful reconnect", svc.StartError())
	}
	if state := svc.ServerInfo().ConnectionState; state != "CONNECTED" {
		t.Errorf("connectionState = %q, want CONNECTED", state)
	}
}

// A session this Manager just created has no folder in jcode's list yet. The page said "No folder reported" until the
// first turn; the folder it was created in is the answer in the meantime.
func TestSummaryFallsBackToTheFolderItWasCreatedIn(t *testing.T) {
	svc := &Service{createdDirs: map[string]string{"s1": "/work/here"}}
	if got := svc.summarize(harness.SessionInfo{SessionID: "s1"}).WorkingDir; got != "/work/here" {
		t.Fatalf("working dir = %q", got)
	}
	if got := svc.summarize(harness.SessionInfo{SessionID: "s1", WorkingDir: "/jcode/said"}).WorkingDir; got != "/jcode/said" {
		t.Fatalf("jcode's own answer must win, got %q", got)
	}
}
