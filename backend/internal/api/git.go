package api

import (
	"errors"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/*
 * What a session changed on disk.
 *
 * The transcript says what an agent did; this says what it left behind. They
 * are different questions, and the second is the one asked before trusting the
 * first: a session reporting success while leaving forty modified files is not
 * the same as one that touched three.
 *
 * Read-only, deliberately. There is no stage, commit or checkout here, because
 * a management pane that can quietly alter a repository is a far larger
 * promise than one that reports on it.
 *
 * PermReadSession rather than a permission of its own: this exposes nothing a
 * reader could not already see by opening the session's files.
 */

// handleSessionGit reports git's view of a session's working directory.
func (s *Server) handleSessionGit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil {
		// A session the Manager cannot resolve is not a git failure, and the
		// panel beside a transcript must never be the reason it cannot be read.
		s.Log.Debug("could not resolve a working directory for git", "session", id, "error", err)
		s.writeJSON(w, http.StatusOK, &insights.GitStatus{Files: []insights.GitFileChange{}})
		return
	}

	status, err := insights.GitStatusFor(r.Context(), dir)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read the repository.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, status)
}

/*
 * handleSessionGitDiff returns the diff for one path.
 *
 * Separate from the status because a status is small and a diff is not:
 * fetching every diff to draw a list would send megabytes to describe a panel
 * nobody has opened.
 */
func (s *Server) handleSessionGitDiff(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path := r.URL.Query().Get("path")
	if path == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Name the file to show a diff for.", nil)
		return
	}

	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil || dir == "" {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"That session has no working directory.", err)
		return
	}

	diff, err := insights.GitDiffFor(r.Context(), dir, path, r.URL.Query().Get("staged") == "true")
	if err != nil {
		/*
		 * A traversal is refused as a bad request and logged, because it is a
		 * different event from "there is nothing here": one is a client
		 * mistake or worse, the other is an ordinary answer.
		 */
		if errors.Is(err, insights.ErrPathOutsideSession) {
			s.Log.Warn("refused a git diff outside the session directory",
				"session", id, "path", path)
			s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
				"That path is outside the session's directory.", nil)
			return
		}
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"No diff is available for that file.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"path": path, "diff": diff})
}
