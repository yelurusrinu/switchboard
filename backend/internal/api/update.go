package api

import (
	"context"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// GET /api/v1/update: the running version, the newest one, and whether it
// can install itself here.
func (s *Server) handleUpdateState(w http.ResponseWriter, r *http.Request) {
	if s.Updater == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "available": false, "installable": false})
		return
	}
	s.writeJSON(w, http.StatusOK, s.Updater.Snapshot())
}

// POST /api/v1/update/check: check now.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.Updater == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Updates are for the desktop app.", nil)
		return
	}
	st, _ := s.Updater.Check(r.Context())
	st = s.Updater.Snapshot()
	s.writeJSON(w, http.StatusOK, st)
}

// POST /api/v1/update/install: download, verify, swap. The page then asks the
// shell to restart into it.
func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if s.Updater == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Updates are for the desktop app.", nil)
		return
	}
	if err := s.Updater.Install(context.WithoutCancel(r.Context())); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, s.Updater.Snapshot())
}
