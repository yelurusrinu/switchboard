package api

/**
 * Sleep: the nightly tidy-up (docs/PLAN-sleep.md).
 *
 * Step 1 settles two kinds of clutter, with rules that need no model:
 *
 *   - Tasks the agents left open long ago. A plan or page task that nobody has
 *     touched for a fortnight, in a session that is not running, is closed
 *     ("no longer needed", closed_by "sleep"). A person's own tasks and
 *     anything they decided are never touched.
 *   - The pet's one-shot sessions. Every background job of the pet starts a
 *     fresh jcode session in the pet folder, thousands of them. Those older
 *     than a few days (and not the chat session in use) are MOVED to a
 *     quarantine folder, never deleted. Empty sessions go the same way.
 *
 * Every run writes a manifest next to what it moved, so Undo puts it all
 * back. Quarantined runs are removed for good only after 30 days. A dry run
 * does the same sums and changes nothing.
 */

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

const (
	sleepTaskStale     = 14 * 24 * time.Hour
	sleepPetSessionAge = 3 * 24 * time.Hour
	sleepEmptyAge      = 7 * 24 * time.Hour
	sleepIdleArchive   = 7 * 24 * time.Hour
	sleepKeepRuns      = 30 * 24 * time.Hour
	sleepClosedBy      = "sleep"
	sleepLastKey       = "sleep.last"
	sleepEnabledKey    = "sleep.enabled"
	sleepCheckedKey    = "sleep.checked"
	sleepQuarantineDir = "sleep-quarantine"
)

var sleepMu sync.Mutex

// memoryVerifyHook lets a test break something between the apply and its check.
var memoryVerifyHook func()

type sleepTaskPick struct {
	ID      string `json:"id"`
	Session string `json:"sessionId"`
	Title   string `json:"title"`
	Idle    int    `json:"idleDays"`
}

// sleepArchivePick is a real session that has gone quiet and is outside every
// group: Sleep hides it (archives it), which Undo reverses.
type sleepArchivePick struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	IdleDays int    `json:"idleDays"`
}

type sleepSessionPick struct {
	ID     string `json:"id"`
	Reason string `json:"reason"` // "pet" or "empty"
	Bytes  int64  `json:"bytes"`
}

type SleepMemory struct {
	Total    int                      `json:"total"`
	Junk     int                      `json:"junk"`
	Dups     int                      `json:"duplicates"`
	Refused  int                      `json:"refused"`
	Replaced int                      `json:"superseded"`
	Examples []insights.MemoryRemoval `json:"examples"`
	Flagged  []insights.MemoryFlag    `json:"flagged"`
	Skipped  []string                 `json:"skippedFiles,omitempty"`
	plan     *insights.MemoryPlan
}

// SleepReport is what a run did (or, for a dry run, would do).
type SleepReport struct {
	Run      string             `json:"run"`
	At       time.Time          `json:"at"`
	DryRun   bool               `json:"dryRun"`
	Undone   bool               `json:"undone,omitempty"`
	Tasks    []sleepTaskPick    `json:"tasks"`
	Sessions []sleepSessionPick `json:"sessions"`
	// Archive: idle, ungrouped sessions hidden from the list (not moved).
	Archive []sleepArchivePick `json:"archive"`
	Bytes   int64              `json:"bytes"`
	// Memory is what the memory pass removed (or would): counts by reason, a
	// few examples, and what it only flagged for you.
	Memory *SleepMemory `json:"memory,omitempty"`
	Purged int          `json:"purgedRuns,omitempty"`
}

func (s *Server) sleepQuarantineRoot() string {
	return filepath.Join(s.insightsRoot().Dir, sleepQuarantineDir)
}

// sleepPetDirs are the folders the pet's sessions run in, today's and the
// old one (see AssistantDir), cleaned so they compare equal.
func sleepPetDirs() map[string]bool {
	out := map[string]bool{filepath.Clean(AssistantDir()): true}
	if old := legacyAssistantDir(); old != "" {
		out[filepath.Clean(old)] = true
	}
	return out
}

// sleepDisposableAge is how long a session in a throwaway folder is left
// before Sleep moves it: a day, since nobody comes back to these.
const sleepDisposableAge = 24 * time.Hour

/*
 * sleepDisposableDir says a session's working folder is a throwaway one: a
 * test's temp folder, a pet folder inside the scratch area (an isolated test
 * server's), or a system temp folder. Never a real project, and never the
 * rest of the scratch area, where agents do real work.
 */
func sleepDisposableDir(dir string) bool {
	d := filepath.ToSlash(filepath.Clean(dir))
	if d == "" || d == "." || d == "/" {
		return false
	}
	if strings.Contains(d, "/dispatch-api-test-") || strings.Contains(d, "/jcode-manager-api-") {
		return true
	}
	for _, tmp := range []string{"/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/"} {
		if strings.HasPrefix(d+"/", tmp) {
			return true
		}
	}
	// This machine's own temp folder (%TEMP% on Windows, whose paths look nothing like the above).
	// Windows only: on macOS the temp folder can be the person's scratch area (~/.jcode/scratch), where agents do real work.
	if runtime.GOOS == "windows" {
		if t := strings.TrimRight(filepath.ToSlash(filepath.Clean(os.TempDir())), "/"); t != "" && t != "." && strings.HasPrefix(strings.ToLower(d+"/"), strings.ToLower(t)+"/") {
			return true
		}
	}
	// A pet folder inside the scratch area: ".../scratch/<x>/home/pet" or ".../dispatch-home/pet".
	if strings.Contains(d, "/scratch/") && (strings.HasSuffix(d, "/home/pet") || strings.HasSuffix(d, "/dispatch-home/pet")) {
		return true
	}
	return false
}

// How Sleep lists, archives and restores sessions: the real service in use,
// swapped in tests (which have no jcode to ask).
var (
	sleepSummaries = func(s *Server, ctx context.Context) ([]sessions.Summary, error) {
		if s.Sessions == nil {
			return nil, errors.New("no session service")
		}
		// The list the person sees: sessions that were never really used are already out of it (OnlyActive), so
		// hiding them would change nothing they can see and only make Undo huge. Archived ones are left out too.
		res, err := s.Sessions.List(ctx, sessions.ListOptions{OnlyActive: true, Unpaged: true})
		if err != nil {
			return nil, err
		}
		return res.Items, nil
	}
	sleepArchive = func(s *Server, ctx context.Context, id string) error { return s.Sessions.Archive(ctx, id) }
	sleepRestore = func(s *Server, ctx context.Context, id string) error { return s.Sessions.Restore(ctx, id) }
)

// sleepProcessAlive reads a pid marker and asks the system whether that
// process exists. An unreadable marker counts as alive: when unsure, leave it.
func sleepProcessAlive(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.TrimSpace(string(raw)))
	pid, err := strconv.Atoi(digits)
	if err != nil || pid <= 0 {
		return true
	}
	return pidAlive(pid)
}

func sleepLiveSessions(root string) map[string]bool {
	live := map[string]bool{}
	for _, sub := range []string{"active_pids", "internal_pids"} {
		if entries, err := os.ReadDir(filepath.Join(root, sub)); err == nil {
			for _, e := range entries {
				// A marker only counts while its process is running: a file left
				// behind by a crashed or killed session says nothing about now.
				if !sleepProcessAlive(filepath.Join(root, sub, e.Name())) {
					continue
				}
				live[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))] = true
				live[e.Name()] = true
			}
		}
	}
	return live
}

/**
 * SleepPlan works out what a run would do at now, touching nothing.
 */
func (s *Server) SleepPlan(ctx context.Context, now time.Time) (*SleepReport, error) {
	rep := &SleepReport{At: now, DryRun: true, Tasks: []sleepTaskPick{}, Sessions: []sleepSessionPick{}, Archive: []sleepArchivePick{}}
	root := s.insightsRoot().Dir
	if root == "" || s.Store == nil {
		return rep, nil
	}
	live := sleepLiveSessions(root)
	keep := map[string]bool{}
	if v, ok, _ := s.Store.Preference(ctx, assistantSessionKey); ok {
		keep[strings.Trim(v, `"`)] = true
	}

	// A session you favourited, named or wrote notes on is yours, wherever it ran.
	for id, m := range func() map[string]*store.SessionMetadata {
		all, _ := s.Store.AllSessionMetadata(ctx, "local")
		return all
	}() {
		if m != nil && (m.Favorite || m.DisplayName != "" || strings.TrimSpace(m.Notes) != "" || len(m.Tags) > 0) {
			keep[id] = true
		}
	}
	if groups, err := s.Store.SessionGroups(ctx, "local"); err == nil {
		for id := range groups {
			keep[id] = true
		}
	}
	// Agents taking part in a loop that is still going (working, or waiting for you) are not tidied away.
	if busy, err := s.Store.ActiveLoopSessions(ctx); err == nil {
		for id := range busy {
			keep[id] = true
		}
	}

	// Sessions first, so a task can ask whether its session is still warm.
	mtime := map[string]time.Time{}
	petDirs := sleepPetDirs()
	entries, _ := os.ReadDir(filepath.Join(root, "sessions"))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !strings.HasPrefix(name, "session_") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		info, err := e.Info()
		if err != nil {
			continue
		}
		mtime[id] = info.ModTime()
		if keep[id] || live[id] {
			continue
		}
		age := now.Sub(info.ModTime())
		if age < sleepDisposableAge {
			continue
		}
		var head struct {
			WorkingDir string            `json:"working_dir"`
			Messages   []json.RawMessage `json:"messages"`
		}
		raw, err := os.ReadFile(filepath.Join(root, "sessions", name))
		if err != nil || json.Unmarshal(raw, &head) != nil {
			continue
		}
		reason := ""
		switch {
		case sleepDisposableDir(head.WorkingDir):
			reason = "temp"
		case petDirs[filepath.Clean(head.WorkingDir)] && age >= sleepPetSessionAge:
			reason = "pet"
		case len(head.Messages) == 0 && age >= sleepEmptyAge:
			reason = "empty"
		}
		if reason == "" {
			continue
		}
		size := info.Size()
		if bak, err := os.Stat(filepath.Join(root, "sessions", id+".bak")); err == nil {
			size += bak.Size()
		}
		rep.Sessions = append(rep.Sessions, sleepSessionPick{ID: id, Reason: reason, Bytes: size})
		rep.Bytes += size
	}

	tasks, err := s.Store.Tasks(ctx, nil)
	if err != nil {
		return rep, err
	}
	for _, t := range tasks {
		if t.Source == store.TaskSourceManual || t.Status != store.TaskOpen {
			continue
		}
		if live[t.SessionID] || now.Sub(t.UpdatedAt) < sleepTaskStale {
			continue
		}
		// The session itself must also have been quiet: a task row only
		// changes when its list does, and a long job can sit on one item.
		if m, ok := mtime[t.SessionID]; ok && now.Sub(m) < sleepTaskStale {
			continue
		}
		rep.Tasks = append(rep.Tasks, sleepTaskPick{ID: t.ID, Session: t.SessionID, Title: t.Title, Idle: int(now.Sub(t.UpdatedAt).Hours() / 24)})
	}
	sort.Slice(rep.Tasks, func(i, j int) bool { return rep.Tasks[i].Idle > rep.Tasks[j].Idle })

	// Idle, ungrouped sessions: hidden after a week of nothing.
	moving := map[string]bool{}
	for _, p := range rep.Sessions {
		moving[p.ID] = true
	}
	openByID := map[string]int{}
	for _, t := range tasks {
		if t.Status == store.TaskOpen {
			openByID[t.SessionID]++
		}
	}
	hiddenAlready := map[string]bool{}
	if all, err := s.Store.AllSessionMetadata(ctx, "local"); err == nil {
		for id, m := range all {
			if m != nil && m.Hidden {
				hiddenAlready[id] = true
			}
		}
	}
	if sums, err := sleepSummaries(s, ctx); err == nil {
		for _, sum := range sums {
			if sum.Archived || moving[sum.SessionID] || keep[sum.SessionID] || live[sum.SessionID] || hiddenAlready[sum.SessionID] || openByID[sum.SessionID] > 0 {
				continue
			}
			if sum.State == sessions.StateRunning || sum.UpdatedAt == nil || now.Sub(*sum.UpdatedAt) < sleepIdleArchive {
				continue
			}
			// Anything asking for you stays: an error, a question, a failed tool or open work.
			asking := false
			for _, a := range sum.Attention {
				if a != sessions.AttentionCompleted && a != sessions.AttentionNoReply {
					asking = true
				}
			}
			if asking {
				continue
			}
			title := sum.Title
			if sum.DisplayName != "" {
				title = sum.DisplayName
			}
			if strings.TrimSpace(title) == "" {
				// No title yet: say where it ran, so the log line is not blank.
				title = "untitled, in " + filepath.Base(filepath.Clean(sum.WorkingDir))
				if sum.WorkingDir == "" {
					title = "untitled session"
				}
			}
			rep.Archive = append(rep.Archive, sleepArchivePick{ID: sum.SessionID, Title: truncateString(title, 90), IdleDays: int(now.Sub(*sum.UpdatedAt).Hours() / 24)})
		}
		sort.Slice(rep.Archive, func(i, j int) bool { return rep.Archive[i].IdleDays > rep.Archive[j].IdleDays })
	}

	if mp, err := s.insightsRoot().PlanMemoryConsolidation(store.RefusedPetText); err == nil {
		m := &SleepMemory{Total: mp.Total, Flagged: mp.Flagged, Examples: []insights.MemoryRemoval{}, plan: mp}
		for _, rm := range mp.Removals {
			switch rm.Reason {
			case "junk":
				m.Junk++
			case "duplicate":
				m.Dups++
			case "refused":
				m.Refused++
			}
		}
		// A spread of examples, not just the first file's.
		step := len(mp.Removals)/12 + 1
		for i := 0; i < len(mp.Removals) && len(m.Examples) < 12; i += step {
			ex := mp.Removals[i]
			if len(ex.Content) > 160 {
				ex.Content = ex.Content[:160] + "..."
			}
			m.Examples = append(m.Examples, ex)
		}
		if len(m.Flagged) > 20 {
			m.Flagged = m.Flagged[:20]
		}
		rep.Memory = m
	}
	return rep, nil
}

/**
 * SleepRun does the plan. A dry run only reports it.
 */
func (s *Server) SleepRun(ctx context.Context, now time.Time, dry bool) (*SleepReport, error) {
	return s.sleepRunAs(ctx, now, dry, "manual")
}

// sleepArchiveCap is the most sessions one run hides, oldest first: a first run on a big backlog is done in
// steps, each one visible and undoable, rather than all at once.
const sleepArchiveCap = 200

// sleepRunAs is SleepRun with who started it ("manual" from the screen, "nightly" from the timer), for the history.
func (s *Server) sleepRunAs(ctx context.Context, now time.Time, dry bool, trigger string) (*SleepReport, error) {
	sleepMu.Lock()
	defer sleepMu.Unlock()
	rep, err := s.SleepPlan(ctx, now)
	if err != nil || dry {
		return rep, err
	}
	rep.DryRun = false
	// Checked is when Sleep last looked, whether or not it found anything.
	_ = s.Store.SetPreference(ctx, sleepCheckedKey, `"`+now.UTC().Format(time.RFC3339)+`"`)
	// Lessons from loops that have ended, for the next loop in the same folder (loop_memory.go). Part of the run itself,
	// so "Run now" does it too, and it does not hold up the rest if the model is slow or away.
	var events []store.SleepEvent
	lessons := 0
	if n, err := s.DistillLoops(ctx); err != nil {
		if s.Log != nil {
			s.Log.Warn("sleep: loop lessons failed", "error", err)
		}
		events = append(events, store.SleepEvent{Kind: "lessons_kept", Outcome: "failed", Note: truncateString(err.Error(), 250)})
	} else if n > 0 {
		lessons = n
		events = append(events, store.SleepEvent{Kind: "lessons_kept", Outcome: "done", Note: strconv.Itoa(n) + " lessons kept from finished loops"})
		if s.Log != nil {
			s.Log.Info("sleep: kept lessons from loops", "count", n)
		}
	}
	// Facts the model judges out of date join the plan (a real run only).
	if rep.Memory != nil && rep.Memory.plan != nil {
		taken := map[string]bool{}
		for _, rm := range rep.Memory.plan.Removals {
			taken[rm.File+"|"+rm.ID] = true
			if rm.KeptID != "" {
				taken[rm.File+"|"+rm.KeptID] = true
			}
		}
		if extra := s.supersededRemovals(ctx, taken); len(extra) > 0 {
			rep.Memory.plan.Removals = append(rep.Memory.plan.Removals, extra...)
			rep.Memory.plan = s.insightsRoot().PlanRemovals(rep.Memory.plan.Removals)
		}
	}
	memRemovals := 0
	if rep.Memory != nil && rep.Memory.plan != nil {
		memRemovals = len(rep.Memory.plan.Removals)
	}
	runID := now.UTC().Format("20060102-150405")
	if len(rep.Sessions)+len(rep.Tasks)+len(rep.Archive)+memRemovals == 0 {
		// Nothing to do: leave the last real run (and its Undo) alone. The history still says it looked.
		rep.Purged = s.sleepPurge(now)
		for i := range events {
			events[i].Run = runID
		}
		_ = s.Store.SaveSleepRun(ctx, store.SleepRunRow{Run: runID, At: now.UTC().Format(time.RFC3339), Trigger: trigger, Lessons: lessons})
		_ = s.Store.AddSleepEvents(ctx, events)
		if trigger == "nightly" {
			s.auditSystem(ctx, "sleep", "run", runID, "ok", "nothing to tidy")
		}
		return rep, nil
	}
	rep.Run = runID
	root := s.insightsRoot().Dir
	qdir := filepath.Join(s.sleepQuarantineRoot(), rep.Run)

	moved := []sleepSessionPick{}
	if len(rep.Sessions) > 0 {
		if err := os.MkdirAll(qdir, 0o700); err != nil {
			return rep, err
		}
		for _, p := range rep.Sessions {
			ok := true
			for _, ext := range []string{".json", ".bak"} {
				src := filepath.Join(root, "sessions", p.ID+ext)
				if _, err := os.Stat(src); err != nil {
					continue
				}
				if err := os.Rename(src, filepath.Join(qdir, p.ID+ext)); err != nil {
					ok = false
				}
			}
			if ok {
				moved = append(moved, p)
				events = append(events, store.SleepEvent{Kind: "session_moved", Target: p.ID, Title: p.Reason + " session", Outcome: "done", Note: sleepMB(p.Bytes)})
			} else {
				events = append(events, store.SleepEvent{Kind: "session_moved", Target: p.ID, Title: p.Reason + " session", Outcome: "failed", Note: "could not move it, left where it was"})
			}
		}
	}
	rep.Sessions = moved

	closed := []sleepTaskPick{}
	for _, t := range rep.Tasks {
		if _, err := s.Store.SetTaskUserState(ctx, t.ID, store.TaskUserClosed, sleepClosedBy); err == nil {
			closed = append(closed, t)
			events = append(events, store.SleepEvent{Kind: "task_closed", Target: t.ID, Title: t.Title, Outcome: "done", Note: strconv.Itoa(t.Idle) + " days idle"})
		} else {
			events = append(events, store.SleepEvent{Kind: "task_closed", Target: t.ID, Title: t.Title, Outcome: "failed", Note: truncateString(err.Error(), 250)})
		}
	}
	rep.Tasks = closed

	// Idle sessions outside every group are hidden (archived in jcode), oldest first, a capped number per run.
	// Each one is its own event, and Undo restores exactly these.
	hidden := []sleepArchivePick{}
	if len(rep.Archive) > sleepArchiveCap {
		rep.Archive = rep.Archive[:sleepArchiveCap]
	}
	for _, a := range rep.Archive {
		if err := sleepArchive(s, ctx, a.ID); err != nil {
			events = append(events, store.SleepEvent{Kind: "session_archived", Target: a.ID, Title: a.Title, Outcome: "failed", Note: truncateString(err.Error(), 250)})
			continue
		}
		hidden = append(hidden, a)
		events = append(events, store.SleepEvent{Kind: "session_archived", Target: a.ID, Title: a.Title, Outcome: "done", Note: strconv.Itoa(a.IdleDays) + " days idle"})
	}
	rep.Archive = hidden

	// Memory last, so a failure here never leaves sessions or tasks undone.
	if rep.Memory != nil && rep.Memory.plan != nil && memRemovals > 0 {
		if err := os.MkdirAll(qdir, 0o700); err == nil {
			before := s.insightsRoot().MemoryCounts()
			restore, skipped, err := s.insightsRoot().ApplyMemoryConsolidation(rep.Memory.plan, qdir)
			// The recall check: re-read the files and put everything back if
			// anything is wrong (a survivor missing, a file unreadable, more lost
			// than was removed).
			if memoryVerifyHook != nil {
				memoryVerifyHook()
			}
			if verr := s.insightsRoot().VerifyMemoryApplied(rep.Memory.plan.Removals, restore, before); verr != nil {
				if s.Log != nil {
					s.Log.Warn("sleep: memory check failed, putting it all back", "error", verr)
				}
				_, _ = s.insightsRoot().RestoreMemories(restore)
				restore = nil
				skipped = append(skipped, "check failed: "+verr.Error())
				events = append(events, store.SleepEvent{Kind: "check_failed", Outcome: "failed", Note: "memory check failed, everything put back: " + truncateString(verr.Error(), 200)})
			}
			if err != nil && s.Log != nil {
				s.Log.Warn("sleep: memory pass stopped", "error", err)
			}
			rep.Memory.Skipped = skipped
			if len(restore) > 0 {
				if raw, err := json.Marshal(restore); err == nil {
					_ = os.WriteFile(filepath.Join(qdir, "memory-restore.json"), raw, 0o600)
				}
			}
			// Report what was really removed, not what was planned.
			done := map[string]bool{}
			for _, r := range restore {
				done[r.File+"|"+r.ID] = true
			}
			rep.Memory.Junk, rep.Memory.Dups, rep.Memory.Refused, rep.Memory.Replaced = 0, 0, 0, 0
			for _, rm := range rep.Memory.plan.Removals {
				if !done[rm.File+"|"+rm.ID] {
					events = append(events, store.SleepEvent{Kind: "memory_removed", Target: rm.ID, Title: truncateString(rm.Content, 100), Outcome: "skipped", Note: rm.Reason})
					continue
				}
				events = append(events, store.SleepEvent{Kind: "memory_removed", Target: rm.ID, Title: truncateString(rm.Content, 100), Outcome: "done", Note: rm.Reason})
				switch rm.Reason {
				case "junk":
					rep.Memory.Junk++
				case "duplicate":
					rep.Memory.Dups++
				case "refused":
					rep.Memory.Refused++
				case "superseded":
					rep.Memory.Replaced++
				}
			}
		}
	}

	rep.Bytes = 0
	for _, p := range rep.Sessions {
		rep.Bytes += p.Bytes
	}
	if err := os.MkdirAll(qdir, 0o700); err == nil {
		if raw, err := json.MarshalIndent(rep, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(qdir, "manifest.json"), raw, 0o600)
		}
	}
	rep.Purged = s.sleepPurge(now)
	s.saveSleepLast(ctx, rep)

	// The history: the run's row, and an event for each thing it did or could not do.
	failed := 0
	for i := range events {
		events[i].Run = runID
		if events[i].Outcome == "failed" {
			failed++
		}
	}
	memDone := 0
	if rep.Memory != nil {
		memDone = rep.Memory.Junk + rep.Memory.Dups + rep.Memory.Refused + rep.Memory.Replaced
	}
	_ = s.Store.SaveSleepRun(ctx, store.SleepRunRow{Run: runID, At: now.UTC().Format(time.RFC3339), Trigger: trigger,
		Tasks: len(rep.Tasks), Sessions: len(rep.Sessions), Archived: len(rep.Archive), Memories: memDone, Lessons: lessons, Failed: failed, Bytes: rep.Bytes})
	if err := s.Store.AddSleepEvents(ctx, events); err != nil && s.Log != nil {
		s.Log.Warn("sleep: could not write the run's events", "error", err)
	}
	if trigger == "nightly" {
		s.auditSystem(ctx, "sleep", "run", runID, map[bool]string{true: "ok", false: "partial"}[failed == 0],
			strconv.Itoa(len(rep.Tasks))+" tasks closed, "+strconv.Itoa(len(rep.Sessions))+" sessions moved, "+strconv.Itoa(len(rep.Archive))+" archived, "+strconv.Itoa(memDone)+" memories, "+strconv.Itoa(failed)+" failed")
	}
	return rep, nil
}

// sleepPurge removes quarantined runs older than 30 days: the only place
// Sleep deletes anything, and only what it moved itself.
func (s *Server) sleepPurge(now time.Time) int {
	root := s.sleepQuarantineRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		at, err := time.Parse("20060102-150405", e.Name())
		if err != nil || now.Sub(at) < sleepKeepRuns {
			continue
		}
		if os.RemoveAll(filepath.Join(root, e.Name())) == nil {
			n++
		}
	}
	return n
}

/**
 * SleepUndo puts back what the latest run (or the named one) moved and
 * reopens the tasks it closed, unless a person has since decided them.
 */
func (s *Server) SleepUndo(ctx context.Context, run string) (*SleepReport, error) {
	sleepMu.Lock()
	defer sleepMu.Unlock()
	if run == "" {
		last := s.loadSleepLast(ctx)
		if last == nil || last.Run == "" || last.Undone {
			return nil, errors.New("there is no run to undo")
		}
		run = last.Run
	}
	if strings.ContainsAny(run, `/\.`) {
		return nil, errors.New("not a run")
	}
	qdir := filepath.Join(s.sleepQuarantineRoot(), run)
	raw, err := os.ReadFile(filepath.Join(qdir, "manifest.json"))
	if err != nil {
		return nil, errors.New("that run is gone (runs are kept 30 days)")
	}
	var rep SleepReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, err
	}
	root := s.insightsRoot().Dir
	for _, p := range rep.Sessions {
		for _, ext := range []string{".json", ".bak"} {
			src := filepath.Join(qdir, p.ID+ext)
			dst := filepath.Join(root, "sessions", p.ID+ext)
			if _, err := os.Stat(src); err != nil {
				continue
			}
			if _, err := os.Stat(dst); err == nil {
				continue // never overwrite
			}
			_ = os.Rename(src, dst)
		}
	}
	var undoEvents []store.SleepEvent
	for _, a := range rep.Archive {
		if err := sleepRestore(s, ctx, a.ID); err != nil {
			undoEvents = append(undoEvents, store.SleepEvent{Run: run, Kind: "session_archived", Target: a.ID, Title: a.Title, Outcome: "failed", Note: "undo: " + truncateString(err.Error(), 230)})
			continue
		}
		undoEvents = append(undoEvents, store.SleepEvent{Run: run, Kind: "session_archived", Target: a.ID, Title: a.Title, Outcome: "restored"})
	}
	for _, p := range rep.Sessions {
		undoEvents = append(undoEvents, store.SleepEvent{Run: run, Kind: "session_moved", Target: p.ID, Title: p.Reason + " session", Outcome: "restored"})
	}
	if raw, err := os.ReadFile(filepath.Join(qdir, "memory-restore.json")); err == nil {
		var items []insights.MemoryRestore
		if json.Unmarshal(raw, &items) == nil {
			n, err := s.insightsRoot().RestoreMemories(items)
			if err != nil && s.Log != nil {
				s.Log.Warn("sleep: could not restore all memories", "restored", n, "error", err)
			}
			outcome := "restored"
			if err != nil {
				outcome = "failed"
			}
			undoEvents = append(undoEvents, store.SleepEvent{Run: run, Kind: "memory_removed", Outcome: outcome, Note: strconv.Itoa(n) + " of " + strconv.Itoa(len(items)) + " memories put back"})
		}
	}
	for _, t := range rep.Tasks {
		cur, err := s.Store.Task(ctx, t.ID)
		if err != nil || cur.ClosedBy != sleepClosedBy {
			continue // a person has decided it since
		}
		if _, err := s.Store.SetTaskUserState(ctx, t.ID, "", ""); err == nil {
			undoEvents = append(undoEvents, store.SleepEvent{Run: run, Kind: "task_closed", Target: t.ID, Title: t.Title, Outcome: "restored"})
		}
	}
	_ = s.Store.AddSleepEvents(ctx, undoEvents)
	_ = s.Store.MarkSleepRunUndone(ctx, run)
	_ = os.RemoveAll(qdir)
	rep.Undone = true
	s.saveSleepLast(ctx, &rep)
	return &rep, nil
}

func (s *Server) saveSleepLast(ctx context.Context, rep *SleepReport) {
	// The summary only: the ids live in the run's manifest.
	slim := *rep
	slim.Tasks = rep.Tasks
	if len(slim.Tasks) > 20 {
		slim.Tasks = slim.Tasks[:20]
	}
	slim.Sessions = nil
	if rep.Memory != nil {
		m := *rep.Memory
		m.Examples, m.Flagged = nil, nil
		slim.Memory = &m
	}
	slim.Archive = nil
	out := struct {
		SleepReport
		TaskCount    int `json:"taskCount"`
		SessionCount int `json:"sessionCount"`
		ArchiveCount int `json:"archiveCount"`
	}{slim, len(rep.Tasks), len(rep.Sessions), len(rep.Archive)}
	if raw, err := json.Marshal(out); err == nil {
		_ = s.Store.SetPreference(ctx, sleepLastKey, string(raw))
	}
}

func (s *Server) loadSleepLast(ctx context.Context) *struct {
	SleepReport
	TaskCount    int `json:"taskCount"`
	SessionCount int `json:"sessionCount"`
	ArchiveCount int `json:"archiveCount"`
} {
	v, ok, _ := s.Store.Preference(ctx, sleepLastKey)
	if !ok {
		return nil
	}
	var out struct {
		SleepReport
		TaskCount    int `json:"taskCount"`
		SessionCount int `json:"sessionCount"`
		ArchiveCount int `json:"archiveCount"`
	}
	if json.Unmarshal([]byte(v), &out) != nil {
		return nil
	}
	return &out
}

// StartSleep runs the tidy-up about 03:30 each night, or soon after the app
// opens if the last run was more than a day ago (the Mac was asleep).
func (s *Server) StartSleep(ctx context.Context) {
	if !s.LocalTrust {
		return
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
		t := time.NewTicker(30 * time.Minute)
		defer t.Stop()
		for {
			s.sleepIfDue(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (s *Server) sleepIfDue(ctx context.Context, now time.Time) {
	if v, ok, _ := s.Store.Preference(ctx, sleepEnabledKey); ok && strings.Trim(v, `"`) == "false" {
		return
	}
	var checked time.Time
	if v, ok, _ := s.Store.Preference(ctx, sleepCheckedKey); ok {
		checked, _ = time.Parse(time.RFC3339, strings.Trim(v, `"`))
	}
	if !checked.IsZero() && now.Sub(checked) < 23*time.Hour {
		return
	}
	// Outside the small hours only when a night was missed.
	if h := now.Hour(); !checked.IsZero() && (h < 3 || h > 5) && now.Sub(checked) < 30*time.Hour {
		return
	}
	if _, err := s.sleepRunAs(ctx, now, false, "nightly"); err != nil && s.Log != nil {
		s.Log.Warn("sleep run failed", "error", err)
	}
	// Once a week, look for habits worth a skill. Drafts wait for your review.
	if s.skillMineDue(ctx, now) {
		if _, err := s.MineSkills(ctx, now); err != nil && s.Log != nil {
			s.Log.Warn("sleep: skill mining failed", "error", err)
		}
	}
}

// GET /api/v1/sleep: the last run, and what the next would do.
func (s *Server) handleSleepStatus(w http.ResponseWriter, r *http.Request) {
	plan, err := s.SleepPlan(r.Context(), time.Now())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not look.", err)
		return
	}
	enabled := true
	if v, ok, _ := s.Store.Preference(r.Context(), sleepEnabledKey); ok && strings.Trim(v, `"`) == "false" {
		enabled = false
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "last": s.loadSleepLast(r.Context()), "next": plan})
}

// POST /api/v1/sleep/run {"dryRun":true}
func (s *Server) handleSleepRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DryRun bool `json:"dryRun"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	rep, err := s.SleepRun(r.Context(), time.Now(), req.DryRun)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not run.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}

// POST /api/v1/sleep/undo {"run":""} (empty means the latest)
func (s *Server) handleSleepUndo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Run string `json:"run"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	rep, err := s.SleepUndo(r.Context(), req.Run)
	if err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeDatabaseError, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}

func sleepMB(b int64) string {
	if b >= 1e6 {
		return strconv.FormatInt(b/1e6, 10) + " MB"
	}
	return strconv.FormatInt(b/1e3+1, 10) + " KB"
}

// GET /api/v1/sleep/runs: the history, newest first, each run with its counts by kind.
func (s *Server) handleSleepRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Store.SleepRuns(r.Context(), 60)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the history.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

// GET /api/v1/sleep/runs/{run}/events?kind=&after=&limit=: what a run did to each item, in order.
func (s *Server) handleSleepRunEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	run := r.PathValue("run")
	items, err := s.Store.SleepEvents(r.Context(), run, q.Get("kind"), after, limit)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the events.", err)
		return
	}
	counts, _ := s.Store.SleepEventCounts(r.Context(), run)
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts})
}
