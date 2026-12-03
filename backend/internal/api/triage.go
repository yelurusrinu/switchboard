package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Inbox triage (ROADMAP I2): a model reads each waiting item and says, in
 * one line, what is being asked; how urgent it is; whether it is really for
 * the person; and what to do with it (done, reply, hand to a named agent,
 * make a task, wait), with the reason.
 *
 * Suggestions only: nothing is done until the person clicks. What they do
 * with a suggestion (accepted, dismissed) is kept, and the recent ones go
 * back into the next prompt, so it learns their habits.
 *
 * The client asks (while the Inbox is open) for the items it shows that have
 * no read yet, with the agents it can hand to and the person's habits. Items
 * are read in batches (one model call for up to 10), each kept for the
 * message it covers: a new message on the thread is read afresh.
 */

type triageAgent struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Project string `json:"project,omitempty"`
}

type triageRequest struct {
	IDs    []string      `json:"ids"`
	Agents []triageAgent `json:"agents"`
	Habits []string      `json:"habits"`
}

// One triage pass at a time: a second request while one runs gets the kept
// results rather than paying for the same reads twice.
var triageBusy sync.Mutex

const triageBatch = 10

var triageSuggestions = map[string]bool{"done": true, "reply": true, "handover": true, "task": true, "wait": true}

// POST /api/v1/inbox/triage {"ids", "agents", "habits"}
func (s *Server) handleInboxTriage(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var req triageRequest
	if !s.decode(w, r, &req) {
		return
	}
	if len(req.IDs) > 40 || len(req.Agents) > 60 || len(req.Habits) > 40 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many at once.", nil)
		return
	}
	if !triageBusy.TryLock() {
		s.writeJSON(w, http.StatusOK, map[string]any{"triaged": 0, "busy": true})
		return
	}
	defer triageBusy.Unlock()
	done, lastErr := s.triageItems(r.Context(), req)
	if lastErr != nil && done == 0 {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Triage could not run: "+lastErr.Error(), lastErr)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"triaged": done})
}

// triageItems reads the given items that have no current read. The caller
// holds triageBusy.
func (s *Server) triageItems(ctx context.Context, req triageRequest) (int, error) {
	kept, _ := s.Store.InboxTriageAll(ctx)
	var todo []*store.InboxItem
	for _, id := range req.IDs {
		it, err := s.Store.InboxItem(ctx, id)
		if err != nil || it.Status != store.InboxPending {
			continue
		}
		if t := kept[id]; t != nil && t.Covers == it.ExternalID {
			continue
		}
		if !s.aiAllowed(ctx, it) {
			continue // AI off for this account: never sent to the model
		}
		todo = append(todo, it)
	}
	// Your group rules file a mail before the model sees it, so triage does not guess a group a rule has fixed.
	if len(todo) > 0 {
		_, _ = s.applyGroupRules(ctx, todo, false)
	}
	agents := map[string]bool{}
	for _, a := range req.Agents {
		agents[a.ID] = true
	}
	done := 0
	var lastErr error
	for start := 0; start < len(todo); start += triageBatch {
		end := min(start+triageBatch, len(todo))
		batch := todo[start:end]
		callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		run, err := runAssistant(callCtx, "", s.triagePrompt(ctx, batch, req, kept))
		cancel()
		if err != nil {
			lastErr = err
			s.Log.Warn("inbox triage failed", "items", len(batch), "error", err)
			break
		}
		spaces := parseSpaces(run.Text)
		for _, t := range parseTriage(run.Text) {
			var it *store.InboxItem
			for _, b := range batch {
				if b.ID == t.ItemID {
					it = b
				}
			}
			if it == nil {
				continue
			}
			if !triageSuggestions[t.Suggestion] {
				t.Suggestion = "wait"
			}
			if t.Suggestion == "handover" && !agents[t.SessionID] {
				// A named agent that is not one of yours: hand over, but let
				// the person pick.
				t.SessionID = ""
			}
			if t.Suggestion != "handover" {
				t.SessionID = ""
			}
			switch t.Urgency {
			case "high", "low":
			default:
				t.Urgency = "normal"
			}
			t.Covers, t.Model = it.ExternalID, run.Model
			t.Ask, t.Reason = truncateString(strings.TrimSpace(t.Ask), 300), truncateString(strings.TrimSpace(t.Reason), 300)
			if f, ok := spaces[t.ItemID]; ok {
				// A rule of yours or a move of yours already files this mail: the model's guess is dropped by the
				// store (PutInboxSpace never replaces either).
				_ = s.Store.PutInboxSpace(ctx, f)
			}
			if err := s.Store.PutInboxTriage(ctx, t); err == nil {
				done++
				s.afterTriage(ctx, it, &t)
			}
		}
	}
	return done, lastErr
}

func (s *Server) triagePrompt(ctx context.Context, batch []*store.InboxItem, req triageRequest, kept map[string]*store.InboxTriage) string {
	var b strings.Builder
	b.WriteString("You triage the user's email and Slack. You have no tools except memory; use what you remember about the people, clients and systems, and how the user handles them.\n\n")
	b.WriteString("For EACH item below decide:\n")
	b.WriteString(`- ask: what is wanted, one line, starting with who ("HDFC: candidate RH304679 cannot submit the pre-offer kit; asks us to check status"). For FYI mail, what it says.` + "\n")
	b.WriteString("- urgency: high (a client or production problem, a deadline today, someone blocked), normal, or low (newsletters, notifications, FYI).\n")
	b.WriteString("- forMe: false when it is not really for the user (a list, an automated notice, someone else's job, they are only copied).\n")
	b.WriteString("- suggestion: done (nothing to do), reply (the user should answer), handover (real work an agent should do; give sessionId from the agents list when one clearly fits), task (the user must do it later), wait (someone else is on it, or it needs time).\n")
	b.WriteString("- reason: a few words, why.\n")
	b.WriteString(`- space: what it is about, 1-3 words: the client, partner, team or project ("HDFC", "RippleHire", "Hiring", "Infra", "Finance"). Not a person unless they ARE the topic. "Other" for newsletters, notifications and noise.` + "\n")
	b.WriteString(spaceIssueRule)
	b.WriteString(s.groupNotesPrompt(ctx))
	b.WriteString(s.petBriefFor(ctx))
	filed, _ := s.Store.InboxSpacesAll(ctx)
	if names := spaceNames(filed, 40); len(names) > 0 {
		b.WriteString("Spaces and issues already in use (reuse these exact names when an item belongs to one; only make a new one when none fits):\n")
		for _, n := range names {
			b.WriteString("- " + n + "\n")
		}
		b.WriteString("\n")
	}
	if len(req.Habits) > 0 {
		b.WriteString("What the user usually does:\n")
		for _, h := range req.Habits {
			b.WriteString("- " + truncateString(h, 200) + "\n")
		}
		b.WriteString("\n")
	}
	if decided := recentDecisions(kept, 12); len(decided) > 0 {
		b.WriteString("How the user took your recent suggestions:\n")
		for _, d := range decided {
			b.WriteString("- " + d + "\n")
		}
		b.WriteString("\n")
	}
	if len(req.Agents) > 0 {
		b.WriteString("Agents the user can hand work to (id: name, project):\n")
		for _, a := range req.Agents {
			b.WriteString("- " + a.ID + ": " + truncateString(a.Label, 80) + ifThen(a.Project != "", ", "+a.Project) + "\n")
		}
		b.WriteString("\n")
	}
	if u := userFrom(ctx); u != nil {
		b.WriteString("The user is " + u.Name + ".\n\n")
	}
	for _, it := range batch {
		b.WriteString("=== id: " + it.ID + "\n")
		b.WriteString("Source: " + it.Source + ifThen(it.Channel != "", " · "+it.Channel) + ifThen(it.Folder != "", " · "+it.Folder) + "\n")
		b.WriteString("From: " + it.Sender + "\nSubject: " + it.Title + "\n")
		body := it.FullContent
		if body == "" {
			body = it.Summary
		}
		// The latest part matters most: keep the end of long threads. Cut on a
		// character boundary: a split one makes the whole prompt invalid UTF-8,
		// and jcode then fails before it starts ("Triage paused").
		if len(body) > 5000 {
			cut := len(body) - 5000
			for cut < len(body) && !utf8.RuneStart(body[cut]) {
				cut++
			}
			body = "…" + body[cut:]
		}
		b.WriteString(body + "\n\n")
	}
	b.WriteString(`Answer with ONLY a JSON array, one object per item, in this shape:
[{"id":"...","ask":"...","urgency":"normal","forMe":true,"suggestion":"reply","sessionId":"","reason":"...","space":"...","issue":"..."}]`)
	return b.String()
}

func recentDecisions(kept map[string]*store.InboxTriage, n int) []string {
	var list []*store.InboxTriage
	for _, t := range kept {
		if t.Decision != "" {
			list = append(list, t)
		}
	}
	// Newest first.
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].UpdatedAt.After(list[j-1].UpdatedAt); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	var out []string
	for _, t := range list[:min(n, len(list))] {
		if t.Decision == "corrected" {
			// The person's own version is the answer to learn from.
			line := "corrected to \"" + t.Suggestion + "\" (" + t.Urgency + ") for: " + truncateString(t.Ask, 120)
			if t.Correction != "" {
				line += "; their note: " + truncateString(t.Correction, 200)
			}
			out = append(out, line)
			continue
		}
		out = append(out, t.Decision+" \""+t.Suggestion+"\" for: "+truncateString(t.Ask, 120))
	}
	return out
}

// parseTriage reads the model's JSON array, tolerating a fence or prose around it.
func parseTriage(text string) []store.InboxTriage {
	start, end := strings.Index(text, "["), strings.LastIndex(text, "]")
	if start < 0 || end <= start {
		return nil
	}
	var raw []struct {
		ID         string `json:"id"`
		Ask        string `json:"ask"`
		Urgency    string `json:"urgency"`
		ForMe      *bool  `json:"forMe"`
		Suggestion string `json:"suggestion"`
		SessionID  string `json:"sessionId"`
		Reason     string `json:"reason"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &raw) != nil {
		return nil
	}
	out := make([]store.InboxTriage, 0, len(raw))
	for _, r := range raw {
		if r.ID == "" || strings.TrimSpace(r.Ask) == "" {
			continue
		}
		forMe := r.ForMe == nil || *r.ForMe
		out = append(out, store.InboxTriage{ItemID: r.ID, Ask: r.Ask, Urgency: strings.ToLower(r.Urgency), ForMe: forMe,
			Suggestion: strings.ToLower(strings.TrimSpace(r.Suggestion)), SessionID: strings.TrimSpace(r.SessionID), Reason: r.Reason})
	}
	return out
}

// POST /api/v1/inbox/items/{id}/triage {"decision": "accepted"|"dismissed"}
func (s *Server) handleInboxTriageDecide(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Decision string `json:"decision"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if body.Decision != "accepted" && body.Decision != "dismissed" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "decision is accepted or dismissed.", nil)
		return
	}
	if err := s.Store.DecideInboxTriage(r.Context(), r.PathValue("id"), body.Decision); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not record that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"recorded": true})
}

/**
 * PUT /api/v1/inbox/items/{id}/triage {"ask","urgency","forMe","suggestion","sessionId","reason","note"}
 *
 * The person's corrected read. Kept in place of the model's (marked
 * corrected, so it is not re-read until a new message), given to later reads
 * as an example, and, with their note, saved as a jcode memory so it
 * carries to the assistant and agents: "Inbox triage: for HDFC escalation
 * lists, only the items for Equal matter; suggest reply, not task".
 */
func (s *Server) handleInboxTriageCorrect(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Ask        string `json:"ask"`
		Urgency    string `json:"urgency"`
		ForMe      bool   `json:"forMe"`
		Suggestion string `json:"suggestion"`
		SessionID  string `json:"sessionId"`
		Reason     string `json:"reason"`
		Note       string `json:"note"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	body.Ask, body.Note = strings.TrimSpace(body.Ask), strings.TrimSpace(body.Note)
	switch {
	case body.Ask == "" || len(body.Ask) > 600 || len(body.Note) > 1000 || len(body.Reason) > 300:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say what is asked (a line), and keep the note short.", nil)
		return
	case !oneOf(body.Urgency, "high", "normal", "low"):
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "urgency is high, normal or low.", nil)
		return
	case !oneOf(body.Suggestion, "done", "reply", "handover", "task", "wait"):
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "suggestion is done, reply, handover, task or wait.", nil)
		return
	}
	id := r.PathValue("id")
	item, err := s.Store.InboxItem(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	all, _ := s.Store.InboxTriageAll(r.Context())
	before := all[id]
	t := store.InboxTriage{ItemID: id, Ask: body.Ask, Urgency: body.Urgency, ForMe: body.ForMe, Suggestion: body.Suggestion,
		SessionID: strings.TrimSpace(body.SessionID), Reason: strings.TrimSpace(body.Reason), Correction: body.Note}
	if err := s.Store.CorrectInboxTriage(r.Context(), t); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "There is no suggestion on this item to edit.", err)
		return
	}
	// The lesson, as a memory: what it said, what it should have said, why.
	var changed []string
	if before != nil {
		if before.Suggestion != t.Suggestion {
			changed = append(changed, "suggest "+t.Suggestion+" (not "+before.Suggestion+")")
		}
		if before.Urgency != t.Urgency {
			changed = append(changed, "urgency "+t.Urgency+" (not "+before.Urgency+")")
		}
		if before.ForMe != t.ForMe {
			if t.ForMe {
				changed = append(changed, "it is for the user")
			} else {
				changed = append(changed, "it is not really for the user")
			}
		}
		if normSpace(before.Ask) != normSpace(t.Ask) {
			changed = append(changed, "the ask is: "+truncateString(t.Ask, 160))
		}
	}
	saved := ""
	if len(changed) > 0 || body.Note != "" {
		from := headerLineValue(item.FullContent, "From: ")
		if from == "" {
			from = item.Sender
		}
		memo := "Inbox triage correction: for mail from " + orText(store.DomainOf(from), from) + " like " + strconv.Quote(truncateString(item.Title, 80)) + ", " + strings.Join(changed, "; ")
		if body.Note != "" {
			memo += ". The user says: " + body.Note
		}
		if mid, err := importMemory(r.Context(), s.jcodeBinary(), "global", "", memo); err != nil {
			s.Log.Warn("triage correction: memory not saved", "error", err)
		} else {
			saved = mid
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"triage": t, "memory": saved, "learned": changed})
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}
