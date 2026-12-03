package api

/**
 * Loops: two or more roles hand work back and forth until one says it is approvable, they disagree, or the rounds
 * run out. Then the person decides. A routine says WHEN something starts; a loop says HOW agents hand work on.
 *
 * Each role is its own session, kept for the life of the loop. Every role ends its turn with one line:
 *   VERDICT: handoff   (my part is done, over to the next role)
 *   VERDICT: approve   (I think this is ready: the person confirms)
 *   VERDICT: disagree  (I cannot agree with the other role on something: the person decides)
 */

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// loopRetryWait is how long to wait before asking again after the app says "too soon", and loopReplyWait how long
// to wait for an agent's reply to be written down. Variables so tests do not sit through them.
var (
	loopRetryWait = 3500 * time.Millisecond
	loopReplyWait = 3 * time.Second
)

const (
	verdictHandoff  = "handoff"
	verdictApprove  = "approve"
	verdictDisagree = "disagree"
)

var verdictLine = regexp.MustCompile(`(?im)^\W*VERDICT:\s*(handoff|approve|disagree)\b`)

// parseVerdict reads the last VERDICT line. No line counts as a hand-off: the loop keeps moving, and max rounds ends it.
func parseVerdict(text string) string {
	all := verdictLine.FindAllStringSubmatch(text, -1)
	if len(all) == 0 {
		return verdictHandoff
	}
	return strings.ToLower(all[len(all)-1][1])
}

const verdictRule = "\n\nEnd every turn with exactly one final line: VERDICT: handoff (your part is done, over to the next role), " +
	"VERDICT: approve (you think this is ready for the person to confirm), or VERDICT: disagree (you cannot agree with the other role on something, and say what)."

func roleBrief(l store.Loop, r store.LoopRole, incoming, lessons string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are the %s in the loop %q (round %d of at most %d).\n\n", r.Name, l.Name, l.Round(), l.MaxRounds)
	b.WriteString(lessons)
	if r.Instruction != "" {
		b.WriteString(r.Instruction + "\n\n")
	}
	if strings.TrimSpace(l.Brief) != "" {
		b.WriteString("The work:\n" + l.Brief + "\n\n")
	}
	if strings.TrimSpace(incoming) != "" {
		b.WriteString("From the previous role:\n" + incoming + "\n")
	}
	b.WriteString(verdictRule)
	return b.String()
}

// createLoopSession makes the agent session for a role and sends its first turn. A field-free helper so tests can
// replace the two calls it makes.
func (s *Server) createLoopSession(ctx context.Context, dir, prompt string) (string, error) {
	if s.loopCreate != nil {
		return s.loopCreate(ctx, dir, prompt)
	}
	// The app refuses a second session in the same folder within a few seconds (a double-click guard). Two roles of
	// one loop share a folder, so a refusal is waited out, not given up on.
	var code int
	var raw []byte
	for try := 0; try < 4; try++ {
		code, raw = s.callRoute(ctx, http.MethodPost, "/api/v1/sessions", map[string]any{"workingDir": dir, "prompt": prompt})
		if code != http.StatusTooManyRequests {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(loopRetryWait):
		}
	}
	if code >= 300 {
		return "", fmt.Errorf("could not start an agent (%d)", code)
	}
	var out struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(raw, &out) != nil || out.SessionID == "" {
		return "", fmt.Errorf("the agent did not report a session")
	}
	return out.SessionID, nil
}

func (s *Server) loopReply(ctx context.Context, sessionID string) string {
	if s.loopLastReply != nil {
		return s.loopLastReply(ctx, sessionID)
	}
	return s.lastAssistantMessage(ctx, sessionID)
}

// lessonsFor is the loop folder's lessons, ready to put in front of a role.
func (s *Server) lessonsFor(ctx context.Context, l store.Loop) string {
	notes, _ := s.Store.LoopMemory(ctx, l.Workdir)
	return loopLessonsBlock(notes)
}

// loopSessionFolder is the folder an existing session works in, and whether the session is there.
func (s *Server) loopSessionFolder(ctx context.Context, id string) (string, bool) {
	if s.loopSessionDir != nil {
		return s.loopSessionDir(ctx, id)
	}
	if s.Sessions == nil {
		return "", true // nothing to ask: take the person's word
	}
	sum, ok, err := s.Sessions.SummaryFor(ctx, id)
	if err != nil || !ok {
		return "", false
	}
	return sum.WorkingDir, true
}

var githubRepoRef = regexp.MustCompile(`(?i)github\.com[/:]([\w.-]+/[\w.-]+?)(?:\.git)?(?:[/#?\s]|$)`)

// deriveLoopFolder works out where new agents should work, so the person is never asked: the folder of an agent they
// picked, else the project of the repository the work names, else their latest project.
func (s *Server) deriveLoopFolder(ctx context.Context, l store.Loop) (string, error) {
	for _, r := range l.Roles {
		if r.SessionID == "" {
			continue
		}
		if dir, _ := s.loopSessionFolder(ctx, r.SessionID); dir != "" {
			return dir, nil
		}
	}
	projects, _ := s.Store.Projects(ctx, "local")
	usable := func(p store.Project) bool {
		st, err := os.Stat(p.Path)
		return err == nil && st.IsDir()
	}
	if m := githubRepoRef.FindStringSubmatch(l.Brief); m != nil {
		want := strings.ToLower(m[1])
		name := want[strings.Index(want, "/")+1:]
		for _, p := range projects {
			if !usable(p) {
				continue
			}
			if strings.Contains(strings.ToLower(p.Repository), want) || strings.EqualFold(filepath.Base(p.Path), name) {
				return p.Path, nil
			}
		}
	}
	for _, p := range projects {
		if usable(p) {
			return p.Path, nil
		}
	}
	return "", errors.New("I could not tell where the new agents should work. Pick an existing agent for a role, or open a project first.")
}

// checkLoopAgents refuses an existing agent that is not there, is named twice, or already takes part in a loop that is still going.
func (s *Server) checkLoopAgents(ctx context.Context, l store.Loop) error {
	busy, _ := s.Store.ActiveLoopSessions(ctx)
	seen := map[string]bool{}
	for _, r := range l.Roles {
		if r.SessionID == "" {
			continue
		}
		if seen[r.SessionID] {
			return fmt.Errorf("the same agent cannot take two roles (%s)", r.Name)
		}
		seen[r.SessionID] = true
		if _, ok := s.loopSessionFolder(ctx, r.SessionID); !ok {
			return fmt.Errorf("the agent for %s is not there any more", r.Name)
		}
		if _, in := busy[r.SessionID]; in {
			return fmt.Errorf("the agent for %s is already in a loop that is still going", r.Name)
		}
	}
	return nil
}

// startLoop gives the loop a folder, then makes (or briefs) the first role's agent and sends it the work. The other
// roles' new sessions are made when their first turn comes, so an approved-in-round-one loop leaves no idle agents.
func (s *Server) startLoop(ctx context.Context, l store.Loop) (store.Loop, error) {
	if err := s.checkLoopAgents(ctx, l); err != nil {
		return l, err
	}
	if strings.TrimSpace(l.Workdir) == "" {
		dir, err := s.deriveLoopFolder(ctx, l)
		if err != nil {
			return l, err
		}
		l.Workdir = dir
	}
	l, err := s.Store.CreateLoop(ctx, l)
	if err != nil {
		return l, err
	}
	first := l.Roles[0]
	brief := roleBrief(l, first, "", s.lessonsFor(ctx, l))
	if first.SessionID != "" {
		// An agent the person already has: it is briefed in its own conversation, not started again.
		if code, _ := s.handToAgent(ctx, first.SessionID, brief); code >= 300 {
			_ = s.Store.AdvanceLoop(ctx, l.ID, store.LoopFailed, 0, "Could not reach "+first.Name+".")
		}
		return s.Store.Loop(ctx, l.ID)
	}
	sid, err := s.createLoopSession(ctx, l.Workdir, brief)
	if err != nil {
		_ = s.Store.AdvanceLoop(ctx, l.ID, store.LoopFailed, 0, err.Error())
		return s.Store.Loop(ctx, l.ID)
	}
	_ = s.Store.SetLoopRoleSession(ctx, l.ID, 0, sid)
	return s.Store.Loop(ctx, l.ID)
}

// loopTurnEnded is called when a session's turn ends. Not a loop role: nothing happens.
func (s *Server) loopTurnEnded(ctx context.Context, sessionID string) {
	l, idx, ok := s.Store.LoopForSession(ctx, sessionID)
	if !ok || idx != l.Turn%len(l.Roles) {
		return // not in a running loop, or not this role's turn (a stray reply from a role waiting its turn)
	}
	// The transcript is written a moment after the turn ends. A turn that ends with nothing said (the agent failed,
	// or was stopped) is not a hand-off: passing nothing on would send the next role in blind.
	text := strings.TrimSpace(s.loopReply(ctx, sessionID))
	for try := 0; text == "" && try < 3; try++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(loopReplyWait):
		}
		text = strings.TrimSpace(s.loopReply(ctx, sessionID))
	}
	role := l.Roles[idx]
	if text == "" {
		s.stopLoopForPerson(ctx, l, store.LoopDisagree, l.Turn, role.Name+" finished without saying anything. Open its session to see why, then keep going or stop.", "")
		return
	}
	verdict := parseVerdict(text)
	turn := l.Turn + 1
	_ = s.Store.AddLoopEvent(ctx, store.LoopEvent{LoopID: l.ID, Turn: turn, Role: role.Name, Verdict: verdict, Text: truncateString(text, 6000)})

	switch verdict {
	case verdictApprove:
		s.stopLoopForPerson(ctx, l, store.LoopApproval, turn, role.Name+" thinks this is ready. Confirm to go on.", text)
		return
	case verdictDisagree:
		s.stopLoopForPerson(ctx, l, store.LoopDisagree, turn, role.Name+" cannot agree with the other role. You decide.", text)
		return
	}
	if turn >= l.MaxRounds*len(l.Roles) {
		s.stopLoopForPerson(ctx, l, store.LoopMaxRounds, turn, fmt.Sprintf("%d rounds and still going. You decide.", l.MaxRounds), text)
		return
	}
	next := l.Roles[turn%len(l.Roles)]
	l.Turn = turn
	brief := roleBrief(l, next, truncateString(text, 8000), s.lessonsFor(ctx, l))
	if next.SessionID == "" {
		sid, err := s.createLoopSession(ctx, l.Workdir, brief)
		if err != nil {
			_ = s.Store.AdvanceLoop(ctx, l.ID, store.LoopFailed, turn, err.Error())
			return
		}
		_ = s.Store.SetLoopRoleSession(ctx, l.ID, next.Index, sid)
	} else if code, _ := s.handToAgent(ctx, next.SessionID, brief); code >= 300 {
		_ = s.Store.AdvanceLoop(ctx, l.ID, store.LoopFailed, turn, "Could not reach "+next.Name+".")
		return
	}
	_ = s.Store.AdvanceLoop(ctx, l.ID, store.LoopRunning, turn, "")
}

// stopLoopForPerson parks the loop and opens a task that says why: it shows as "Needs you" like any other task,
// on the first role's agent. Deciding (continue, accept, stop) closes it.
func (s *Server) stopLoopForPerson(ctx context.Context, l store.Loop, state string, turn int, note, said string) {
	_ = s.Store.AdvanceLoop(ctx, l.ID, state, turn, note)
	title := map[string]string{
		store.LoopApproval:  "Loop " + l.Name + ": ready for your yes",
		store.LoopDisagree:  "Loop " + l.Name + ": the roles disagree",
		store.LoopMaxRounds: "Loop " + l.Name + ": out of rounds",
	}[state]
	detail := note + "\n\n" + truncateString(said, 1500)
	if task, err := s.Store.AddTask(ctx, firstSession(l), "Loops", title, detail, "local-trust"); err == nil {
		_ = s.Store.SetLoopGateTask(ctx, l.ID, task.ID)
	}
}

func firstSession(l store.Loop) string {
	for _, r := range l.Roles {
		if r.SessionID != "" {
			return r.SessionID
		}
	}
	return ""
}

// closeLoopGate closes the task a stopped loop opened, once the person has decided.
func (s *Server) closeLoopGate(ctx context.Context, l store.Loop) {
	if l.GateTask == "" {
		return
	}
	_, _ = s.Store.SetTaskUserState(ctx, l.GateTask, store.TaskUserDone, "local-trust")
	_ = s.Store.SetLoopGateTask(ctx, l.ID, "")
}

// startRoutineLoop is what a routine with the action "loop" does with a message: start the loop on it, with the
// message as the work. The run ends there ("reported"): the loop carries on by itself and asks the person at its gates.
func (s *Server) startRoutineLoop(ctx context.Context, r store.Routine, m routineMail, runID, thread string) (bool, string) {
	spec := r.Loop
	if spec == nil {
		_ = s.Store.FinishRoutineRun(ctx, runID, store.RunFailed, "The routine has no loop set up.")
		return false, "failed"
	}
	brief := strings.TrimSpace(routineLoopBrief(r, m, thread))
	l, err := s.startLoop(ctx, store.Loop{Name: orText(m.Title, r.Name), Brief: brief, Workdir: spec.Workdir, ItemID: m.ID, MaxRounds: spec.MaxRounds, Roles: spec.Roles})
	if err != nil || l.State == store.LoopFailed {
		note := "Could not start the loop."
		if err != nil {
			note += " " + err.Error()
		} else if l.Note != "" {
			note += " " + l.Note
		}
		_ = s.Store.FinishRoutineRun(ctx, runID, store.RunFailed, note)
		s.pauseIfFailing(ctx, r.ID)
		return false, "failed"
	}
	_ = s.Store.SetRoutineRunWork(ctx, runID, firstSession(l), l.ID)
	_ = s.Store.FinishRoutineRun(ctx, runID, store.RunReported, "Started the loop "+l.Name+".")
	_ = s.Store.AddInboxActivity(ctx, store.InboxActivity{ItemID: m.ID, Source: m.Source, Action: "handover", Subject: m.Title, SessionID: firstSession(l), Via: "routine", Note: r.Name})
	return true, ""
}

func routineLoopBrief(r store.Routine, m routineMail, thread string) string {
	return "Item id: " + m.ID + " (" + itemNoun(m.Source) + ")\n\n" + thread
}

// ---- routes ----

// GET /api/v1/loops -> {loops: [...]}
func (s *Server) handleLoops(w http.ResponseWriter, r *http.Request) {
	ls, err := s.Store.Loops(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the loops.", err)
		return
	}
	if ls == nil {
		ls = []store.Loop{}
	}
	for i := range ls {
		s.describeLoop(r.Context(), &ls[i])
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"loops": ls})
}

// GET /api/v1/loops/{id} -> {loop, events}
func (s *Server) handleLoop(w http.ResponseWriter, r *http.Request) {
	l, err := s.Store.Loop(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That loop is not there.", err)
		return
	}
	ev, _ := s.Store.LoopEvents(r.Context(), l.ID)
	s.describeLoop(r.Context(), &l)
	s.writeJSON(w, http.StatusOK, map[string]any{"loop": l, "events": ev})
}

// POST /api/v1/loops {name, brief, workdir, itemId?, maxRounds?, roles:[{name, instruction}]}
func (s *Server) handleLoopStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string `json:"name"`
		Brief     string `json:"brief"`
		Workdir   string `json:"workdir"`
		ItemID    string `json:"itemId"`
		MaxRounds int    `json:"maxRounds"`
		Roles     []struct {
			Name        string `json:"name"`
			Instruction string `json:"instruction"`
			SessionID   string `json:"sessionId"`
		} `json:"roles"`
	}
	if !s.decodeLimited(w, r, &body, 1<<20) {
		return
	}
	l := store.Loop{Name: body.Name, Brief: body.Brief, Workdir: body.Workdir, ItemID: body.ItemID, MaxRounds: body.MaxRounds}
	for _, ro := range body.Roles {
		l.Roles = append(l.Roles, store.LoopRole{Name: ro.Name, Instruction: ro.Instruction, SessionID: ro.SessionID})
	}
	if strings.TrimSpace(l.Name) == "" {
		// No name given: the first line of the work is name enough.
		first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(l.Brief), "\n", 2)[0])
		l.Name = truncateString(first, 60)
	}
	if l.MaxRounds > 20 {
		l.MaxRounds = 20
	}
	out, err := s.startLoop(r.Context(), l)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusCreated, out)
}

// POST /api/v1/loops/{id}/decide {action: "continue"|"accept"|"stop", message?}
// continue: back to work (the message, if any, goes to the role whose turn it is). accept: the person confirms. stop: end it.
func (s *Server) handleLoopDecide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action  string `json:"action"`
		Message string `json:"message"`
	}
	if !s.decodeLimited(w, r, &body, 1<<16) {
		return
	}
	l, err := s.Store.Loop(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That loop is not there.", err)
		return
	}
	if l.State == store.LoopDone || l.State == store.LoopStopped {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "That loop has ended.", nil)
		return
	}
	switch body.Action {
	case "accept":
		_ = s.Store.AdvanceLoop(r.Context(), l.ID, store.LoopDone, l.Turn, "Accepted.")
	case "stop":
		_ = s.Store.AdvanceLoop(r.Context(), l.ID, store.LoopStopped, l.Turn, "Stopped.")
	case "continue":
		// Another full set of rounds, so a loop that ran out is not stopped again at once.
		l.MaxRounds = l.Round() - 1 + store.DefaultLoopRounds
		next := l.Roles[l.Turn%len(l.Roles)]
		brief := roleBrief(l, next, "The person says: "+strings.TrimSpace(body.Message), s.lessonsFor(r.Context(), l))
		if next.SessionID == "" {
			sid, err := s.createLoopSession(r.Context(), l.Workdir, brief)
			if err != nil {
				s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
				return
			}
			_ = s.Store.SetLoopRoleSession(r.Context(), l.ID, next.Index, sid)
		} else if code, _ := s.handToAgent(r.Context(), next.SessionID, brief); code >= 300 {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not reach "+next.Name+".", nil)
			return
		}
		_ = s.Store.SetLoopMaxRounds(r.Context(), l.ID, l.MaxRounds)
		_ = s.Store.AdvanceLoop(r.Context(), l.ID, store.LoopRunning, l.Turn, "")
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say continue, accept or stop.", nil)
		return
	}
	s.closeLoopGate(r.Context(), l) // only reached when the decision went through
	out, _ := s.Store.Loop(r.Context(), l.ID)
	s.writeJSON(w, http.StatusOK, out)
}

// ---- GitHub review, for the roles of a loop ----

func (s *Server) githubItem(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if s.Inbox == nil || !strings.HasPrefix(id, "github-") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That is not a GitHub item.", nil)
		return "", false
	}
	return id, true
}

// POST /api/v1/inbox/items/{id}/github/review {event, body?, comments?:[{path,line,side?,body}]}
func (s *Server) handleGitHubReview(w http.ResponseWriter, r *http.Request) {
	id, ok := s.githubItem(w, r)
	if !ok {
		return
	}
	var body struct {
		Event    string                `json:"event"`
		Body     string                `json:"body"`
		Comments []inbox.ReviewComment `json:"comments"`
	}
	if !s.decodeLimited(w, r, &body, 1<<20) {
		return
	}
	if err := s.Inbox.GitHubReview(r.Context(), id, body.Event, body.Body, body.Comments); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// POST /api/v1/inbox/items/{id}/github/review-reply {commentId, text}
func (s *Server) handleGitHubReviewReply(w http.ResponseWriter, r *http.Request) {
	id, ok := s.githubItem(w, r)
	if !ok {
		return
	}
	var body struct {
		CommentID int64  `json:"commentId"`
		Text      string `json:"text"`
	}
	if !s.decodeLimited(w, r, &body, 1<<16) {
		return
	}
	if err := s.Inbox.GitHubReviewReply(r.Context(), id, body.CommentID, body.Text); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// GET /api/v1/inbox/items/{id}/github/review-state
func (s *Server) handleGitHubReviewState(w http.ResponseWriter, r *http.Request) {
	id, ok := s.githubItem(w, r)
	if !ok {
		return
	}
	st, err := s.Inbox.GitHubReviewState(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, st)
}

// describeLoop fills what the list groups by: the project the folder belongs to, and the groups its sessions are in.
func (s *Server) describeLoop(ctx context.Context, l *store.Loop) {
	if dir := strings.TrimRight(l.Workdir, "/"); dir != "" {
		l.Project = filepath.Base(dir)
		if ps, err := s.Store.Projects(ctx, "local"); err == nil {
			for _, p := range ps {
				if root := strings.TrimRight(p.Path, "/"); dir == root || strings.HasPrefix(dir, root+"/") {
					l.Project = p.Name
					break
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, r := range l.Roles {
		if r.SessionID == "" {
			continue
		}
		names, _ := s.Store.GroupNamesForSession(ctx, "local", r.SessionID)
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				l.Groups = append(l.Groups, n)
			}
		}
	}
}
