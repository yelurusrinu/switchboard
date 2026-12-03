package api

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The audit trail. Every request that changes something (POST, PUT, PATCH,
 * DELETE) leaves one row: who, how (the app, a paired phone, a token), which
 * route, which thing, and how it ended. It is written in one place, the
 * middleware, so a new route is covered the day it is added rather than the
 * day somebody remembers.
 *
 * Never recorded: request or reply bodies (a message's words, a draft's text),
 * and the routes the app calls many times a minute on its own (typing
 * diagnostics, "seen" marks, its own activity log), which would bury the rest.
 * Reads are not recorded either: this is a trail of changes.
 *
 * Things done without a request (the nightly Sleep, a loop's turns, a routine
 * acting on a message) are recorded by their own code through auditSystem,
 * with the finer detail in their own history (sleep_events, loop_events).
 */
type auditHolder struct {
	user *store.User
}

const ctxAudit contextKey = "audit"

// auditQuiet are routes that change something trivial or are called constantly. Matched on the route pattern.
var auditQuiet = map[string]bool{
	"POST /api/v1/inbox/activity":             true,
	"POST /api/v1/diagnostics/typing":         true,
	"POST /api/v1/pet/briefing/seen":          true,
	"POST /api/v1/inbox/items/{id}/mark-read": true,
	// Looking, not changing: opening a session writes a "last opened" mark, and the assistant saves its chat as you type.
	"POST /api/v1/sessions/{id}/open": true,
	"PUT /api/v1/assistant/history":   true,
}

func auditMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// auditWriter notes the status. It passes flushing and takeover through, so a stream or socket still works.
type auditWriter struct {
	http.ResponseWriter
	status int
}

func (a *auditWriter) WriteHeader(code int) {
	if a.status == 0 {
		a.status = code
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *auditWriter) Write(b []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	return a.ResponseWriter.Write(b)
}

func (a *auditWriter) Flush() {
	if f, ok := a.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (a *auditWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := a.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (a *auditWriter) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// auditStart wraps a request that changes something. The returned func records it once the handler is done.
func (s *Server) auditStart(w http.ResponseWriter, r *http.Request, id string) (http.ResponseWriter, *http.Request, func()) {
	if s.Store == nil || !auditMutating(r.Method) || !strings.HasPrefix(r.URL.Path, "/api/") {
		return w, r, func() {}
	}
	h := &auditHolder{}
	r = r.WithContext(context.WithValue(r.Context(), ctxAudit, h))
	aw := &auditWriter{ResponseWriter: w}
	return aw, r, func() {
		// The route pattern is set by the mux once it has matched, on the request the mux saw.
		pattern := r.Pattern
		if pattern == "" {
			pattern = r.Method + " " + r.URL.Path
		}
		if auditQuiet[pattern] {
			return
		}
		status := aw.status
		if status == 0 {
			status = http.StatusOK
		}
		actor, via := "", "app"
		if h.user != nil {
			actor = h.user.Name
			if h.user.ID != "local-trust" && h.user.Email != "" {
				actor = h.user.Email
			}
			if h.user.ViaPhone {
				via = "phone"
			} else if !s.LocalTrust {
				via = "token"
			}
		} else if bearerToken(r) != "" {
			via = "token"
		}
		outcome := "ok"
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			outcome = "refused"
		case status >= 400:
			outcome = "failed"
		}
		s.Store.AddAudit(context.WithoutCancel(r.Context()), store.AuditEntry{
			Actor:     actor,
			Via:       via,
			Area:      store.AuditArea(r.URL.Path),
			Action:    strings.TrimPrefix(strings.TrimPrefix(pattern, r.Method+" "), "/api/v1"),
			Target:    r.URL.Path,
			Status:    status,
			Outcome:   outcome,
			RequestID: id,
		})
	}
}

// auditSystem records something the app did on its own: the nightly Sleep, a loop's turn, a routine.
func (s *Server) auditSystem(ctx context.Context, area, action, target, outcome, detail string) {
	if s.Store == nil {
		return
	}
	s.Store.AddAudit(context.WithoutCancel(ctx), store.AuditEntry{Actor: "dispatch", Via: "system", Area: area, Action: action, Target: target, Outcome: outcome, Detail: detail})
}

// auditNote lets requireAuth hand the signed-in person to the trail.
func auditNote(ctx context.Context, u *store.User) {
	if h, ok := ctx.Value(ctxAudit).(*auditHolder); ok && h != nil {
		h.user = u
	}
}

// GET /api/v1/audit?area=&before=&limit=
func (s *Server) handleAuditLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, err := s.Store.AuditLog(r.Context(), store.AuditFilter{Area: q.Get("area"), Before: before, Limit: limit})
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the log.", err)
		return
	}
	areas, _ := s.Store.AuditAreas(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "areas": areas, "at": time.Now().UTC().Format(time.RFC3339)})
}
