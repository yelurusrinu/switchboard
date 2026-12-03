package api

import (
	"context"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/speechsetup"
)

/**
 * Dictation setup, for the Mac app's onboarding (internal/speechsetup).
 *
 * Only on the desktop app (local trust), where the speech engine, the model
 * and the microphone are on the same Mac. A hosted server has its own speech
 * server (docs/DEPLOYMENT.md) and nothing here to set up.
 */

// Speech is the manager that sets dictation up, set by main on a desktop app.
// Nil elsewhere: every route below then says there is nothing to set up.

func (s *Server) speechManager(w http.ResponseWriter, r *http.Request) *speechsetup.Manager {
	if !s.LocalTrust || s.Speech == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Dictation is set up in the Mac app.", nil)
		return nil
	}
	return s.Speech
}

// GET /api/v1/speech/setup: what is there, what is missing, how far along.
func (s *Server) handleSpeechSetupStatus(w http.ResponseWriter, r *http.Request) {
	m := s.speechManager(w, r)
	if m == nil {
		return
	}
	s.writeJSON(w, http.StatusOK, m.Status())
}

// POST /api/v1/speech/setup: set it up now (a retry after a failure too).
func (s *Server) handleSpeechSetupStart(w http.ResponseWriter, r *http.Request) {
	m := s.speechManager(w, r)
	if m == nil {
		return
	}
	m.Reset()
	ctx := s.speechCtx
	if ctx == nil {
		ctx = context.Background()
	}
	m.Ensure(ctx)
	s.writeJSON(w, http.StatusAccepted, m.Status())
}

// SetSpeechContext gives the setup the server's lifetime, so it stops with it.
func (s *Server) SetSpeechContext(ctx context.Context) { s.speechCtx = ctx }
