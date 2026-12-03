package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * What belongs in a group or sub-group, in the person's own words.
 *
 * Two kinds of note, both read by the pass that files mail into groups (and by triage, which also names
 * the group), so the next mail follows them:
 *   - a definition, written by hand: "HDFC > Onboarding follow-ups: candidates HDFC HR chases about their
 *     pre-offer or onboarding kit".
 *   - a lesson, from moving a message to another group and saying why ("it is about UAN, not onboarding").
 *
 * The prompt is advice, not a rule: a model still decides, and a message you moved yourself stays where you
 * put it (spaces.go). Notes are sealed like the rest of the Inbox.
 */

// groupNotesBlock is the part of a filing prompt that carries the person's words, or "" with none. It is
// bounded: definitions first, then the newest lessons, so a long history cannot crowd out the mail itself.
func groupNotesBlock(notes []store.GroupNote) string {
	if len(notes) == 0 {
		return ""
	}
	var defs, lessons []string
	for _, n := range notes {
		where := n.Space
		if n.Issue != "" {
			where += " > " + n.Issue
		}
		switch n.Kind {
		case store.NoteDefinition:
			defs = append(defs, "- "+where+": "+truncateString(n.Body, 300))
		case store.NoteLesson:
			line := "- moved to " + where + " because: " + truncateString(n.Body, 200)
			if n.Context != "" {
				line += " (e.g. " + truncateString(n.Context, 80) + ")"
			}
			lessons = append(lessons, line)
		}
	}
	if len(lessons) > 25 {
		lessons = lessons[:25]
	}
	if len(defs) > 40 {
		defs = defs[:40]
	}
	var b strings.Builder
	b.WriteString("What the user says belongs where (follow this over your own guess; it is their words):\n")
	for _, d := range defs {
		b.WriteString(d + "\n")
	}
	if len(lessons) > 0 {
		b.WriteString("Corrections the user made by moving a message and saying why:\n")
		for _, l := range lessons {
			b.WriteString(l + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func (s *Server) groupNotesPrompt(ctx context.Context) string {
	notes, _ := s.Store.GroupNotes(ctx)
	return groupNotesBlock(notes)
}

// GET /api/v1/inbox/group-notes -> {notes: [...]}
func (s *Server) handleGroupNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := s.Store.GroupNotes(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the group notes.", err)
		return
	}
	if notes == nil {
		notes = []store.GroupNote{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
}

// PUT /api/v1/inbox/group-notes/definition {space, issue?, body}: what belongs in this group (empty body
// removes it).
func (s *Server) handleGroupDefinition(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Space string `json:"space"`
		Issue string `json:"issue"`
		Body  string `json:"body"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	space, issue := tidyName(body.Space, 40), tidyName(body.Issue, 80)
	text := strings.TrimSpace(body.Body)
	if space == "" || space == noGroup || space == "Not sorted yet" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which group.", nil)
		return
	}
	if len(text) > 600 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Keep it to a few lines (600 characters).", nil)
		return
	}
	if err := s.Store.SetGroupDefinition(r.Context(), space, issue, text); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

// POST /api/v1/inbox/group-notes/lesson {itemId, space, issue?, why}: you moved this message into the group
// and said why. Kept so the next mail like it is filed the same way.
func (s *Server) handleGroupLesson(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ItemID string `json:"itemId"`
		Space  string `json:"space"`
		Issue  string `json:"issue"`
		Why    string `json:"why"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	space, issue := tidyName(body.Space, 40), tidyName(body.Issue, 80)
	why := strings.TrimSpace(body.Why)
	if space == "" || space == noGroup || space == "Not sorted yet" || len(why) < 2 || len(why) > 600 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which group and a few words about why.", nil)
		return
	}
	about := ""
	if it, err := s.Store.InboxItem(r.Context(), body.ItemID); err == nil {
		about = it.Title
		if from := headerLineValue(it.FullContent, "From: "); from != "" {
			about = it.Title + " from " + from
		}
	}
	n, err := s.Store.AddGroupLesson(r.Context(), space, issue, why, about)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save it.", err)
		return
	}
	// Filters that would file the next mail like this one in code. Only proposed: nothing is saved as a rule.
	proposals := []FilterProposal{}
	if it, err := s.Store.InboxItem(r.Context(), body.ItemID); err == nil && it != nil {
		proposals = s.proposeFilters(r.Context(), it, space, issue, why)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "note": n, "proposals": proposals})
}

// DELETE /api/v1/inbox/group-notes/{id}
func (s *Server) handleGroupNoteDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteGroupNote(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not forget it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
