package api

import (
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/hubclient"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// The Mac's side of the hub (hubclient). Local routes the app's own screens use: where it stands, set the domain, sign in, pull now.

// GET /api/v1/hub/status
func (s *Server) handleHubStatus(w http.ResponseWriter, r *http.Request) {
	if s.HubClient == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	st := s.HubClient.Status()
	s.writeJSON(w, http.StatusOK, map[string]any{"available": true, "status": st, "defaultDomain": hubclient.DefaultDomain()})
}

// POST /api/v1/hub/domain {domain}
func (s *Server) handleHubSetDomain(w http.ResponseWriter, r *http.Request) {
	if s.HubClient == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Not available here.", nil)
		return
	}
	var body struct {
		Domain string `json:"domain"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if err := s.HubClient.SetDomain(body.Domain); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"status": s.HubClient.Status()})
}

// POST /api/v1/hub/signin: the address to open in the browser. The app then waits by itself.
func (s *Server) handleHubSignInStart(w http.ResponseWriter, r *http.Request) {
	if s.HubClient == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Not available here.", nil)
		return
	}
	u, err := s.HubClient.Start(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"url": u})
}

// POST /api/v1/hub/signout
func (s *Server) handleHubSignOutLocal(w http.ResponseWriter, r *http.Request) {
	if s.HubClient != nil {
		s.HubClient.SignOut()
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /api/v1/hub/pull: pull the setup file now.
func (s *Server) handleHubPullNow(w http.ResponseWriter, r *http.Request) {
	if s.HubClient == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Not available here.", nil)
		return
	}
	if err := s.HubClient.PullConfig(r.Context()); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"status": s.HubClient.Status()})
}
