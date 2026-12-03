package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Scheduled prompts (ROADMAP A1). "Every weekday at 9, summarise overnight
 * alerts": at the time, the Manager starts a session in the folder with the
 * prompt (named "<schedule> · <date>", filed in a group named after the
 * schedule), or sends the prompt to one existing session.
 *
 * Runs in the Manager process, so only while it runs. A run missed by less
 * than an hour (the Mac was asleep) still runs when it wakes; one missed by
 * more is skipped, and the schedule says so, rather than a morning's worth
 * of runs firing at once. (Open question 18, answered: run once if recent.)
 *
 * Single-user desktop only (local trust): on a shared server "whose
 * workspace does it run in" (question 19) needs an answer first.
 */

const scheduleCatchUp = time.Hour

var scheduleMu sync.Mutex

// scheduleLocation is where "09:00" means 09:00. Overridden in tests.
var scheduleLocation = time.Local

// scheduleRunner does one run; the real one goes through the session
// handlers. Swapped in tests, which have no harness to start sessions in.
var scheduleRunner = (*Server).runSchedule

func newScheduleID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "sched_" + hex.EncodeToString(b)
}

// StartSchedules checks every 30 seconds for due schedules.
func (s *Server) StartSchedules(ctx context.Context) {
	if !s.LocalTrust {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			s.RunDueSchedules(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// RunDueSchedules runs what is due at now (exported for tests).
func (s *Server) RunDueSchedules(ctx context.Context, now time.Time) {
	scheduleMu.Lock()
	defer scheduleMu.Unlock()
	list, err := s.Store.Schedules(ctx)
	if err != nil {
		return
	}
	for _, sc := range list {
		if !sc.Enabled || sc.NextRunAt == nil || sc.NextRunAt.After(now) {
			continue
		}
		next := sc.Next(now, scheduleLocation)
		if now.Sub(*sc.NextRunAt) > scheduleCatchUp {
			// Missed by too much: skip to the next one, and say so.
			_ = s.Store.RecordScheduleRun(ctx, sc.ID, now, "", "Skipped the run due "+sc.NextRunAt.In(scheduleLocation).Format("Mon 2 Jan 15:04")+": Dispatch was not running.", &next)
			continue
		}
		sessionID, runErr := scheduleRunner(s, ctx, sc, now)
		msg := ""
		if runErr != nil {
			msg = runErr.Error()
			s.Log.Warn("scheduled run failed", "schedule", sc.Name, "error", runErr)
		} else {
			s.Log.Info("scheduled run", "schedule", sc.Name, "session", sessionID)
		}
		_ = s.Store.RecordScheduleRun(ctx, sc.ID, now, sessionID, msg, &next)
	}
}

// runSchedule does one run through the same handlers the app uses, so every
// runtime, the workspace check and first-prompt delivery work as they do
// when you start a session by hand.
func (s *Server) runSchedule(ctx context.Context, sc *store.Schedule, now time.Time) (string, error) {
	ctx = context.WithValue(ctx, ctxUser, localUser())
	call := func(h http.HandlerFunc, path string, body any, pathID string) (*httptest.ResponseRecorder, error) {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if pathID != "" {
			req.SetPathValue("id", pathID)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code >= 300 {
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &e)
			m := e.Error.Message
			if m == "" {
				m = e.Message
			}
			if m == "" {
				m = strings.TrimSpace(rec.Body.String())
			}
			return rec, fmt.Errorf("HTTP %d: %s", rec.Code, truncateString(m, 300))
		}
		return rec, nil
	}
	if sc.SessionID != "" {
		_, err := call(s.handleSendMessage, "/api/v1/sessions/"+sc.SessionID+"/message", map[string]string{"content": sc.Prompt}, sc.SessionID)
		return sc.SessionID, err
	}
	body := map[string]string{"workingDir": sc.WorkingDir, "prompt": sc.Prompt}
	var rec *httptest.ResponseRecorder
	var err error
	switch sc.Runtime {
	case "claude-code":
		rec, err = call(s.handleCreateClaudeSession, "/api/v1/claude/sessions", body, "")
	case "codex":
		rec, err = call(s.handleCreateCodexSession, "/api/v1/codex/sessions", body, "")
	default:
		rec, err = call(s.handleCreateSession, "/api/v1/sessions", body, "")
	}
	if err != nil {
		if strings.Contains(err.Error(), "not available") {
			return "", fmt.Errorf("%w (the folder must be inside your workspace; pick one from the list in Edit)", err)
		}
		return "", err
	}
	var out struct {
		SessionID string `json:"sessionId"`
		Session   struct {
			SessionID string `json:"sessionId"`
		} `json:"session"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	id := out.SessionID
	if id == "" {
		id = out.Session.SessionID
	}
	if id == "" {
		return "", errors.New("the session was not created")
	}
	name := sc.Name + " · " + now.In(scheduleLocation).Format("Mon 2 Jan 15:04")
	if _, err := s.Store.UpdateSessionMetadata(ctx, "local", id, store.MetadataPatch{DisplayName: &name}); err != nil {
		s.Log.Warn("could not name scheduled session", "error", err)
	}
	if gid, err := s.scheduleGroup(ctx, sc.Name); err == nil {
		_ = s.Store.AssignSession(ctx, "local", id, gid, nil)
	}
	return id, nil
}

// scheduleGroup is the group runs are filed in: named after the schedule.
func (s *Server) scheduleGroup(ctx context.Context, name string) (string, error) {
	tree, err := s.Store.GroupTree(ctx, "local")
	if err != nil {
		return "", err
	}
	for _, g := range tree {
		if g.ParentID == nil && strings.EqualFold(g.Name, name) {
			return g.ID, nil
		}
	}
	g, err := s.Store.CreateGroup(ctx, "local", name, nil)
	if err != nil {
		return "", err
	}
	return g.ID, nil
}

/* ─────────────── HTTP ─────────────── */

func (s *Server) schedulesReady(w http.ResponseWriter, r *http.Request) bool {
	if !s.LocalTrust {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Schedules are only in the desktop app for now.", nil)
		return false
	}
	return true
}

// GET /api/v1/schedules
func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	if !s.schedulesReady(w, r) {
		return
	}
	list, err := s.Store.Schedules(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read schedules.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// POST /api/v1/schedules (create) and PUT /api/v1/schedules/{id} (replace).
func (s *Server) handlePutSchedule(w http.ResponseWriter, r *http.Request) {
	if !s.schedulesReady(w, r) {
		return
	}
	var sc store.Schedule
	if !s.decode(w, r, &sc) {
		return
	}
	sc.Name, sc.Prompt = strings.TrimSpace(sc.Name), strings.TrimSpace(sc.Prompt)
	if len(sc.Name) > 120 || len(sc.Prompt) > 20000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The name or prompt is too long.", nil)
		return
	}
	if err := sc.Validate(); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+".", nil)
		return
	}
	if sc.SessionID == "" && strings.TrimSpace(sc.WorkingDir) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick a folder, or a session to send it to.", nil)
		return
	}
	switch sc.Runtime {
	case "jcode", "claude-code", "codex":
	case "":
		sc.Runtime = "jcode"
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Runtime is jcode, claude-code or codex.", nil)
		return
	}
	if id := r.PathValue("id"); id != "" {
		if _, err := s.Store.ScheduleByID(r.Context(), id); err != nil {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such schedule.", nil)
			return
		}
		sc.ID = id
	} else {
		sc.ID = newScheduleID()
	}
	next := sc.Next(time.Now(), scheduleLocation)
	sc.NextRunAt = &next
	if err := s.Store.PutSchedule(r.Context(), sc); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save the schedule.", err)
		return
	}
	out, _ := s.Store.ScheduleByID(r.Context(), sc.ID)
	s.writeJSON(w, http.StatusOK, out)
}

// DELETE /api/v1/schedules/{id}
func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	if !s.schedulesReady(w, r) {
		return
	}
	if err := s.Store.DeleteSchedule(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// POST /api/v1/schedules/{id}/run: run it now (does not move the next run).
func (s *Server) handleRunScheduleNow(w http.ResponseWriter, r *http.Request) {
	if !s.schedulesReady(w, r) {
		return
	}
	sc, err := s.Store.ScheduleByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such schedule.", nil)
		return
	}
	scheduleMu.Lock()
	defer scheduleMu.Unlock()
	now := time.Now()
	id, runErr := scheduleRunner(s, context.WithoutCancel(r.Context()), sc, now)
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
	}
	_ = s.Store.RecordScheduleRun(r.Context(), sc.ID, now, id, msg, sc.NextRunAt)
	if runErr != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "The run failed: "+msg, runErr)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sessionId": id})
}
