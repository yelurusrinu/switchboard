package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Teams: who works together, and on what.
 *
 * Administration is admin-only, which is deliberate and slightly stricter than
 * it needs to be. Team membership decides who can write where, so being able
 * to add yourself to a team is being able to grant yourself write access; a
 * team lead who could manage their own team could also quietly promote
 * themselves on it. That can be relaxed later with an explicit team-lead role.
 * It cannot be tightened later without taking something away from people who
 * had it.
 *
 * Reading is different. Everyone can see the teams they belong to, because a
 * person needs to know which hat they are wearing when they open a session,
 * and hiding that only makes the product confusing.
 */

// handleListTeams returns every team. Administrators only: the full list is a
// map of the organisation, and it is the roster an attacker would want first.
func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := s.Store.Teams(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read the teams.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": teams})
}

/**
 * handleMyTeams returns the teams the caller belongs to, with their role in
 * each.
 *
 * Not admin-gated, and it must not be: this is how the UI knows whether to
 * offer a Send button. Callers see only their own memberships, so it discloses
 * nothing about anyone else.
 */
func (s *Server) handleMyTeams(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	if user == nil {
		s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "Sign in first.", nil)
		return
	}
	memberships, err := s.Store.TeamsForUser(r.Context(), user.ID)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not read your teams.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items": memberships,
		// The account role too, because a person with no memberships still has
		// one, and the UI would otherwise have to infer it from an empty list.
		"accountRole": user.Role,
	})
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	team, err := s.Store.CreateTeam(r.Context(), body.Name, body.Description)
	if err != nil {
		s.failTeam(w, r, err)
		return
	}
	s.Log.Info("team created", "team", team.Name, "slug", team.Slug)
	s.writeJSON(w, http.StatusCreated, team)
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Store.DeleteTeam(r.Context(), id); err != nil {
		s.failTeam(w, r, err)
		return
	}
	s.Log.Info("team deleted", "team", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTeamMembers(w http.ResponseWriter, r *http.Request) {
	members, err := s.Store.TeamMembers(r.Context(), r.PathValue("id"))
	if err != nil {
		s.failTeam(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": members})
}

/**
 * handleAddTeamMember puts someone in a team, or changes their role in it.
 *
 * One endpoint for both, because the store upserts: a role change that was a
 * delete followed by an insert could fail between the two and leave a person
 * in neither state.
 */
func (s *Server) handleAddTeamMember(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID string `json:"userId"`
		Role   string `json:"role"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	role := strings.TrimSpace(body.Role)
	if role == "" {
		// Defaulting to the narrower of the two working roles. A missing field
		// should not grant write access.
		role = store.RoleOperator
	}

	if err := s.Store.AddTeamMember(r.Context(), r.PathValue("id"), body.UserID, role); err != nil {
		s.failTeam(w, r, err)
		return
	}
	s.Log.Info("team membership set", "team", r.PathValue("id"), "user", body.UserID, "role", role)
	s.writeJSON(w, http.StatusOK, map[string]any{"added": true})
}

func (s *Server) handleRemoveTeamMember(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.RemoveTeamMember(r.Context(), r.PathValue("id"), r.PathValue("userId")); err != nil {
		s.failTeam(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSetTeamProject links a project to a team at an access level.
func (s *Server) handleSetTeamProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProjectID string `json:"projectId"`
		Access    string `json:"access"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	access := strings.TrimSpace(body.Access)
	if access == "" {
		// Same reasoning as the role above: absence must not mean write.
		access = store.AccessRead
	}

	if err := s.Store.SetTeamProject(r.Context(), r.PathValue("id"), body.ProjectID, access); err != nil {
		s.failTeam(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"linked": true})
}

func (s *Server) handleRemoveTeamProject(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.RemoveTeamProject(r.Context(), r.PathValue("id"), r.PathValue("projectId")); err != nil {
		s.failTeam(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// failTeam maps a store error to a status.
func (s *Server) failTeam(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrTeamNotFound):
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such team.", nil)
	case errors.Is(err, store.ErrUserNotFound):
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such account.", nil)
	case errors.Is(err, store.ErrNotAMember):
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
			"That account is not a member of this team.", nil)
	case errors.Is(err, store.ErrTeamExists):
		s.fail(w, r, http.StatusConflict, sessions.CodeInvalidInput,
			"A team with that name already exists.", nil)
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
	}
}
