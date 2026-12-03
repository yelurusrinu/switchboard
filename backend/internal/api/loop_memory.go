package api

/**
 * Loop memory: what loops learn about a repository or feature, kept per folder.
 *
 * Every role of a new loop starts with the lessons for its folder (conventions, decisions, review points that were
 * turned down and why), so a fresh session is not a blank one. Once a night, Sleep reads each finished loop (accepted
 * or stopped) and keeps the few lessons worth carrying to the next. Lessons are short, at most 20 per folder (the
 * newest), and each can be forgotten from the loop's page. A lesson is a note, not a rule: roles are told to weigh it.
 */

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// loopLessonsBlock is the text put in front of a role: the folder's lessons, or nothing.
func loopLessonsBlock(notes []store.LoopMemoryNote) string {
	if len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("What earlier loops learned about this folder (notes, not rules: weigh them, and say so if one is out of date):\n")
	for _, n := range notes {
		b.WriteString("- " + n.Note + "\n")
	}
	return b.String() + "\n"
}

// loopTranscript is a finished loop as the distiller reads it: the work, then each hand-off, and how it ended.
func loopTranscript(l store.Loop, events []store.LoopEvent) string {
	var b strings.Builder
	b.WriteString("Loop: " + l.Name + "\nThe work: " + truncateString(l.Brief, 1500) + "\n\n")
	for _, e := range events {
		b.WriteString("[" + e.Role + " (" + e.Verdict + ")] " + truncateString(e.Text, 1200) + "\n\n")
	}
	b.WriteString("It ended: " + l.State + ". " + l.Note + "\n")
	return truncateString(b.String(), 14000)
}

// distillLoop asks the model for the lessons worth keeping. Swapped in tests.
var distillLoop = func(ctx context.Context, transcript string, have []store.LoopMemoryNote) ([]string, error) {
	var b strings.Builder
	b.WriteString("Below is a loop in which agents handed work back and forth (an author and a reviewer, a drafter and a checker). Read it and write the LESSONS worth carrying to the next loop in the same folder.\n\n")
	b.WriteString("A lesson is one short sentence (under 200 characters) about THIS repository, product or kind of work that a newcomer would not know: a convention, a decision and its reason, a kind of mistake that was caught, a review point that was turned down and why. It must still be true next month.\n")
	b.WriteString("NOT lessons: what this one loop did, names of people, ticket or PR numbers, dates, anything generic that any engineer knows, or anything already in the list below. If nothing qualifies, answer an empty list: that is the usual answer.\n\n")
	if len(have) > 0 {
		b.WriteString("Already kept:\n")
		for _, n := range have {
			b.WriteString("- " + n.Note + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("The loop:\n" + transcript + "\n\nAnswer with ONLY JSON: {\"lessons\":[\"...\"]} with at most 3 lessons.")
	callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	run, err := runAssistant(callCtx, "", b.String())
	if err != nil {
		return nil, err
	}
	start, end := strings.Index(run.Text, "{"), strings.LastIndex(run.Text, "}")
	if start < 0 || end <= start {
		return nil, errors.New("no answer came back")
	}
	var ans struct {
		Lessons []string `json:"lessons"`
	}
	if json.Unmarshal([]byte(run.Text[start:end+1]), &ans) != nil {
		return nil, errors.New("the answer was unreadable")
	}
	if len(ans.Lessons) > 3 {
		ans.Lessons = ans.Lessons[:3]
	}
	return ans.Lessons, nil
}

// DistillLoops reads each finished loop not yet read, once, and keeps its lessons. A loop whose reading fails is
// left for the next night; one with nothing to say is marked read all the same. Returns how many lessons were kept.
func (s *Server) DistillLoops(ctx context.Context) (int, error) {
	todo, err := s.Store.LoopsToLearnFrom(ctx)
	if err != nil {
		return 0, err
	}
	kept := 0
	for _, l := range todo {
		if strings.TrimSpace(l.Workdir) == "" {
			_ = s.Store.MarkLoopDistilled(ctx, l.ID)
			continue
		}
		events, _ := s.Store.LoopEvents(ctx, l.ID)
		if len(events) == 0 {
			_ = s.Store.MarkLoopDistilled(ctx, l.ID)
			continue
		}
		have, _ := s.Store.LoopMemory(ctx, l.Workdir)
		lessons, err := distillLoop(ctx, loopTranscript(l, events), have)
		if err != nil {
			if s.Log != nil {
				s.Log.Warn("loop memory: could not read a loop", "loop", l.ID, "error", err)
			}
			continue
		}
		n, _ := s.Store.AddLoopMemory(ctx, l.Workdir, l.ID, lessons)
		kept += n
		_ = s.Store.MarkLoopDistilled(ctx, l.ID)
	}
	return kept, nil
}

// GET /api/v1/loops/{id}/memory -> {notes: [...]}  (the lessons for the loop's folder)
func (s *Server) handleLoopMemory(w http.ResponseWriter, r *http.Request) {
	l, err := s.Store.Loop(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That loop is not there.", err)
		return
	}
	notes, _ := s.Store.LoopMemory(r.Context(), l.Workdir)
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
}

// DELETE /api/v1/loops/memory/{id}: forget one lesson.
func (s *Server) handleLoopMemoryForget(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.ForgetLoopMemory(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not forget it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"forgotten": true})
}
