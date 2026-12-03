package api

import (
	"errors"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/importer"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * handleParseImport reads a transcript exported by this app (Markdown or
 * JSON) and returns what it holds plus the context a new session should
 * start with. Nothing is created here: the UI previews the import, the user
 * picks a folder and runtime, and the ordinary create call carries the
 * context (jcode saves it without a turn; Claude Code and Codex receive it
 * ahead of the first prompt).
 */
func (s *Server) handleParseImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if !s.decodeLimited(w, r, &body, 8<<20) {
		return
	}
	transcript, err := importer.Parse([]byte(body.Content))
	if err != nil {
		msg := "That file is not a transcript exported from Dispatch (use Export as Markdown or JSON)."
		if !errors.Is(err, importer.ErrNotAnExport) {
			msg = err.Error()
		}
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, msg, err)
		return
	}
	if len(transcript.Entries) == 0 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That export has no messages to import.", nil)
		return
	}
	messages, tools := transcript.Summary()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"title":      transcript.Title,
		"sessionId":  transcript.SessionID,
		"workingDir": transcript.WorkingDir,
		"model":      transcript.Model,
		"format":     transcript.Format,
		"messages":   messages,
		"tools":      tools,
		"context":    transcript.Context(),
	})
}
