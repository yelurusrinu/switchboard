package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Docs: shareable documents that belong to a session (docs/PLAN-docs.md).
 *
 * Who may do what, decided once in docDoor:
 *   read    anyone who can see the doc's session; a loose doc (no session) only its owner
 *   edit    the same people (a person editing adds a version, so nothing is lost)
 *   share   only the owner, or the super administrator: a link is a grant
 *   delete  only the owner, or the super administrator
 * A doc the person may not see answers 404, the same as a missing one, so an id proves nothing.
 *
 * The share link (/api/v1/shared-docs/{token}) needs a signed-in user of this server and shows the doc read
 * only. It is not a public page: that needs a hosted copy.
 */

type docAccess int

const (
	docRead docAccess = iota
	docOwn
)

// docDoor loads the doc and checks the caller may act on it, writing the failure itself. ok is false when it did.
func (s *Server) docDoor(w http.ResponseWriter, r *http.Request, id string, need docAccess) (store.Doc, bool) {
	d, err := s.Store.Doc(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrDocNotFound) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such doc.", nil)
		} else {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read that doc.", err)
		}
		return d, false
	}
	user := userFrom(r.Context())
	super := user != nil && store.Can(user.Role, store.PermViewAllSessions)
	owner := user != nil && d.Owner != "" && d.Owner == user.ID
	canSee := super || owner
	if !canSee && d.SessionID != "" {
		ok, err := s.Store.CanSeeSession(r.Context(), user, "local", d.SessionID)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not check access to that doc.", err)
			return d, false
		}
		canSee = ok
	}
	if !canSee || (need == docOwn && !super && !owner) {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such doc.", nil)
		return d, false
	}
	// The link goes to the people who may share, nobody else.
	if !super && !owner {
		d.ShareToken = ""
	}
	return d, true
}

func (s *Server) failDoc(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrDocNotFound):
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such doc.", nil)
	case errors.Is(err, store.ErrDocTooBig), errors.Is(err, store.ErrDocEmpty):
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), nil)
	default:
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that doc.", err)
	}
}

// handleSessionDocs lists a session's docs (the route is guarded by the session check).
func (s *Server) handleSessionDocs(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Docs(r.Context(), r.PathValue("id"), "")
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": s.docsForCaller(r, list)})
}

// docsForCaller drops the share link from every row the caller does not own.
func (s *Server) docsForCaller(r *http.Request, list []store.Doc) []store.Doc {
	user := userFrom(r.Context())
	super := user != nil && store.Can(user.Role, store.PermViewAllSessions)
	for i := range list {
		if !super && (user == nil || list[i].Owner != user.ID) {
			list[i].ShareToken = ""
		}
	}
	return list
}

// handleAllDocs lists every doc the caller may see, newest first. ?q= matches the title.
func (s *Server) handleAllDocs(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Docs(r.Context(), "", r.URL.Query().Get("q"))
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	user := userFrom(r.Context())
	visible, unrestricted, err := s.Store.VisibleSessionIDs(r.Context(), user, "local")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not check what you may see.", err)
		return
	}
	out := make([]store.Doc, 0, len(list))
	for _, d := range list {
		mine := user != nil && d.Owner != "" && d.Owner == user.ID
		if unrestricted || mine || (d.SessionID != "" && visible[d.SessionID]) {
			out = append(out, d)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": s.docsForCaller(r, out)})
}

type docBody struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Kind    string `json:"kind"`
	Note    string `json:"note"`
}

// handleCreateSessionDoc makes a doc in a session (the route is guarded by the session check).
func (s *Server) handleCreateSessionDoc(w http.ResponseWriter, r *http.Request) {
	var b docBody
	if !s.decodeLimited(w, r, &b, store.MaxDocBytes+64*1024) {
		return
	}
	owner := ""
	if u := userFrom(r.Context()); u != nil {
		owner = u.ID
	}
	d, err := s.Store.SaveDoc(r.Context(), store.Doc{SessionID: r.PathValue("id"), Title: b.Title, Content: b.Content, Kind: b.Kind, Owner: owner, By: store.DocByPerson}, b.Note)
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, d)
}

func (s *Server) handleDoc(w http.ResponseWriter, r *http.Request) {
	if d, ok := s.docDoor(w, r, r.PathValue("docId"), docRead); ok {
		s.writeJSON(w, http.StatusOK, d)
	}
}

// handleSaveDoc adds a version (a person editing).
func (s *Server) handleSaveDoc(w http.ResponseWriter, r *http.Request) {
	cur, ok := s.docDoor(w, r, r.PathValue("docId"), docRead)
	if !ok {
		return
	}
	var b docBody
	if !s.decodeLimited(w, r, &b, store.MaxDocBytes+64*1024) {
		return
	}
	if strings.TrimSpace(b.Title) == "" {
		b.Title = cur.Title
	}
	if b.Kind == "" {
		b.Kind = cur.Kind
	}
	d, err := s.Store.SaveDoc(r.Context(), store.Doc{ID: cur.ID, Title: b.Title, Content: b.Content, Kind: b.Kind, By: store.DocByPerson}, b.Note)
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	d.Shared, d.ShareToken = cur.Shared, cur.ShareToken
	s.writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleDocVersions(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docDoor(w, r, r.PathValue("docId"), docRead)
	if !ok {
		return
	}
	vs, err := s.Store.DocVersions(r.Context(), d.ID)
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": vs})
}

func (s *Server) handleRestoreDoc(w http.ResponseWriter, r *http.Request) {
	cur, ok := s.docDoor(w, r, r.PathValue("docId"), docRead)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Which version?", nil)
		return
	}
	d, err := s.Store.RestoreDoc(r.Context(), cur.ID, n, store.DocByPerson)
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, d)
}

// handleShareDoc switches the share link on or off. Owner only.
func (s *Server) handleShareDoc(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docDoor(w, r, r.PathValue("docId"), docOwn)
	if !ok {
		return
	}
	var b struct {
		On bool `json:"on"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	token, err := s.Store.ShareDoc(r.Context(), d.ID, b.On)
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"shared": token != "", "shareToken": token})
}

// handleDeleteDoc removes a doc and its history. Owner only.
func (s *Server) handleDeleteDoc(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docDoor(w, r, r.PathValue("docId"), docOwn)
	if !ok {
		return
	}
	if err := s.Store.DeleteDoc(r.Context(), d.ID); err != nil {
		s.failDoc(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSharedDoc opens a doc by its share link, read only, for anyone signed in to this server.
func (s *Server) handleSharedDoc(w http.ResponseWriter, r *http.Request) {
	d, err := s.Store.DocByShareToken(r.Context(), r.PathValue("token"))
	if err != nil {
		s.failDoc(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, d)
}

// handleMoveDoc files a doc under a session you can see (or takes it out of one). Owner only: a doc an agent
// saved with no session id is unfiled until its owner puts it somewhere.
func (s *Server) handleMoveDoc(w http.ResponseWriter, r *http.Request) {
	d, ok := s.docDoor(w, r, r.PathValue("docId"), docOwn)
	if !ok {
		return
	}
	var b struct {
		SessionID string `json:"sessionId"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	target := strings.TrimSpace(b.SessionID)
	if target != "" {
		// Only into a session the caller may see: otherwise this would be a way to push a doc into somebody's panel.
		allowed, err := s.Store.CanSeeSession(r.Context(), userFrom(r.Context()), "local", target)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not check that session.", err)
			return
		}
		if !allowed {
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such session.", nil)
			return
		}
	}
	if err := s.Store.MoveDoc(r.Context(), d.ID, target); err != nil {
		s.failDoc(w, r, err)
		return
	}
	d.SessionID = target
	s.writeJSON(w, http.StatusOK, d)
}
