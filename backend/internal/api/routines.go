package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * Routines: when new mail is filed in a group, hand it to an agent to leave a DRAFT.
 *
 * The rules that make this safe to leave running:
 *   - DRAFTS ONLY. The agent is told to save a draft and never send; the routine itself sends nothing, and the
 *     runner has no send path. Sending stays a person's click. Any inbox item can be taken, not only mail: for
 *     Slack, Teams, GitHub and tickets there is no draft to leave, so the agent prepares what to say or do and
 *     REPORTS it in its session (never posting, commenting or approving), and the run ends as "reported".
 *   - Only mail that arrives AFTER the routine was made, waiting on you, on an account where AI is allowed, that
 *     passes the routine's filters: its group (and sub-group) and/or its description in words, each optional but
 *     one is needed, and a mail must pass every one that is set. Old mail is never swept up.
 *   - A mail goes to ONE routine or none (routine_match.go): decided once per mail, by Jev (cheap) or Claude.
 *   - One run per mail per routine: a second message in the same thread does not start another.
 *   - Few and slow: at most 3 runs per routine per hour, at most 2 agents working at once (the rest wait for
 *     the next sync), so a flood of mail cannot start dozens of sessions.
 *   - A run that never finishes is marked timed out after 30 minutes.
 *   - Quiet: nothing is shown when a run starts. One card when it ends (draft ready, or needs you).
 */

const (
	routineMaxPerHour  = 3
	routineMaxAtOnce   = 2
	routineRunTimeout  = 30 * time.Minute
	routineDraftWait   = 20 * time.Second // after the agent's turn ends, for its draft to be saved and listed
	routineMaxPerSweep = 5
	// routinePauseAfter: this many runs in a row that could not start or did not finish pauses the routine.
	routinePauseAfter = 3
)

// routineMail is what the planner needs to know about a mail.
type routineMail struct {
	ID        string
	Title     string
	Pending   bool
	Created   time.Time
	Space     string
	Issue     string
	AIAllowed bool
	// Source is where it came from (gmail, slack, github...): any inbox item can be acted on.
	Source string
	// Item is the message itself, for a routine's filter (from:, in:, subject:). Nil where only the fields above are
	// known: a routine with a filter then does not take it.
	Item *store.InboxItem
}

// routineMaxDirectPerSweep bounds how many messages one done/ignore/snooze/task routine handles in one sweep: it is
// free, but a filter written too broadly should not clear a whole inbox in one go.
const routineMaxDirectPerSweep = 50

// isDirect: the routine does the thing itself instead of handing the message to an agent.
func isDirect(r store.Routine) bool {
	return r.Action != "" && r.Action != store.RoutineAgent && r.Action != store.RoutineLoop
}

func anyDirect(routines []store.Routine) bool {
	for _, r := range routines {
		if r.Enabled && isDirect(r) {
			return true
		}
	}
	return false
}

// planRoutine picks the mails a routine should take now from the ones decided for it: it may take them
// (routineCandidate: waiting on you, AI allowed, arrived after it was made, and in its group when one is set),
// it has not taken them already. Newest first, at most `room`.
func planRoutine(r store.Routine, mails []routineMail, took func(itemID string) bool, room int) []routineMail {
	if room <= 0 {
		return nil
	}
	var out []routineMail
	for _, m := range mails {
		if !routineCandidate(r, m) || took(m.ID) {
			continue
		}
		out = append(out, m)
	}
	// Newest first.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Created.After(out[j-1].Created); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	if len(out) > room {
		out = out[:room]
	}
	return out
}

// isMailSource: Gmail and Outlook threads, where a routine can leave a real DRAFT. Every other inbox item (Slack,
// Teams, GitHub, a ticket) is also acted on, but there is no draft to leave, so the agent reports back instead.
func isMailSource(source string) bool { return source == "gmail" || source == "outlook" }

// routineBrief is what the agent is told. It is explicit that nothing may be sent, posted or changed for the person.
// For mail the agent leaves a draft on the thread; for anything else it prepares what to say or do and reports it.
func routineBrief(r store.Routine, mail, thread string) string {
	return routineBriefFor(r, mail, thread, "gmail")
}

func routineBriefFor(r store.Routine, mail, thread, source string) string {
	var b strings.Builder
	if isMailSource(source) {
		b.WriteString("A routine in Dispatch handed you this email. Your job: " + strings.TrimSpace(r.Instruction) + "\n\n")
		b.WriteString("Rules for this routine:\n")
		b.WriteString("- Save your reply as a DRAFT on the email's thread with the tool inbox_reply_draft (item id: " + mail + "). Never send anything: do not use inbox_reply, mail_send or session_send to anyone.\n")
		b.WriteString("- If no reply is needed, say so in one line and do not make a draft.\n")
		b.WriteString("- Keep your final message to one or two lines: what you drafted, or why not.\n\n")
		b.WriteString("The conversation:\n\n" + thread)
		return b.String()
	}
	b.WriteString("A routine in Dispatch handed you this " + itemNoun(source) + ". Your job: " + strings.TrimSpace(r.Instruction) + "\n\n")
	b.WriteString("Rules for this routine:\n")
	b.WriteString("- Do the work and REPORT it to me. If something should be said, write the exact words in your report for me to post myself.\n")
	b.WriteString("- Never send, post, comment, approve, merge, react or change anything for me: do not use inbox_reply, slack_message, teams_message, mail_send, session_send or any GitHub write command. Reading is fine.\n")
	b.WriteString("- If nothing needs doing, say so in one line.\n")
	b.WriteString("- Keep your final message short: what you found, what you recommend, and any words to post (item id: " + mail + ").\n\n")
	b.WriteString("The conversation:\n\n" + thread)
	return b.String()
}

// itemNoun is what an inbox item is called to the agent.
func itemNoun(source string) string {
	switch source {
	case "slack":
		return "Slack message"
	case "teams":
		return "Teams message"
	case "github":
		return "GitHub notification (a pull request, issue or review)"
	case "freshdesk":
		return "support ticket"
	case "whatsapp":
		return "WhatsApp chat (you can only read it here: say what to do, never send to it)"
	case "gmail", "outlook":
		return "email"
	}
	return "message"
}

type routineEngine struct {
	mu      sync.Mutex
	waiters map[string]string // session id -> run id, for turn-end matching
}

func (e *routineEngine) wait(sessionID, runID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.waiters == nil {
		e.waiters = map[string]string{}
	}
	e.waiters[sessionID] = runID
}

func (e *routineEngine) take(sessionID string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id, ok := e.waiters[sessionID]
	if ok {
		delete(e.waiters, sessionID)
	}
	return id, ok
}

// sweepRoutines hands waiting mail to agents (called after each sync).
func (s *Server) sweepRoutines(ctx context.Context) {
	routines, err := s.Store.Routines(ctx)
	if err != nil || len(routines) == 0 {
		return
	}
	running, _ := s.Store.RoutineRunning(ctx)
	room := routineMaxAtOnce - len(running)
	// Agents are limited (each is a model working); a routine that only marks, ignores, snoozes or makes a task is
	// instant and free, so a full house of agents never holds those back.
	if room <= 0 && !anyDirect(routines) {
		return
	}
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return
	}
	filed, _ := s.Store.InboxSpacesAll(ctx)
	var mails []routineMail
	byID := map[string]*store.InboxItem{}
	for _, it := range items {
		var space, issue string
		if f := filed[it.ID]; f != nil {
			space, issue = f.Space, f.Issue
		}
		byID[it.ID] = it
		mails = append(mails, routineMail{ID: it.ID, Title: it.Title, Pending: it.Status == store.InboxPending, Created: it.CreatedAt, Space: space, Issue: issue, Source: it.Source, AIAllowed: s.aiAllowed(ctx, it), Item: it})
	}
	// One decision per mail: which routine takes it, or none. Newest first, a few a sweep (each may cost a
	// model call); a mail decided before is not asked again.
	for i := 1; i < len(mails); i++ {
		for j := i; j > 0 && mails[j].Created.After(mails[j-1].Created); j-- {
			mails[j], mails[j-1] = mails[j-1], mails[j]
		}
	}
	assigned := map[string][]routineMail{}
	asked := 0
	for _, m := range mails {
		if len(candidatesFor(routines, m)) == 0 {
			continue
		}
		d, ok := s.Store.RoutineMatchFor(ctx, m.ID)
		if !ok {
			if asked >= routineMatchPerSweep {
				continue
			}
			asked++
			if d, ok = s.decideMail(ctx, m, routines, byID[m.ID]); !ok {
				continue
			}
		}
		if d.RoutineID != "" {
			assigned[d.RoutineID] = append(assigned[d.RoutineID], m)
		}
	}
	for _, r := range routines {
		took := func(id string) bool { return s.Store.RoutineHasRun(ctx, r.ID, id) }
		if isDirect(r) {
			for _, m := range planRoutine(r, assigned[r.ID], took, routineMaxDirectPerSweep) {
				s.startRoutineRun(ctx, r, m)
			}
			continue
		}
		if room <= 0 {
			continue
		}
		used, _ := s.Store.RoutineRunsSince(ctx, r.ID, time.Now().Add(-time.Hour))
		allow := min(min(routineMaxPerHour-used, room), routineMaxPerSweep)
		for _, m := range planRoutine(r, assigned[r.ID], took, allow) {
			s.startRoutineRun(ctx, r, m)
			room--
		}
	}
}

// pauseIfFailing pauses a routine whose last few runs all failed to start or never finished (a gone or stuck
// agent), so it stops handing it mail. A run that finished without a draft is not a failure.
func (s *Server) pauseIfFailing(ctx context.Context, routineID string) {
	last, err := s.Store.RoutineLastStates(ctx, routineID, routinePauseAfter)
	if err != nil || len(last) < routinePauseAfter {
		return
	}
	for _, st := range last {
		if st != store.RunFailed && st != store.RunTimedOut {
			return
		}
	}
	_ = s.Store.SetRoutineEnabled(ctx, routineID, false)
	// Said on the run the person is about to be told about, so a paused routine is never silent.
	if runs, err := s.Store.RoutineRunsUnseen(ctx); err == nil {
		for _, r := range runs {
			if r.RoutineID == routineID {
				_ = s.Store.FinishRoutineRun(ctx, r.ID, r.State, strings.TrimSpace(r.Note+" The routine is paused after "+strconv.Itoa(routinePauseAfter)+" problems in a row: check the agent, then resume it in Toolkit → Routines."))
				break
			}
		}
	}
	s.Log.Warn("routine paused after repeated failures", "routine", routineID)
}

// startRoutineRun records the run and hands the mail to the agent. Failure to hand over is a finished run
// ("failed"), not a silent skip.
//
// It returns whether the mail went to the agent, and why not when it did not ("already" when this routine has taken
// this mail before: a routine takes a mail once).
func (s *Server) startRoutineRun(ctx context.Context, r store.Routine, m routineMail) (started bool, why string) {
	run, fresh, err := s.Store.StartRoutineRun(ctx, r.ID, m.ID, m.Title)
	if err != nil {
		return false, "error"
	}
	if !fresh {
		return false, "already"
	}
	// A routine that does something itself (done, ignore, snooze, task) does it now: there is no agent to wait for.
	if isDirect(r) {
		note, err := s.applyRoutineAction(ctx, r, m)
		if err != nil {
			_ = s.Store.FinishRoutineRun(ctx, run.ID, store.RunFailed, "Could not do it: "+err.Error())
			s.Log.Warn("routine: action failed", "routine", r.Name, "action", r.Action, "error", err)
			return false, "failed"
		}
		_ = s.Store.FinishRoutineRun(ctx, run.ID, store.RunApplied, note)
		// The pet does not announce these: the message itself says what happened (with Undo), and a routine that mutes a
		// sender would otherwise bring a card for every message. It stays in Executions.
		_ = s.Store.MarkRoutineRunSeen(ctx, run.ID)
		return true, ""
	}
	thread := s.threadText(ctx, m.ID)
	if r.Action == store.RoutineLoop {
		return s.startRoutineLoop(ctx, r, m, run.ID, thread)
	}
	code, raw := s.handToAgent(ctx, r.AgentSession, routineBriefFor(r, m.ID, thread, m.Source))
	if code >= 300 {
		note := "Could not reach the agent (" + r.AgentTitle + ")."
		_ = s.Store.FinishRoutineRun(ctx, run.ID, store.RunFailed, note)
		s.pauseIfFailing(ctx, r.ID)
		s.Log.Warn("routine: hand over failed", "routine", r.Name, "code", code, "body", truncateString(string(raw), 200))
		return false, "unreachable"
	}
	_ = s.Store.SetRoutineRunWork(ctx, run.ID, r.AgentSession, "")
	// The message now shows this agent (top right of the thread, with its live state), as for any hand-over. An agent
	// already on it is kept: the item has one agent link, and the earlier hand-over is not erased by a routine.
	if it, err := s.Store.InboxItem(ctx, m.ID); err == nil && it != nil && it.SessionID == "" {
		sid := r.AgentSession
		_, _ = s.Store.PatchInboxItem(ctx, m.ID, store.InboxPatch{SessionID: &sid})
	}
	_ = s.Store.AddInboxActivity(ctx, store.InboxActivity{ItemID: m.ID, Source: m.Source, Action: "handover", Subject: m.Title, SessionID: r.AgentSession, Via: "routine", Note: r.Name})
	// Followed in the pet's Sent tab like any message the pet sends an agent.
	_ = s.Store.AddPetSent(ctx, petOwner(userFrom(ctx)), r.AgentSession, "Routine "+r.Name+": "+m.Title)
	s.routines.wait(r.AgentSession, run.ID)
	return true, ""
}

// handToAgent sends the brief to the agent session as a message. A field so tests can record it instead
// of calling a real session.
func (s *Server) handToAgent(ctx context.Context, sessionID, text string) (int, []byte) {
	if s.routineSend != nil {
		return s.routineSend(ctx, sessionID, text)
	}
	return s.callRoute(ctx, http.MethodPost, "/api/v1/sessions/"+sessionID+"/message", map[string]any{"content": text})
}

// threadText is the conversation as stored (headers and bodies), for the agent.
func (s *Server) threadText(ctx context.Context, itemID string) string {
	it, err := s.Store.InboxItem(ctx, itemID)
	if err != nil {
		return ""
	}
	return "Subject: " + it.Title + "\n\n" + truncateString(inbox.WithoutQuotedHistory(it.FullContent), 12000)
}

// finishRoutineRun is called when the agent's turn ends: did it leave a draft on that mail?
func (s *Server) finishRoutineRun(ctx context.Context, runID string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(routineDraftWait):
	}
	s.finishRoutineRunNow(ctx, runID)
}

// finishRoutineRunNow decides how a run ended, without the wait for the draft to be listed.
func (s *Server) finishRoutineRunNow(ctx context.Context, runID string) {
	runs, _ := s.Store.RoutineRunning(ctx)
	var run *store.RoutineRun
	for i := range runs {
		if runs[i].ID == runID {
			run = &runs[i]
		}
	}
	if run == nil {
		return
	}
	state, note := store.RunNoDraft, "The agent finished without leaving a draft."
	if it, err := s.Store.InboxItem(ctx, run.ItemID); err == nil && !isMailSource(it.Source) {
		// Slack, Teams, GitHub and tickets have no drafts to find: the agent's report is in its session.
		state, note = store.RunReported, "The agent finished and reported back in its session."
	} else if s.threadHasDraft(ctx, run.ItemID) {
		state, note = store.RunDraftReady, "A draft is on the message."
	}
	_ = s.Store.FinishRoutineRun(ctx, run.ID, state, note)
}

// threadHasDraft: the mail's thread has an unsent draft, read live from the mail account.
func (s *Server) threadHasDraft(ctx context.Context, itemID string) bool {
	if s.Inbox == nil {
		return false
	}
	msgs, err := s.Inbox.GmailThreadFresh(ctx, itemID)
	if err != nil {
		return false
	}
	for _, m := range msgs {
		if m.Draft {
			return true
		}
	}
	return false
}

// expireRoutineRuns marks runs that never finished.
func (s *Server) expireRoutineRuns(ctx context.Context) { s.expireRoutineRunsAt(ctx, time.Now()) }

func (s *Server) expireRoutineRunsAt(ctx context.Context, now time.Time) {
	runs, _ := s.Store.RoutineRunning(ctx)
	for _, r := range runs {
		if t, err := time.Parse(time.RFC3339Nano, r.StartedAt); err == nil && now.Sub(t) > routineRunTimeout {
			_ = s.Store.FinishRoutineRun(ctx, r.ID, store.RunTimedOut, "The agent did not finish in time.")
			s.pauseIfFailing(ctx, r.RoutineID)
		}
	}
}

// StartRoutines watches for agent turns ending, to finish the runs waiting on them, and expires stuck ones.
func (s *Server) StartRoutines(ctx context.Context) {
	// The old rules become routines, once, before anything else looks at routines.
	if n := s.convertRulesToRoutines(ctx); n > 0 {
		s.Log.Info("rules turned into routines", "count", n)
	}
	if !s.personalFeatures() || s.Bus == nil {
		return
	}
	sub := s.Bus.Subscribe(1024)
	go func() {
		defer sub.Close()
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.expireRoutineRuns(ctx)
			case e, ok := <-sub.Events():
				if !ok {
					return
				}
				if e.Type == events.TypeTurnCompleted {
					id := e.SessionID
					// The transcript is written a moment after the turn ends.
					go func() {
						select {
						case <-ctx.Done():
						case <-time.After(2 * time.Second):
							s.loopTurnEnded(ctx, id)
						}
					}()
					if runID, ok := s.routines.take(e.SessionID); ok {
						go s.finishRoutineRun(ctx, runID)
					}
				}
			}
		}
	}()
}

// ---- routes ----

// GET /api/v1/routines -> {routines: [...]}
func (s *Server) handleRoutines(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Store.Routines(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the routines.", err)
		return
	}
	if rs == nil {
		rs = []store.Routine{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"routines": rs})
}

// GET /api/v1/routines/runs?routine=&state=&limit=&offset= : what the routines did, newest first (the executions list).
func (s *Server) handleRoutineRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	runs, total, err := s.Store.RoutineRunList(r.Context(), q.Get("routine"), q.Get("state"), limit, offset)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the executions.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "total": total})
}

// PUT /api/v1/routines {id?, name?, space, issue?, agentSession, agentTitle?, instruction, enabled}
func (s *Server) handleRoutineSave(w http.ResponseWriter, r *http.Request) {
	var body store.Routine
	if !s.decode(w, r, &body) {
		return
	}
	body.Space, body.Issue = tidyName(body.Space, 40), tidyName(body.Issue, 80)
	body.Description = strings.TrimSpace(body.Description)
	body.Match = strings.TrimSpace(body.Match)
	if body.Action == "" {
		body.Action = store.RoutineAgent
	}
	if !store.RoutineActions[body.Action] {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A routine can hand a message to an agent, mark it done, ignore it, snooze it or make it a task.", nil)
		return
	}
	if body.Space == noGroup || body.Space == "Not sorted yet" || body.Space == "Other" {
		body.Space, body.Issue = "", ""
	}
	if body.Space == "" && body.Description == "" && body.Match == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick a group, a filter (like from:name@company.com), describe the message, or any of them.", nil)
		return
	}
	if body.Match != "" && (len(body.Match) > 300 || inbox.ParseQuery(body.Match).Empty() || inbox.ParseQuery(body.Match).Unfinished()) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That filter is not one I can read. Try from:name@company.com, subject:\"invoice\" or in:#channel.", nil)
		return
	}
	if len(body.Description) > 600 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Keep the description to a few lines.", nil)
		return
	}
	if len(body.Instruction) > 1500 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Keep the instruction to a few lines.", nil)
		return
	}
	if body.Action == store.RoutineAgent && (strings.TrimSpace(body.AgentSession) == "" || strings.ContainsAny(body.AgentSession, "/?#")) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick the agent.", nil)
		return
	}
	// What it has learned from "Wrong" is never replaced by saving the form (the form does not carry it).
	body.Notes = nil
	saved, err := s.Store.SaveRoutine(r.Context(), body)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"routine": saved})
}

// DELETE /api/v1/routines/{id}
func (s *Server) handleRoutineDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteRoutine(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// GET /api/v1/pet/routines -> {items: [finished runs not yet seen]}: what the pet tells you, once each.
func (s *Server) handlePetRoutines(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Store.RoutineRunsUnseen(r.Context())
	if err != nil || runs == nil {
		runs = []store.RoutineRun{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

// DELETE /api/v1/pet/routines/{id}: told, or closed.
func (s *Server) handlePetRoutineSeen(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.MarkRoutineRunSeen(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// applyRoutineAction does what a routine says to a message it took, and says so on the message ("Marked done by your
// routine: <name>") with the same Undo the old rules had. It never sends, replies or posts: done, ignore (done and
// read), snooze (comes back later) and task (a task from it) change only Dispatch's own view of the message.
func (s *Server) applyRoutineAction(ctx context.Context, r store.Routine, m routineMail) (string, error) {
	it := m.Item
	if it == nil {
		var err error
		if it, err = s.Store.InboxItem(ctx, m.ID); err != nil || it == nil {
			return "", fmt.Errorf("the message is gone")
		}
	}
	var note string
	switch r.Action {
	case store.RoutineDone, store.RoutineIgnore:
		st := store.InboxDone
		patch := store.InboxPatch{Status: &st}
		if r.Action == store.RoutineIgnore {
			read := true
			patch.Read = &read
		}
		if _, err := s.Store.PatchInboxItem(ctx, it.ID, patch); err != nil {
			return "", err
		}
		s.syncInboxTask(ctx, it, store.InboxDone)
		note = pick(r.Action == store.RoutineIgnore, "Ignored", "Marked done") + " by your routine: " + r.Name
	case store.RoutineSnooze:
		st := store.InboxSnoozed
		until := time.Now().Add(time.Duration(r.SnoozeHours) * time.Hour).UTC().Format(time.RFC3339)
		if _, err := s.Store.PatchInboxItem(ctx, it.ID, store.InboxPatch{Status: &st, SnoozeUntil: &until}); err != nil {
			return "", err
		}
		note = fmt.Sprintf("Snoozed for %s by your routine: %s", hoursWords(r.SnoozeHours), r.Name)
	case store.RoutineTask:
		if it.TaskID != "" {
			note = "Already a task (your routine: " + r.Name + ")"
			break
		}
		task, err := s.Store.AddTask(ctx, "inbox:"+it.ID, "Inbox", inboxTaskTitle(it), fmt.Sprintf("From %s (%s)\n%s", orText(it.Sender, it.Source), it.ExternalURL, it.Summary), "local-trust")
		if err != nil {
			return "", err
		}
		_, _ = s.Store.PatchInboxItem(ctx, it.ID, store.InboxPatch{TaskID: &task.ID})
		note = "Made a task by your routine: " + r.Name
	default:
		return "", fmt.Errorf("unknown action %q", r.Action)
	}
	// The line on the message (with Undo for done, ignore and snooze), and the activity log the habits are learned from.
	_ = s.Store.SetInboxTriageAuto(ctx, it.ID, note)
	_ = s.Store.AddInboxActivity(ctx, store.InboxActivity{ItemID: it.ID, Source: it.Source, Action: r.Action, Sender: it.Sender, Subject: it.Title, Via: "routine", Note: r.Name})
	return note, nil
}

func hoursWords(h int) string {
	switch {
	case h%24 == 0 && h >= 24:
		if d := h / 24; d == 1 {
			return "a day"
		} else {
			return fmt.Sprintf("%d days", d)
		}
	case h == 1:
		return "an hour"
	}
	return fmt.Sprintf("%d hours", h)
}

/**
 * The old "rules" are routines now.
 *
 * A rule was "always do X with mail like this": a filter and an action (done, task, hand to an agent). That is a
 * routine whose filter is set, so there is one thing, not two that argue with each other (a rule and a routine
 * could both claim the same message). On start, every stored rule is turned into a routine with the same filter and
 * action, dated from when the rule was made, and the old list is emptied. Run once; running it again changes nothing.
 */
func (s *Server) convertRulesToRoutines(ctx context.Context) int {
	rules := s.triageRules(ctx)
	if len(rules) == 0 {
		return 0
	}
	have, _ := s.Store.Routines(ctx)
	n := 0
	var left []triageRule
	for _, rule := range rules {
		action := rule.Action
		if action == "handover" {
			action = store.RoutineAgent
		}
		exists := false
		for _, r := range have {
			if r.Match == rule.Match && r.Action == action && r.AgentSession == rule.SessionID {
				exists = true
			}
		}
		if exists {
			continue
		}
		rt := store.Routine{Match: rule.Match, Action: action, Enabled: true, CreatedAt: rule.CreatedAt.UTC().Format(time.RFC3339Nano)}
		if action == store.RoutineAgent {
			rt.AgentSession, rt.AgentTitle = rule.SessionID, rule.Label
			rt.Instruction = "Work out what is being asked and prepare the reply or the next step in my voice."
		}
		if _, err := s.Store.SaveRoutine(ctx, rt); err != nil {
			s.Log.Warn("could not turn a rule into a routine", "rule", rule.Match, "error", err)
			left = append(left, rule) // kept, tried again next start
			continue
		}
		n++
	}
	_ = s.saveTriageRules(ctx, left)
	return n
}
