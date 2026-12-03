package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Two things a person does with the routine decision on one mail.
 *
 *   POST /api/v1/inbox/items/{id}/routine/try  -> {routines: [...], would: {id,name,reason}|null, matcher}
 *     A dry run on any mail, past ones too: which routine WOULD take it, and why. It uses the same matcher and the
 *     same filters as the real thing, except "arrived after the routine was made" (that is the point of trying a past
 *     mail). It starts no agent, saves nothing, and does not touch the decision already kept for the mail. Mail on an
 *     account where AI is off is refused.
 *
 *   PUT  /api/v1/inbox/items/{id}/routine {"routineId": "<id>"|""}
 *     "That is the wrong routine": the person's own choice for this mail, a routine or none, kept in place of the
 *     model's. It only changes who is meant to take THIS mail. It does not start a run (a mail that arrived before a
 *     routine was made, or that a run already took, is not taken again), and a routine's other safeguards stay.
 */

type routineTry struct {
	Considered []routineTryRow `json:"considered"`
	Would      *routineTryRow  `json:"would"`
	Matcher    string          `json:"matcher,omitempty"`
	Note       string          `json:"note,omitempty"`
}

type routineTryRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
	// Action is what starting it does: agent, done, ignore, snooze or task.
	Action string `json:"action,omitempty"`
}

// tryCandidates is the routines that could take a mail if it were new: enabled, and passing the group filter.
// It ignores the date and the "waiting on you" rule, which only decide whether a REAL run starts.
func tryCandidates(routines []store.Routine, space, issue string, it *store.InboxItem) []store.Routine {
	var out []store.Routine
	for _, r := range routines {
		if !r.Enabled {
			continue
		}
		if r.Space != "" && (space != r.Space || (r.Issue != "" && issue != r.Issue)) {
			continue
		}
		if !passesFilter(r.Match, it) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (s *Server) handleRoutineTry(w http.ResponseWriter, r *http.Request) {
	it, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	if !s.aiAllowed(r.Context(), it) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, noAIMessage, nil)
		return
	}
	routines, _ := s.Store.Routines(r.Context())
	var space, issue string
	if f, _ := s.Store.InboxSpacesAll(r.Context()); f[it.ID] != nil {
		space, issue = f[it.ID].Space, f[it.ID].Issue
	}
	cands := tryCandidates(routines, space, issue, it)
	out := routineTry{Considered: []routineTryRow{}}
	for _, c := range cands {
		out.Considered = append(out.Considered, routineTryRow{ID: c.ID, Name: c.Name, Action: c.Action})
	}
	switch {
	case len(cands) == 0:
		out.Note = "No routine passes its group filter for this message."
	case len(cands) == 1 && cands[0].Description == "":
		out.Would = &routineTryRow{ID: cands[0].ID, Name: cands[0].Name, Reason: pick(cands[0].Space == "", "Matches "+cands[0].Match, "Filed under "+cands[0].Space), Action: cands[0].Action}
		out.Matcher = "group"
	default:
		body := it.FullContent
		if body == "" {
			body = it.Summary
		}
		id, why, err := routineMatcher(r.Context(), mailText{ID: it.ID, Sender: it.Sender, Subject: it.Title, Body: body}, cands)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "The matcher could not be reached: "+err.Error(), err)
			return
		}
		out.Matcher = "model"
		out.Note = why
		for _, c := range cands {
			if c.ID == id {
				out.Would = &routineTryRow{ID: c.ID, Name: c.Name, Reason: why, Action: c.Action}
			}
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRoutineSetMatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RoutineID string `json:"routineId"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if it, err := s.Store.InboxItem(r.Context(), id); err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	body.RoutineID = strings.TrimSpace(body.RoutineID)
	m := store.RoutineMatch{ItemID: id, RoutineID: body.RoutineID, Matcher: "person"}
	if body.RoutineID == "" {
		m.Reason = "You said no routine fits"
	} else {
		var found *store.Routine
		rs, _ := s.Store.Routines(r.Context())
		for i := range rs {
			if rs[i].ID == body.RoutineID {
				found = &rs[i]
			}
		}
		if found == nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That routine is gone.", nil)
			return
		}
		m.Reason = "You chose this routine"
	}
	if err := s.Store.SetRoutineMatch(r.Context(), m); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"routineId": m.RoutineID, "reason": m.Reason})
}

// POST /api/v1/inbox/items/{id}/routine/start {"routineId": "..."}: the person says "run this routine on this message
// now", usually after Try said which one would take it. It is the same hand-over the automatic sweep makes (same brief,
// same run record, same draft check), so it shows in Executions and in the pet. What it skips is only what the
// sweep needs to be careful about on its own: the message may be old or already handled, and the hourly limit does
// not apply, because a person pressed the button. What it keeps: the routine must exist, AI must be allowed for this
// message, and a routine takes a message once (a second press says so instead of sending it twice).
func (s *Server) handleRoutineStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RoutineID string `json:"routineId"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	it, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	if !s.aiAllowed(r.Context(), it) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, noAIMessage, nil)
		return
	}
	rs, _ := s.Store.Routines(r.Context())
	var found *store.Routine
	for i := range rs {
		if rs[i].ID == strings.TrimSpace(body.RoutineID) {
			found = &rs[i]
		}
	}
	if found == nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That routine is gone.", nil)
		return
	}
	var space, issue string
	if f, _ := s.Store.InboxSpacesAll(r.Context()); f[it.ID] != nil {
		space, issue = f[it.ID].Space, f[it.ID].Issue
	}
	mail := routineMail{ID: it.ID, Title: it.Title, Pending: it.Status == store.InboxPending, Created: it.CreatedAt, Space: space, Issue: issue, Source: it.Source, AIAllowed: true, Item: it}
	started, why := s.startRoutineRun(r.Context(), *found, mail)
	switch why {
	case "":
	case "already":
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "This routine already took this message. See it in Toolkit → Routines → Executions.", nil)
		return
	case "unreachable":
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not reach the agent ("+found.AgentTitle+"). Check it is still there, then try again.", nil)
		return
	case "failed":
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "That routine could not do it. See Toolkit → Routines → Executions.", nil)
		return
	default:
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not start that.", nil)
		return
	}
	// Remembered as your choice for this message, so the card and the sweep agree on which routine has it.
	_ = s.Store.SetRoutineMatch(r.Context(), store.RoutineMatch{ItemID: it.ID, RoutineID: found.ID, Matcher: "person", Reason: "You started this routine"})
	// For a routine that does the thing itself, say what it did (the note on its run), not which agent has it.
	note := ""
	if isDirect(*found) {
		if runs, _, err := s.Store.RoutineRunList(r.Context(), found.ID, "", 20, 0); err == nil {
			for _, run := range runs {
				if run.ItemID == it.ID {
					note = run.Note
					break
				}
			}
		}
	}
	// The run just made, so the card can show where it stands and link to the agent without asking again.
	var run *store.RoutineRun
	if runs, err := s.Store.RoutineRunsForItem(r.Context(), it.ID); err == nil {
		for i := range runs {
			if runs[i].RoutineID == found.ID {
				run = &runs[i]
				break
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"started": started, "routine": found.Name, "agent": found.AgentTitle, "action": pick(found.Action == "", store.RoutineAgent, found.Action), "note": note, "run": run})
}

// GET /api/v1/inbox/items/{id}/routine/runs: what each routine has done with this message, newest first, with the
// routine's name, so the card can show a start that is under way (or done) and link to the agent session or loop.
func (s *Server) handleItemRoutineRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Store.RoutineRunsForItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read what the routines did.", err)
		return
	}
	names := map[string]string{}
	if rs, err := s.Store.Routines(r.Context()); err == nil {
		for _, x := range rs {
			names[x.ID] = x.Name
		}
	}
	for i := range runs {
		runs[i].RoutineName = names[runs[i].RoutineID]
		if runs[i].SessionID == "" && runs[i].LoopID == "" {
			// A run made before runs remembered their agent: the routine's own agent is the best answer.
			if rs, err := s.Store.Routines(r.Context()); err == nil {
				for _, x := range rs {
					if x.ID == runs[i].RoutineID && (x.Action == "" || x.Action == store.RoutineAgent) {
						runs[i].SessionID = x.AgentSession
					}
				}
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

/**
 * "Wrong": the person says a routine should not have taken a message, and the routine learns why.
 *
 * How it learns: not by changing the model, which is a third party's and cannot be taught from here, but by changing
 * what the routine SAYS it is for. A routine keeps a short list of "not for" rules (Routine.Notes). The matcher is
 * shown them next to the description ("... Not for: general vendor invoices; newsletters."), so the same kind of
 * message is turned away next time, whichever matcher answers. A rule is written like this:
 *
 *   1. the person says "wrong" on a routine, and may say why in a few words;
 *   2. a model reads the routine's description, the message and that reason and proposes ONE short rule, about the
 *      KIND of message and not this one (no names or numbers that only fit it);
 *   3. the person reads it, edits it if they like, and saves. Nothing is learned until they do: a wrong lesson
 *      would quietly turn away mail that should have been taken, which is worse than the mistake it fixes.
 *
 * Saving also takes this message off the routine (no routine for it), because "wrong" means it is not for it. Only
 * the latest RoutineNoteMax rules are kept, so an old rule that stopped being true ages out, and every rule can be
 * removed in Toolkit → Routines.
 */

// routineNoteSuggester proposes the rule. A field so tests can say what the model wrote.
var routineNoteSuggester = suggestRoutineNote

func suggestRoutineNote(ctx context.Context, r store.Routine, m mailText, reason string) (string, error) {
	var b strings.Builder
	b.WriteString("A message was handed to a routine that should NOT have taken it. Write ONE short rule saying what kind of message this routine is NOT for, so it is turned away next time.\n\n")
	b.WriteString("Rules for the rule: one sentence of at most 25 words, starting with \"Not for\". Describe the KIND of message (its topic, sender type or ask), never this one's names, ids or numbers. If the reason below is already a good rule, keep its meaning. Do not repeat the routine's own description.\n\n")
	b.WriteString("What the routine is for: " + whatItIsForBase(r) + "\n")
	if len(r.Notes) > 0 {
		b.WriteString("Rules it already has: " + strings.Join(r.Notes, "; ") + "\n")
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		b.WriteString("Why the person says it is wrong: " + truncateString(reason, 400) + "\n")
	}
	b.WriteString("\nThe message:\n" + m.state() + "\n\nAnswer with ONLY JSON: {\"rule\":\"Not for ...\"}")
	callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	run, err := runAssistant(callCtx, "", b.String())
	if err != nil {
		return "", err
	}
	text := run.Text
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", errors.New("no rule came back")
	}
	var ans struct {
		Rule string `json:"rule"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &ans) != nil || strings.TrimSpace(ans.Rule) == "" {
		return "", errors.New("the rule was unreadable")
	}
	return store.TidyRoutineNote(ans.Rule), nil
}

// findRoutine looks a routine up by id among all of them.
func (s *Server) findRoutine(ctx context.Context, id string) *store.Routine {
	rs, _ := s.Store.Routines(ctx)
	for i := range rs {
		if rs[i].ID == strings.TrimSpace(id) {
			return &rs[i]
		}
	}
	return nil
}

// POST /api/v1/inbox/items/{id}/routine/wrong/suggest {"routineId","reason"}: propose the rule. Saves nothing. When the
// model cannot be reached the reason itself is offered (tidied), so "wrong" is never a dead end.
func (s *Server) handleRoutineWrongSuggest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RoutineID string `json:"routineId"`
		Reason    string `json:"reason"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	it, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	rt := s.findRoutine(r.Context(), body.RoutineID)
	if rt == nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That routine is gone.", nil)
		return
	}
	reason := strings.TrimSpace(body.Reason)
	fallback := ""
	if reason != "" {
		fallback = store.TidyRoutineNote("Not for: " + strings.TrimPrefix(strings.TrimPrefix(reason, "Not for: "), "Not for "))
	}
	if !s.aiAllowed(r.Context(), it) {
		// AI is off for this account: the message may not be sent to a model, so the person's own words are the rule.
		s.writeJSON(w, http.StatusOK, map[string]any{"note": fallback, "by": "you", "why": noAIMessage})
		return
	}
	text := it.FullContent
	if text == "" {
		text = it.Summary
	}
	note, err := routineNoteSuggester(r.Context(), *rt, mailText{ID: it.ID, Sender: it.Sender, Subject: it.Title, Body: inbox.WithoutQuotedHistory(text)}, reason)
	if err != nil || strings.TrimSpace(note) == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"note": fallback, "by": "you", "why": "A suggestion could not be made, so this is your own wording. Edit it, or write the rule yourself."})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"note": note, "by": "model"})
}

// POST /api/v1/inbox/items/{id}/routine/wrong {"routineId","note"}: the person confirmed the rule. It is added to the
// routine, and this message is taken off it (the routine's run, if one started, is left as it is: it is history).
func (s *Server) handleRoutineWrong(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RoutineID string `json:"routineId"`
		Note      string `json:"note"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if it, err := s.Store.InboxItem(r.Context(), id); err != nil || it == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That message is not here.", err)
		return
	}
	rt := s.findRoutine(r.Context(), body.RoutineID)
	if rt == nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That routine is gone.", nil)
		return
	}
	var notes []string
	if note := store.TidyRoutineNote(body.Note); note != "" {
		var err error
		if notes, err = s.Store.AddRoutineNote(r.Context(), rt.ID, note); err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
			return
		}
	} else {
		notes = rt.Notes
	}
	// Off this routine, only when it is the one that has the message: "wrong" about another candidate leaves the
	// real match alone.
	if m, ok := s.Store.RoutineMatchFor(r.Context(), id); ok && m.RoutineID == rt.ID {
		_ = s.Store.SetRoutineMatch(r.Context(), store.RoutineMatch{ItemID: id, RoutineID: "", Matcher: "person", Reason: "You said " + rt.Name + " was wrong for this"})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": notes, "learned": store.TidyRoutineNote(body.Note) != ""})
}

// PUT /api/v1/routines/{id}/notes {"notes": [...]}: the person edits or removes what a routine has learned.
func (s *Server) handleRoutineNotes(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Notes []string `json:"notes"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	notes, err := s.Store.SetRoutineNotes(r.Context(), r.PathValue("id"), body.Notes)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That routine is gone.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
}
