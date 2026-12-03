package api

import (
	"html"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// GET /api/v1/dispatch: whether this app is signed in to a Dispatch workspace.
func (s *Server) handleDispatchStatus(w http.ResponseWriter, r *http.Request) {
	if s.Dispatch == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"configured": false, "signedIn": false})
		return
	}
	s.writeJSON(w, http.StatusOK, s.Dispatch.Status())
}

// POST /api/v1/dispatch/signin: the hosted sign-in page to open.
func (s *Server) handleDispatchSignIn(w http.ResponseWriter, r *http.Request) {
	if s.Dispatch == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Dispatch sign-in is not set up on this Mac.", nil)
		return
	}
	u, err := s.Dispatch.Start()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"url": u})
}

// POST /api/v1/dispatch/check: re-check access now (normally every 10 min).
func (s *Server) handleDispatchCheck(w http.ResponseWriter, r *http.Request) {
	if s.Dispatch == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"configured": false, "signedIn": false})
		return
	}
	_ = s.Dispatch.Check(r.Context())
	s.writeJSON(w, http.StatusOK, s.Dispatch.Status())
}

// POST /api/v1/dispatch/signout: revoke and forget.
func (s *Server) handleDispatchSignOut(w http.ResponseWriter, r *http.Request) {
	if s.Dispatch != nil {
		s.Dispatch.SignOut(r.Context())
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"signedIn": false})
}

// GET /auth/callback: where the hosted page sends the browser. Open (the
// browser has no token), protected by the single-use state and PKCE.
func (s *Server) handleDispatchCallback(w http.ResponseWriter, r *http.Request) {
	title, body := "Signed in to Dispatch", "You can close this tab and go back to Dispatch."
	if s.Dispatch == nil {
		title, body = "Not set up", "Dispatch sign-in is not set up on this Mac."
	} else if e := r.URL.Query().Get("error"); e != "" {
		s.Dispatch.SignOutQuiet("Sign-in was cancelled or refused.")
		title, body = "Not signed in", "Sign-in was cancelled or refused. You can close this tab."
	} else if id, err := s.Dispatch.Finish(r.Context(), r.URL.Query().Get("state"), r.URL.Query().Get("code")); err != nil {
		title, body = "Not signed in", err.Error()+". You can close this tab."
	} else {
		s.Log.Info("dispatch: signed in", "email", id.Email, "workspace", id.WorkspaceID)
		body = "Signed in as " + id.Email + ". You can close this tab and go back to Dispatch."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) +
		`</title><body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;color:#222"><div style="text-align:center"><h2>` +
		html.EscapeString(title) + `</h2><p>` + html.EscapeString(body) + `</p></div>`))
}
