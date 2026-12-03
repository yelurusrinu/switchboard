package api

/**
 * Pending tasks (ROADMAP X1): the API, and the sync that feeds the store.
 *
 * Sources are files the runtimes write (the agent's todo list, the session's
 * pending pages), so a background loop reads them and brings the task table in
 * line. It runs in the Manager, not the browser, so "Needs you" is right for
 * someone who has not opened the app since the agent finished.
 *
 * Visibility follows sessions: a task is listed only if its session is one the
 * caller can see, with the same CanSeeSession / VisibleSessionIDs rule as the
 * sidebar.
 */

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// A session whose todo file has not changed for this long is treated as
// between turns, so its still-open plan items start to count as Needs you.
const planIdleAfter = 60 * time.Second

type taskSyncState struct {
	mu   sync.Mutex
	seen map[string]time.Time // file path -> mod time last synced
}

var taskSync = &taskSyncState{seen: map[string]time.Time{}}

/**
 * SyncTasksOnce reads every session's todo list and pending pages that changed
 * since the last pass, and syncs them into the store.
 */
func (s *Server) SyncTasksOnce(ctx context.Context) {
	root := s.insightsRoot()
	if root.Dir == "" || s.Store == nil {
		return
	}
	ids := map[string]bool{}
	if entries, err := os.ReadDir(filepath.Join(root.Dir, "todos")); err == nil {
		for _, e := range entries {
			name := e.Name()
			// The todo list itself (<session>.json), not its siblings
			// (<session>-plan.json, -goals, -gate-observations). Session ids
			// use underscores, so a hyphen marks a sibling.
			if !strings.HasSuffix(name, ".json") {
				continue
			}
			id := strings.TrimSuffix(name, ".json")
			if !strings.HasPrefix(id, "session_") || strings.Contains(id, "-") {
				continue
			}
			ids[id] = true
		}
	}
	if entries, err := os.ReadDir(filepath.Join(root.Dir, "side_panel")); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				ids[e.Name()] = true
			}
		}
	}
	for id := range ids {
		if ctx.Err() != nil {
			return
		}
		s.syncSessionTasks(ctx, root, id, false)
	}
}

/**
 * syncSessionTasks syncs one session. force re-reads even unchanged files,
 * used when the session is opened or a task is changed.
 */
func (s *Server) syncSessionTasks(ctx context.Context, root insights.Root, id string, force bool) {
	todoPath := filepath.Join(root.Dir, "todos", id+".json")
	panelDir := filepath.Join(root.Dir, "side_panel", id)

	var todoMod time.Time
	if st, err := os.Stat(todoPath); err == nil {
		todoMod = st.ModTime()
	}
	var panelMod time.Time
	if st, err := os.Stat(filepath.Join(panelDir, "index.json")); err == nil {
		panelMod = st.ModTime()
	}
	idle := todoMod.IsZero() || time.Since(todoMod) > planIdleAfter

	taskSync.mu.Lock()
	lastTodo, lastPanel := taskSync.seen[todoPath], taskSync.seen[panelDir]
	// Also re-sync once the todo file crosses into idle, so open plan items
	// start to count without waiting for another write.
	idleKey := todoPath + "#idle"
	lastIdle := taskSync.seen[idleKey]
	needTodo := force || !todoMod.Equal(lastTodo) || (idle && lastIdle.IsZero() && !todoMod.IsZero())
	needPanel := force || !panelMod.Equal(lastPanel)
	taskSync.mu.Unlock()
	if !needTodo && !needPanel {
		return
	}

	project := ""
	if dir, err := s.resolveWorkingDirQuiet(ctx, id); err == nil {
		project = projectNameOf(dir)
	}

	if needTodo {
		if list, err := root.Todos(id); err == nil {
			items := make([]store.SourceTask, 0, len(list.Items))
			for _, t := range list.Items {
				items = append(items, store.SourceTask{Key: t.ID, Title: t.Content, State: t.Status})
			}
			if len(items) > 0 || !lastTodo.IsZero() {
				if err := s.Store.SyncTasks(ctx, id, project, store.TaskSourcePlan, items, idle); err != nil {
					s.Log.Debug("sync plan tasks", "session", id, "error", err)
				}
			}
		}
	}
	if needPanel {
		if panel, err := root.SidePanel(id); err == nil {
			var items []store.SourceTask
			for _, page := range panel.Pages {
				// Notes and research pages are not trackers: their bullets are not tasks.
				if !insights.IsTrackerPage(page.Content) {
					continue
				}
				for _, it := range insights.ParsePendingPage(page.ID, page.Content) {
					items = append(items, store.SourceTask{Key: it.Key, Title: it.Text, Detail: it.Detail, Owner: it.Owner, State: it.State})
				}
			}
			// An empty result is still synced, so tasks an earlier version made
			// from a notes page are retired rather than left open.
			if len(items) > 0 || !lastPanel.IsZero() || len(panel.Pages) > 0 {
				if err := s.Store.SyncTasks(ctx, id, project, store.TaskSourcePage, items, true); err != nil {
					s.Log.Debug("sync page tasks", "session", id, "error", err)
				}
			}
		}
	}

	taskSync.mu.Lock()
	taskSync.seen[todoPath] = todoMod
	taskSync.seen[panelDir] = panelMod
	if idle {
		taskSync.seen[idleKey] = time.Now()
	} else {
		delete(taskSync.seen, idleKey)
	}
	taskSync.mu.Unlock()
}

// resolveWorkingDirQuiet is resolveWorkingDir without asking jcode to attach,
// which the sync loop must not do for hundreds of sessions.
func (s *Server) resolveWorkingDirQuiet(ctx context.Context, id string) (string, error) {
	if s.WorkingDirFor != nil {
		return s.WorkingDirFor(ctx, id)
	}
	if session, ok := s.claude().Get(id); ok {
		return session.WorkingDir, nil
	}
	if session, ok := s.codex().Get(id); ok {
		return session.WorkingDir, nil
	}
	if s.terminalManager != nil {
		if session, ok := s.terminal().Get(id); ok {
			return session.WorkingDir, nil
		}
	}
	if s.Sessions != nil {
		if summary, found, err := s.Sessions.SummaryFor(ctx, id); err == nil && found {
			return summary.WorkingDir, nil
		}
	}
	return "", errors.New("unknown working directory")
}

// StartTaskSync runs the sync loop until ctx is cancelled.
func (s *Server) StartTaskSync(ctx context.Context) {
	go func() {
		s.SyncTasksOnce(ctx)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.SyncTasksOnce(ctx)
			}
		}
	}()
}

/* ─────────────── HTTP ─────────────── */

type taskView struct {
	*store.Task
	SessionTitle string `json:"sessionTitle,omitempty"`
}

/**
 * handleListTasks lists tasks the caller can see.
 *
 * Filters: status (comma list; default "open"), session, project, source,
 * q (text). Sessions are filtered by visibility first, so a task on someone
 * else's session is never returned.
 */
func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	caller := userFrom(r.Context())
	visible, unrestricted, err := s.Store.VisibleSessionIDs(r.Context(), caller, "local")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read session access.", err)
		return
	}
	// Your own list ("me:<you>") is always yours to see.
	if caller != nil {
		if visible == nil {
			visible = map[string]bool{}
		}
		visible["me:"+userID(caller)] = true
	}
	var scope []string
	if session := strings.TrimSpace(q.Get("session")); session != "" {
		if !unrestricted && !visible[session] {
			s.writeJSON(w, http.StatusOK, map[string]any{"items": []taskView{}, "counts": map[string]int{}})
			return
		}
		// A session being looked at is synced now rather than on the next tick.
		s.syncSessionTasks(r.Context(), s.insightsRoot(), session, false)
		scope = []string{session}
	}
	all, err := s.Store.Tasks(r.Context(), scope)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read tasks.", err)
		return
	}

	statuses := map[string]bool{}
	for _, v := range strings.Split(q.Get("status"), ",") {
		if v = strings.TrimSpace(v); v != "" {
			statuses[v] = true
		}
	}
	if len(statuses) == 0 {
		statuses["open"] = true
	}
	project := q.Get("project")
	source := q.Get("source")
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))

	metadata, _ := s.Store.AllSessionMetadata(r.Context(), "local")
	// A session nobody renamed has no display name; its title (jcode's own,
	// or the agent label for a sub-agent) is what the session list shows, so
	// tasks use the same. One harness listing per request, not one per task.
	titles := map[string]string{}
	// Which sessions are mid-turn right now. An item the agent marked in
	// progress is only "being worked on" while its session is actually
	// running; the todo file's age alone is a guess.
	running := map[string]bool{}
	knownState := map[string]bool{}
	// Archived sessions' tasks are left out of the lists and the badge: the
	// session is filed away, so its open items are no longer work waiting on
	// anyone. Kept in the store, so restoring the session brings them back.
	// Asked for one session by id (its own panel), they still show.
	archived := map[string]bool{}
	if s.Sessions != nil {
		if all, err := s.Sessions.AllSummaries(r.Context()); err == nil {
			for _, sum := range all {
				knownState[sum.SessionID] = true
				if sum.Archived {
					archived[sum.SessionID] = true
				}
				if sum.State == sessions.StateRunning {
					running[sum.SessionID] = true
				}
				switch {
				case sum.Title != "":
					titles[sum.SessionID] = sum.Title
				case sum.AgentLabel != "":
					titles[sum.SessionID] = sum.AgentLabel
				}
			}
		}
	}
	for _, info := range s.claude().List() {
		knownState[info.SessionID] = true
		running[info.SessionID] = running[info.SessionID] || info.Running
	}
	for _, info := range s.codex().List() {
		knownState[info.SessionID] = true
		running[info.SessionID] = running[info.SessionID] || info.Running
	}
	// Claude Code and Codex are archived in the Manager's metadata (hidden).
	for id, md := range metadata {
		if md.Hidden {
			archived[id] = true
		}
	}
	counts := map[string]int{}
	out := []taskView{}
	for _, t := range all {
		if !unrestricted && !visible[t.SessionID] {
			continue
		}
		if scope == nil && archived[t.SessionID] {
			continue
		}
		applyLiveState(t, knownState[t.SessionID], running[t.SessionID])
		counts[t.Status]++
		if t.NeedsYou {
			counts["needsYou"]++
		}
		// Being worked on is still open work: it belongs in the Open list,
		// shown as running.
		shownAs := t.Status
		if shownAs == store.TaskInProgress {
			shownAs = store.TaskOpen
			counts[store.TaskOpen]++
		}
		if !statuses["all"] && !statuses[shownAs] && !statuses[t.Status] {
			continue
		}
		if project != "" && t.Project != project {
			continue
		}
		if source != "" && t.Source != source {
			continue
		}
		if text != "" && !strings.Contains(strings.ToLower(t.Title+" "+t.Detail), text) {
			continue
		}
		view := taskView{Task: t}
		if md, ok := metadata[t.SessionID]; ok {
			view.SessionTitle = md.DisplayName
		}
		if view.SessionTitle == "" {
			view.SessionTitle = titles[t.SessionID]
		}
		// A task made from an inbox item hangs off the item, not a session.
		if view.SessionTitle == "" && strings.HasPrefix(t.SessionID, "me:") {
			view.SessionTitle = "My tasks"
		}
		if view.SessionTitle == "" && strings.HasPrefix(t.SessionID, "inbox:") && s.inboxHiddenFor(r.Context()) {
			view.SessionTitle = "Inbox"
		}
		if view.SessionTitle == "" && strings.HasPrefix(t.SessionID, "inbox:") {
			if item, err := s.Store.InboxItem(r.Context(), strings.TrimPrefix(t.SessionID, "inbox:")); err == nil {
				view.SessionTitle = orText(item.Sender, "Inbox") + " · " + item.Title
			} else {
				view.SessionTitle = "Inbox"
			}
		}
		out = append(out, view)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out, "counts": counts})
}

/**
 * applyLiveState settles whether an item the agent marked in progress is
 * really being worked on, from the session's live state when it is known:
 * running means the agent is on it (shown running, locked); idle means it
 * stopped there (open, and yours). Unknown falls back to the store's guess
 * from the todo file's age.
 */
func applyLiveState(t *store.Task, known, running bool) {
	if !known || !t.SourceInProgress() {
		return
	}
	if running {
		t.Status = store.TaskInProgress
		t.NeedsYou = false
	} else {
		t.Status = store.TaskOpen
		t.NeedsYou = true
	}
}

/** liveStateFor reports a single session's live state, for one-task checks. */
func (s *Server) liveStateFor(ctx context.Context, id string) (known, running bool) {
	if session, ok := s.claude().Get(id); ok {
		return true, session.Running()
	}
	if session, ok := s.codex().Get(id); ok {
		return true, session.Running()
	}
	if s.Sessions != nil {
		if sum, found, err := s.Sessions.SummaryFor(ctx, id); err == nil && found {
			return true, sum.State == sessions.StateRunning
		}
	}
	return false, false
}

// handleCreateTask adds a task to a session by hand.
func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
		Detail    string `json:"detail"`
		// Project: for your own to-do, which project it is filed under
		// (a project's name, as the Tasks list groups them). Empty is "My tasks".
		Project string `json:"project"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.Detail) > 50000 || len(body.Title) > 500 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That task is too long.", nil)
		return
	}
	caller := userFrom(r.Context())
	project := ""
	// "me" is your own list: a to-do that belongs to no session (the
	// assistant adds these). Filed per person, so it is visible only to you.
	if body.SessionID == "" || body.SessionID == "me" {
		if caller == nil {
			s.fail(w, r, http.StatusUnauthorized, sessions.CodeInvalidInput, "Sign in first.", nil)
			return
		}
		body.SessionID = "me:" + userID(caller)
		project = "My tasks"
		if p := strings.TrimSpace(body.Project); p != "" {
			if len(p) > 120 {
				s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That project name is too long.", nil)
				return
			}
			project = p
		}
	} else if ok, err := s.Store.CanSeeSession(r.Context(), caller, "local", body.SessionID); err != nil || !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such session.", err)
		return
	} else if dir, err := s.resolveWorkingDirQuiet(r.Context(), body.SessionID); err == nil {
		project = projectNameOf(dir)
	}
	task, err := s.Store.AddTask(r.Context(), body.SessionID, project, body.Title, body.Detail, userID(caller))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusCreated, task)
}

/**
 * handleSetTaskState completes, closes or reopens a task. Checked against the
 * task's session, so the id alone grants nothing.
 */
func (s *Server) handleSetTaskState(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"` // done, closed, or open to reopen
	}
	if !s.decode(w, r, &body) {
		return
	}
	caller := userFrom(r.Context())
	task, err := s.Store.Task(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such task.", err)
		return
	}
	mine := caller != nil && task.SessionID == "me:"+userID(caller)
	if !mine {
		if ok, err := s.Store.CanSeeSession(r.Context(), caller, "local", task.SessionID); err != nil || !ok {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such task.", err)
			return
		}
	}
	// The agent is on it right now: completing or closing it under the agent
	// would be overridden by, or fight with, the turn in progress.
	if task.SourceInProgress() {
		known, running := s.liveStateFor(r.Context(), task.SessionID)
		applyLiveState(task, known, running)
	}
	if task.Status == store.TaskInProgress && body.Status != "open" && body.Status != "" {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			"The agent is working on this task right now. Wait for it to finish, or interrupt the turn.", nil)
		return
	}
	userState := ""
	switch body.Status {
	case "done":
		userState = store.TaskUserDone
	case "closed":
		userState = store.TaskUserClosed
	case "open", "":
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Status must be done, closed or open.", nil)
		return
	}
	updated, err := s.Store.SetTaskUserState(r.Context(), task.ID, userState, userID(caller))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not update the task.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, updated)
}

/**
 * withClosedTaskNote prefixes a message with the tasks a person closed since
 * the agent last heard, so its own list stops re-listing them. Once per task.
 */
func (s *Server) withClosedTaskNote(ctx context.Context, sessionID, prompt string) string {
	out, _ := s.closedTaskNote(ctx, sessionID, prompt)
	return out
}

/**
 * closedTaskNote is withClosedTaskNote plus an undo, for a send that fails:
 * the tasks are marked as told when the note is built, so a message that
 * never reached the agent must put them back or the note is lost for good.
 */
func (s *Server) closedTaskNote(ctx context.Context, sessionID, prompt string) (string, func()) {
	noop := func() {}
	if s.Store == nil {
		return prompt, noop
	}
	tasks, err := s.Store.TasksToAnnounce(ctx, sessionID)
	if err != nil || len(tasks) == 0 {
		return prompt, noop
	}
	ids := make([]string, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	undo := func() {
		if err := s.Store.UnannounceTasks(context.Background(), ids); err != nil && s.Log != nil {
			s.Log.Warn("could not re-queue the closed-task note", "session", sessionID, "error", err)
		}
	}
	var b strings.Builder
	b.WriteString("[Work Manager] The user updated these items on your task list; treat them as settled and do not re-add them:\n")
	for _, t := range tasks {
		verb := "completed"
		if t.Status == store.TaskUserClosed {
			verb = "closed (no longer needed)"
		}
		b.WriteString("- " + t.Title + ": " + verb + "\n")
	}
	b.WriteString("\n")
	return b.String() + prompt, undo
}
