package api

import (
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * Keep an email as a draft instead of sending it.
 *
 *   POST /api/v1/inbox/compose-save   {from, to, cc, bcc, subject, text}
 *       a NEW email, saved in that account's Drafts.
 *   POST /api/v1/inbox/items/{id}/reply-save   {text}
 *       a reply-all on that email thread, saved in the thread's Drafts.
 *
 * The pet's Send / Skip card gets a Draft button that calls these. Nothing is
 * sent to anyone: the draft waits in Gmail or Outlook for the person to finish.
 */
func (s *Server) handleInboxComposeSave(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
		From    string   `json:"from"`
		To      []string `json:"to"`
		Cc      []string `json:"cc"`
		Bcc     []string `json:"bcc"`
		Subject string   `json:"subject"`
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	if len(body.To)+len(body.Cc)+len(body.Bcc) > 100 || len(body.Subject) > 1000 || len(body.Text) > 100000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too long, or too many recipients.", nil)
		return
	}
	mb, err := body.body()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	mb.Text = strings.TrimSpace(body.Text)
	saved, err := s.Inbox.SaveNewMailDraft(r.Context(), body.From, inbox.NewMail{To: body.To, Cc: body.Cc, Bcc: body.Bcc, Subject: body.Subject, Body: mb})
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "draft": saved})
}

func (s *Server) handleInboxReplySave(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	if len(body.Text) > 100000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too long.", nil)
		return
	}
	mb, err := body.body()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	mb.Text = strings.TrimSpace(body.Text)
	saved, err := s.Inbox.SaveReplyMailDraft(r.Context(), r.PathValue("id"), mb)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "draft": saved})
}
