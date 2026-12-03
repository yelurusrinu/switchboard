package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Prompt templates (ROADMAP S4).
 *
 *   GET    /templates            yours and the shared ones, most used first
 *   POST   /templates            {name, body, shared}
 *   PUT    /templates/{id}       your own
 *   DELETE /templates/{id}       your own
 *   POST   /templates/{id}/used  counts an insert
 */
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Templates(r.Context(), userID(userFrom(r.Context())))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read templates.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleTemplateSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string `json:"name"`
		Body   string `json:"body"`
		Shared bool   `json:"shared"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	t, err := s.Store.SaveTemplate(r.Context(), store.Template{ID: r.PathValue("id"), Owner: userID(userFrom(r.Context())), Name: body.Name, Body: body.Body, Shared: body.Shared})
	if errors.Is(err, sql.ErrNoRows) {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That template is not yours to change.", err)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleTemplateDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteTemplate(r.Context(), r.PathValue("id"), userID(userFrom(r.Context()))); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That template is not yours to delete.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTemplateUsed(w http.ResponseWriter, r *http.Request) {
	s.Store.UseTemplate(r.Context(), r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
