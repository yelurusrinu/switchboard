package api

import (
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * handleForkSession copies a jcode session into a new one (ROADMAP S1).
 *
 * The copy is named "<original> (fork)", owned by whoever forked it, and put
 * in the same group as the original, so it sits beside it in the sidebar.
 * Claude Code and Codex sessions are refused: their CLIs resume a session by
 * id but cannot copy one, so there is nothing honest to offer (question 11).
 */
func (s *Server) handleForkSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.isClaudeSession(id) || s.isCodexSession(id) {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			"Only jcode sessions can be forked.", nil)
		return
	}
	if s.Sessions == nil {
		s.fail(w, r, http.StatusServiceUnavailable, sessions.CodeServerConnectionFailed,
			"Not connected to jcode.", nil)
		return
	}
	watcher, err := s.Sessions.Open(r.Context(), id)
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	forked, err := watcher.Fork(r.Context())
	if err != nil {
		s.failFromHarness(w, r, err)
		return
	}

	// Name: the original's display name, else its title, else its short id.
	original := ""
	if md, err := s.Store.SessionMetadata(r.Context(), "local", id); err == nil && md != nil {
		original = strings.TrimSpace(md.DisplayName)
	}
	if original == "" {
		if sum, found, err := s.Sessions.SummaryFor(r.Context(), id); err == nil && found {
			original = strings.TrimSpace(sum.Title)
		}
	}
	if original == "" {
		original = shortSessionName(id)
	}
	name := original + " (fork)"
	if _, err := s.Store.UpdateSessionMetadata(r.Context(), "local", forked.SessionID, store.MetadataPatch{DisplayName: &name}); err != nil {
		s.Log.Warn("could not name the fork", "session", forked.SessionID, "error", err)
	}
	if user := userFrom(r.Context()); user != nil {
		if err := s.Store.SetSessionOwner(r.Context(), "local", forked.SessionID, user.ID, ""); err != nil {
			s.Log.Warn("could not record fork ownership", "session", forked.SessionID, "error", err)
		}
	}
	if groups, err := s.Store.SessionGroups(r.Context(), "local"); err == nil {
		if group := groups[id]; group != "" {
			if err := s.Store.AssignSession(r.Context(), "local", forked.SessionID, group, nil); err != nil {
				s.Log.Warn("could not group the fork", "session", forked.SessionID, "error", err)
			}
		}
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"sessionId":  forked.SessionID,
		"name":       name,
		"workingDir": forked.WorkingDir,
		"forkedFrom": id,
	})
}

// shortSessionName is jcode's readable middle segment: "dog" in session_dog_1_x.
func shortSessionName(id string) string {
	parts := strings.Split(id, "_")
	if len(parts) > 1 {
		return parts[1]
	}
	return id
}
