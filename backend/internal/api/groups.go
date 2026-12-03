package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Group endpoints. Groups are Manager-owned organization: nothing here touches a
// jcode session, and deleting a group only removes the arrangement.

func (s *Server) failGroupError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrGroupNotFound):
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That group does not exist.", err)
	case errors.Is(err, store.ErrGroupCycle):
		// A specific message, because the user just dragged something and needs to
		// know why it snapped back.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
			"A group cannot be moved inside itself.", err)
	case errors.Is(err, store.ErrGroupDepth):
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
			"Groups cannot be nested any deeper.", err)
	default:
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
			"Could not save the group change.", err)
	}
}

// handleListGroups returns the full hierarchy, each group carrying its session ids.
func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	tree, err := s.Store.GroupTree(r.Context(), "local")
	if err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": tree})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string  `json:"name"`
		ParentID *string `json:"parentId"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A group name is required.", nil)
		return
	}
	// An empty string is not a parent; treat it as the root rather than as a
	// group whose id happens to be "".
	if body.ParentID != nil && strings.TrimSpace(*body.ParentID) == "" {
		body.ParentID = nil
	}

	group, err := s.Store.CreateGroup(r.Context(), "local", body.Name, body.ParentID)
	if err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, group)
}

func (s *Server) handlePatchGroup(w http.ResponseWriter, r *http.Request) {
	var patch store.GroupPatch
	if !s.decode(w, r, &patch) {
		return
	}
	group, err := s.Store.UpdateGroup(r.Context(), "local", r.PathValue("id"), patch)
	if err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, group)
}

// handleMoveGroup renests a group, which is what dragging a group produces.
func (s *Server) handleMoveGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ParentID *string `json:"parentId"`
		Position *int    `json:"position"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if body.ParentID != nil && strings.TrimSpace(*body.ParentID) == "" {
		body.ParentID = nil
	}

	if err := s.Store.MoveGroup(r.Context(), "local", r.PathValue("id"), body.ParentID, body.Position); err != nil {
		s.failGroupError(w, r, err)
		return
	}
	group, err := s.Store.Group(r.Context(), "local", r.PathValue("id"))
	if err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, group)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteGroup(r.Context(), "local", r.PathValue("id")); err != nil {
		s.failGroupError(w, r, err)
		return
	}
	// Deleting a group removes its subtree and its memberships. No jcode session
	// is affected: those sessions become ungrouped.
	s.writeJSON(w, http.StatusOK, map[string]any{
		"removed": true,
		"note":    "Sessions in this group are now ungrouped. No jcode session was deleted.",
	})
}

// handleReorderGroups sets sibling order after a drag within one level.
func (s *Server) handleReorderGroups(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OrderedIDs []string `json:"orderedIds"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.OrderedIDs) == 0 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "No group order was supplied.", nil)
		return
	}
	if err := s.Store.ReorderGroups(r.Context(), "local", body.OrderedIDs); err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"reordered": len(body.OrderedIDs)})
}

// handleAssignSession moves a session into a group, which is what dropping a
// session onto a group produces. An empty groupId ungroups it.
func (s *Server) handleAssignSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GroupID  string `json:"groupId"`
		Position *int   `json:"position"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	sessionID := r.PathValue("id")
	if err := s.Store.AssignSession(r.Context(), "local", sessionID, strings.TrimSpace(body.GroupID), body.Position); err != nil {
		s.failGroupError(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": sessionID,
		"groupId":   body.GroupID,
	})
}
