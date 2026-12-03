package api

import (
	"errors"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/*
 * Changing a memory the agent has stored.
 *
 * The panel has shown a project's memories for a while and could do nothing
 * about them: a wrong one stayed wrong, kept being retrieved, and kept
 * steering the agent. The only remedy was to find jcode's own file and edit it
 * by hand.
 *
 * These are not session endpoints even though the UI reaches them from a
 * session's panel. A memory belongs to a project and is shared by every
 * session in it, so keying the route on a session id would suggest deleting
 * one only affects that session. It does not.
 *
 * Permission is PermManageMetadata rather than PermReadSession: this writes to
 * the user's own store, and it is the same permission that renames and files
 * things elsewhere in the Manager.
 */

func (s *Server) failMemoryError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, insights.ErrMemoryNotFound):
		// Not found rather than a server error: the usual cause is a memory
		// another session already deleted, and the panel simply needs to reload.
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"That memory is no longer stored.", err)
	default:
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not change that memory.", err)
	}
}

/*
 * handleReviewMemories lists the memories worth a second look.
 *
 * Not scoped to a session or a project: duplication across projects is exactly
 * the case a narrower scope would miss, and it is the most common one.
 */
func (s *Server) handleReviewMemories(w http.ResponseWriter, r *http.Request) {
	list, err := s.insightsRoot().MemoriesToReview(100)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read the memory store.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, list)
}

// handleUpdateMemory rewrites one memory's text.
func (s *Server) handleUpdateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if !s.decodeLimited(w, r, &body, 1<<20) {
		return
	}

	updated, err := s.insightsRoot().UpdateMemory(r.PathValue("id"), body.Content)
	if err != nil {
		if errors.Is(err, insights.ErrMemoryNotFound) {
			s.failMemoryError(w, r, err)
			return
		}
		// An empty memory is the other way this fails, and it is the caller's
		// mistake rather than the machine's.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A memory cannot be empty. Delete it instead.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, updated)
}

/*
 * handleDeleteMemory removes a memory outright.
 *
 * A hard delete. Marking it inactive is the obvious gentler option and does
 * not work: jcode's own CLI still lists and searches an inactive memory, so
 * the Manager would hide it here while the agent went on being steered by it.
 */
func (s *Server) handleDeleteMemory(w http.ResponseWriter, r *http.Request) {
	if err := s.insightsRoot().DeleteMemory(r.PathValue("id")); err != nil {
		s.failMemoryError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}
