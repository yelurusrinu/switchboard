package api

/**
 * Sharing a session with a person or a team.
 *
 * Sessions became private to whoever created them, which is right, and left
 * the obvious gap: two people working on the same problem had no way to look
 * at the same transcript. The table and the visibility check landed with the
 * boundary so it would be written once; these are the routes that make it
 * reachable.
 *
 * Sharing is read access to an existing session, not co-ownership. The
 * recipient can open it and follow along. Whether they may also send a prompt
 * is deliberately not asked here: it is the same question as write access to a
 * project, which belongs with the per-team roles in ADR 011 phase 2, and
 * answering it casually here would set a precedent that is hard to withdraw.
 */

import (
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * requireSessionOwner allows the creator, and the super administrator.
 *
 * Not the same test as being able to see a session. Somebody a session was
 * shared with can open it, and must not be able to share it onwards: that
 * would make a single grant transitive and there would be no way to tell, from
 * the owner's side, who could actually read their work.
 *
 * A session with no owner is nobody's to share. That is the pre-ownership
 * backlog, and `cmd/claim` is how those get an owner.
 */
func (s *Server) requireSessionOwner(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(store.PermReadSession, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		user := userFrom(r.Context())
		if user == nil || id == "" {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such session.", nil)
			return
		}

		owner, err := s.Store.SessionOwner(r.Context(), "local", id)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
				"Could not check who owns that session.", err)
			return
		}

		if owner == user.ID || store.Can(user.Role, store.PermViewAllSessions) {
			next(w, r)
			return
		}

		/**
		 * 404 for both "not yours" and "does not exist", the same as
		 * requireSessionAccess.
		 *
		 * A 403 here would confirm the session exists to anyone holding an id,
		 * which is the fact the boundary is protecting.
		 */
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such session.", nil)
	})
}

// handleSessionShares lists who a session has been shared with.
func (s *Server) handleSessionShares(w http.ResponseWriter, r *http.Request) {
	shares, err := s.Store.SessionShares(r.Context(), "local", r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read who this is shared with.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": shares})
}

/**
 * handleShareSession grants a person or a team access.
 *
 * Repeating a grant is not an error. The underlying insert ignores conflicts,
 * so sharing twice leaves one row: a share button that fails the second time
 * is a worse experience than one that is simply idempotent.
 */
func (s *Server) handleShareSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// "user" or "team".
		SubjectKind string `json:"subjectKind"`
		SubjectID   string `json:"subjectId"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	kind := strings.TrimSpace(body.SubjectKind)
	subject := strings.TrimSpace(body.SubjectID)
	if kind != store.ShareWithUser && kind != store.ShareWithTeam {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A session can be shared with a user or a team.", nil)
		return
	}
	if subject == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Choose who to share with.", nil)
		return
	}

	user := userFrom(r.Context())
	sessionID := r.PathValue("id")

	/**
	 * Sharing with yourself is refused rather than silently stored.
	 *
	 * It does nothing — the owner can already see it — so a row would be a
	 * permanent entry in the list saying something untrue about who has
	 * access.
	 */
	if kind == store.ShareWithUser && user != nil && subject == user.ID {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"This session is already yours.", nil)
		return
	}

	/**
	 * The subject has to exist.
	 *
	 * Without this a typo becomes a row that grants access to nobody and looks
	 * like it grants access to somebody, and deleting a user would leave the
	 * same dangling grant if their id were ever reissued.
	 */
	if err := s.subjectExists(r, kind, subject); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), nil)
		return
	}

	sharedBy := ""
	if user != nil {
		sharedBy = user.ID
	}
	if err := s.Store.ShareSession(r.Context(), "local", sessionID, kind, subject, sharedBy); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not share this session.", err)
		return
	}

	shares, err := s.Store.SessionShares(r.Context(), "local", sessionID)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Shared, but could not read the list back.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": shares})
}

// handleUnshareSession withdraws a grant.
func (s *Server) handleUnshareSession(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != store.ShareWithUser && kind != store.ShareWithTeam {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A session can be shared with a user or a team.", nil)
		return
	}
	// Withdrawing a grant that is not there succeeds: the caller asked for a
	// state, and that state is already true.
	if err := s.Store.UnshareSession(r.Context(), "local", r.PathValue("id"), kind, r.PathValue("subjectId")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not stop sharing this session.", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// subjectExists checks that a share is aimed at a real account or team.
func (s *Server) subjectExists(r *http.Request, kind, id string) error {
	if kind == store.ShareWithUser {
		users, err := s.Store.Users(r.Context())
		if err != nil {
			return err
		}
		for _, u := range users {
			if u.ID == id {
				return nil
			}
		}
		return errNoSuchSubject("person")
	}

	teams, err := s.Store.Teams(r.Context())
	if err != nil {
		return err
	}
	for _, t := range teams {
		if t.ID == id {
			return nil
		}
	}
	return errNoSuchSubject("team")
}

type errNoSuchSubject string

func (e errNoSuchSubject) Error() string {
	return "No such " + string(e) + "."
}

/**
 * handleShareableSubjects lists who a session could be shared with.
 *
 * The people and teams on this install, for the share control to offer. Behind
 * session ownership rather than MANAGE_USERS, because choosing a colleague from
 * a list is not administering accounts, and requiring the admin permission
 * would mean only admins could share.
 *
 * Names and ids only. Roles and email addresses are account administration and
 * are not needed to pick somebody.
 */
func (s *Server) handleShareableSubjects(w http.ResponseWriter, r *http.Request) {
	caller := userFrom(r.Context())

	users, err := s.Store.Users(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not list people.", err)
		return
	}
	people := make([]map[string]string, 0, len(users))
	for _, u := range users {
		// Not yourself: you already have it, and sharing with yourself is
		// refused above, so offering it would be offering an error.
		if caller != nil && u.ID == caller.ID {
			continue
		}
		people = append(people, map[string]string{"id": u.ID, "name": u.Name})
	}

	teams, err := s.Store.Teams(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not list teams.", err)
		return
	}
	groups := make([]map[string]string, 0, len(teams))
	for _, t := range teams {
		groups = append(groups, map[string]string{"id": t.ID, "name": t.Name})
	}

	s.writeJSON(w, http.StatusOK, map[string]any{"users": people, "teams": groups})
}
