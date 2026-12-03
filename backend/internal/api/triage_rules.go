package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Background triage and standing rules (ROADMAP I2, the rest of it).
 *
 * Background: after each sync, waiting items with no current read are
 * triaged on the server, with your agents and habits worked out here, so
 * the Inbox is already read when you open it (the switch in Preferences
 * turns it off; it is kept as a preference so the server honours it).
 *
 * Rules: "always do X with mail like this". A rule is a filter (the same
 * language as the search box) and an action: mark done, make a task, or
 * hand to a named agent. Replying and snoozing are never automatic. A rule
 * is only ever made by you, from the offer that appears once you have
 * accepted the same suggestion for the same sender address three times; it then
 * applies to new items as they are triaged, and each item it acts on says
 * so ("Done by your rule: from:hdfc.bank.in"), with Undo.
 */

const (
	triagePrefKey = "inbox.triage.enabled"
	rulesPrefKey  = "inbox.triage.rules"
	// Accepted suggestions for the same sender and action before offering a rule.
	ruleOfferAfter = 3
)

type triageRule struct {
	ID        string    `json:"id"`
	Match     string    `json:"match"`
	Action    string    `json:"action"` // done, task, handover
	SessionID string    `json:"sessionId,omitempty"`
	Label     string    `json:"label,omitempty"` // the agent's name, for display
	CreatedAt time.Time `json:"createdAt"`
	Applied   int       `json:"applied"`
}

var ruleActions = map[string]bool{"done": true, "task": true, "handover": true}

func (s *Server) triageRules(ctx context.Context) []triageRule {
	raw, ok, _ := s.Store.Preference(ctx, rulesPrefKey)
	var out []triageRule
	if ok {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Server) saveTriageRules(ctx context.Context, rules []triageRule) error {
	if rules == nil {
		rules = []triageRule{}
	}
	raw, _ := json.Marshal(rules)
	return s.Store.SetPreference(ctx, rulesPrefKey, string(raw))
}

// triageOn: the Preferences switch, default on.
func (s *Server) triageOn(ctx context.Context) bool {
	v, ok, _ := s.Store.Preference(ctx, triagePrefKey)
	return !ok || v != `false`
}

// afterTriage: what used to apply the first matching rule to a freshly read message. Rules are routines now (see
// convertRulesToRoutines), and routines run in the sweep after every sync, so nothing acts here any more. Kept as the
// hook background triage calls, so that sweeping right after a read is one line to add if it is ever wanted sooner.
func (s *Server) afterTriage(_ context.Context, _ *store.InboxItem, _ *store.InboxTriage) {}

func activityFor(action string) string {
	if action == "handover" {
		return "handover"
	}
	return action
}

func (s *Server) applyRule(ctx context.Context, it *store.InboxItem, rule triageRule) (string, error) {
	switch rule.Action {
	case "done":
		st := store.InboxDone
		if _, err := s.Store.PatchInboxItem(ctx, it.ID, store.InboxPatch{Status: &st}); err != nil {
			return "", err
		}
		s.syncInboxTask(ctx, it, store.InboxDone)
		return "Marked done by your rule: " + rule.Match, nil
	case "task":
		if it.TaskID != "" {
			return "Already a task", nil
		}
		title := inboxTaskTitle(it)
		task, err := s.Store.AddTask(ctx, "inbox:"+it.ID, "Inbox", title, fmt.Sprintf("From %s (%s)\n%s", orText(it.Sender, it.Source), it.ExternalURL, it.Summary), "local-trust")
		if err != nil {
			return "", err
		}
		_, _ = s.Store.PatchInboxItem(ctx, it.ID, store.InboxPatch{TaskID: &task.ID})
		return "Made a task by your rule: " + rule.Match, nil
	case "handover":
		if it.SessionID != "" {
			return "Already handed over", nil
		}
		brief := handoverBriefServer(it)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/"+rule.SessionID+"/message", strings.NewReader(jsonString(map[string]string{"content": brief}))).
			WithContext(context.WithValue(ctx, ctxUser, localUser()))
		req.SetPathValue("id", rule.SessionID)
		rec := httptest.NewRecorder()
		s.handleSendMessage(rec, req)
		if rec.Code >= 300 {
			return "", fmt.Errorf("the agent did not take it: HTTP %d", rec.Code)
		}
		sid := rule.SessionID
		_, _ = s.Store.PatchInboxItem(ctx, it.ID, store.InboxPatch{SessionID: &sid})
		return "Handed to " + orText(rule.Label, "the agent") + " by your rule: " + rule.Match, nil
	}
	return "", fmt.Errorf("unknown action %q", rule.Action)
}

// handoverBriefServer is the web app's handoverBrief, for rules.
func handoverBriefServer(it *store.InboxItem) string {
	where := "an email"
	if it.Source == "slack" {
		where = "a Slack message"
		if it.Channel != "" {
			where += " in " + it.Channel
		}
	}
	body := it.FullContent
	if body == "" {
		body = it.Summary
	}
	return fmt.Sprintf("I'm handing you %s from %s: %q.\nLink: %s\n\n--- Conversation ---\n%s\n--- End ---\n\nWork out what is being asked and do it. Tell me when it is done, or what you need from me.",
		where, orText(it.Sender, "someone"), it.Title, it.ExternalURL, truncateString(body, 20000))
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

/**
 * ruleOffers: patterns you keep accepting, not yet a rule. The sender's
 * address (or channel, for Slack) and the suggestion you took, counted over
 * accepted triage decisions.
 */
type ruleOffer struct {
	Match     string `json:"match"`
	Action    string `json:"action"`
	SessionID string `json:"sessionId,omitempty"`
	Count     int    `json:"count"`
	Example   string `json:"example"`
}

func (s *Server) ruleOffers(ctx context.Context) []ruleOffer {
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return nil
	}
	triage, _ := s.Store.InboxTriageAll(ctx)
	have := map[string]bool{}
	if rs, err := s.Store.Routines(ctx); err == nil {
		for _, r := range rs {
			if r.Match != "" {
				have[r.Match+"|"+pick(r.Action == store.RoutineAgent, "handover", r.Action)] = true
			}
		}
	}
	counts := map[string]*ruleOffer{}
	var order []string
	for _, it := range items {
		t := triage[it.ID]
		if t == nil || t.Decision != "accepted" || !ruleActions[t.Suggestion] {
			continue
		}
		match := ruleMatchFor(it)
		if match == "" {
			continue
		}
		key := match + "|" + t.Suggestion + "|" + t.SessionID
		if have[match+"|"+t.Suggestion] {
			continue
		}
		o := counts[key]
		if o == nil {
			o = &ruleOffer{Match: match, Action: t.Suggestion, SessionID: t.SessionID, Example: it.Title}
			counts[key] = o
			order = append(order, key)
		}
		o.Count++
	}
	var out []ruleOffer
	for _, k := range order {
		if o := counts[k]; o.Count >= ruleOfferAfter {
			out = append(out, *o)
		}
	}
	return out
}

// ruleMatchFor is the filter a rule for this item would use: the sender's
// own address for mail, the channel for Slack.
//
// Never the whole domain. A company sends many different kinds of mail from
// one domain (an alert, an invoice, a person), so "you did this 5 times for
// from:onemoney.in" was too broad to offer: it would have marked the next
// person's mail done too. One address is what "mail like this" can honestly
// mean. (Rules made earlier by domain keep working; only the offer changed.)
func ruleMatchFor(it *store.InboxItem) string {
	if it.Source == "slack" {
		if strings.HasPrefix(it.Channel, "#") {
			return "in:" + it.Channel
		}
		return ""
	}
	from := headerLineValue(it.FullContent, "From: ")
	if from == "" {
		return ""
	}
	a := strings.ToLower(strings.Trim(from[strings.LastIndex(from, "<")+1:], "<> "))
	if i := strings.Index(a, ">"); i >= 0 {
		a = a[:i]
	}
	if !strings.Contains(a, "@") || strings.ContainsAny(a, " \t\"") {
		return ""
	}
	return "from:" + a
}

/* ─────────────── background ─────────────── */

// TriageInBackground reads new items after each sync (desktop only).
func (s *Server) TriageInBackground(ctx context.Context) {
	if s.Inbox == nil {
		return
	}
	s.Inbox.AfterSync = func(source string) {
		go func() {
			bg := context.WithoutCancel(ctx)
			s.backgroundTriage(bg)
			// Then file what triage did not (done items, new spaces), when
			// the person has the reads on.
			if s.triageOn(bg) {
				if n, err := s.fileSpaces(bg, 2); n > 0 || err != nil {
					s.Log.Info("inbox filing", "filed", n, "error", err)
				}
			}
			// Then routines take what newly landed in their groups (drafts only).
			s.sweepRoutines(bg)
		}()
		go s.learnContacts(context.WithoutCancel(ctx))
	}
	// The addresses already in stored mail, once at start.
	go s.learnContacts(context.WithoutCancel(ctx))
}

func (s *Server) backgroundTriage(ctx context.Context) {
	if !s.triageOn(ctx) || !triageBusy.TryLock() {
		return
	}
	defer triageBusy.Unlock()
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return
	}
	kept, _ := s.Store.InboxTriageAll(ctx)
	conns, _ := s.Store.InboxIntegrations(ctx)
	rules := map[string][]inbox.Query{}
	for _, c := range conns {
		rules[c.Source] = inbox.LeaveOutRules(c.Settings.Muted)
	}
	now := time.Now()
	var ids []string
	for _, it := range items {
		if it.Status != store.InboxPending || inbox.LeftOut(rules[orText(it.Conn, it.Source)], *it, now) {
			continue
		}
		if t := kept[it.ID]; t != nil && t.Covers == it.ExternalID {
			continue
		}
		ids = append(ids, it.ID)
		if len(ids) == 40 {
			break
		}
	}
	if len(ids) == 0 {
		return
	}
	req := triageRequest{IDs: ids, Agents: s.triageAgents(ctx), Habits: s.triageHabits(ctx)}
	n, err := s.triageItems(ctx, req)
	s.Log.Info("background triage", "items", len(ids), "read", n, "error", err)
}

// triageAgents: your sessions (not archived, not terminals), most recent first.
func (s *Server) triageAgents(ctx context.Context) []triageAgent {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions?limit=60", nil).WithContext(context.WithValue(ctx, ctxUser, localUser()))
	rec := httptest.NewRecorder()
	s.handleListSessions(rec, req)
	var out struct {
		Items []sessions.Summary `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	var agents []triageAgent
	for _, it := range out.Items {
		if it.Archived || it.Runtime == "terminal" {
			continue
		}
		label := it.DisplayName
		if label == "" {
			label = it.Title
		}
		agents = append(agents, triageAgent{ID: it.SessionID, Label: label, Project: it.Project})
		if len(agents) == 50 {
			break
		}
	}
	return agents
}

// triageHabits: what you usually do per sender domain, from the activity log.
func (s *Server) triageHabits(ctx context.Context) []string {
	acts, err := s.Store.InboxActivitySince(ctx, time.Now().AddDate(0, 0, -60), 2000)
	if err != nil {
		return nil
	}
	type h struct {
		n       int
		actions map[string]int
		reason  string
	}
	by := map[string]*h{}
	var order []string
	for _, a := range acts {
		key := orText(a.SenderDomain, a.Sender)
		if key == "" {
			continue
		}
		x := by[key]
		if x == nil {
			x = &h{actions: map[string]int{}}
			by[key] = x
			order = append(order, key)
		}
		if a.Action == "why" {
			if x.reason == "" {
				x.reason = truncateString(a.Note, 140)
			}
			continue
		}
		x.n++
		x.actions[a.Action]++
	}
	var out []string
	for _, k := range order {
		x := by[k]
		if x.n < 2 {
			continue
		}
		var parts []string
		for a, n := range x.actions {
			parts = append(parts, fmt.Sprintf("%s %d", a, n))
		}
		line := k + ": " + strings.Join(parts, ", ")
		if x.reason != "" {
			line += "; because \"" + x.reason + "\""
		}
		out = append(out, line)
		if len(out) == 25 {
			break
		}
	}
	return out
}

/* ─────────────── HTTP ─────────────── */

// GET /api/v1/inbox/triage/rules: whether triage is on, and the patterns you keep accepting (offers). The rules
// themselves are routines now (GET /api/v1/routines); "rules" stays in the answer, empty, for older pages.
func (s *Server) handleTriageRules(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	offers := s.ruleOffers(r.Context())
	if offers == nil {
		offers = []ruleOffer{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"enabled": s.triageOn(r.Context()), "rules": []triageRule{}, "offers": offers})
}

// PUT /api/v1/inbox/triage/settings {"enabled"}
func (s *Server) handleTriageSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	v := "true"
	if !body.Enabled {
		v = "false"
	}
	if err := s.Store.SetPreference(r.Context(), triagePrefKey, v); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"enabled": body.Enabled})
}

// POST /api/v1/inbox/triage/rules {"match","action","sessionId","label"}: "Make it a rule" on an offer. It makes a
// ROUTINE with that filter and action (handover is the routine action "agent"), so there is one place to see, pause,
// edit and remove it. The same filter and action twice is the one routine.
func (s *Server) handleAddTriageRule(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var rule triageRule
	if !s.decode(w, r, &rule) {
		return
	}
	rule.Match = strings.TrimSpace(rule.Match)
	if rule.Match == "" || len(rule.Match) > 300 || inbox.ParseQuery(rule.Match).Empty() || !ruleActions[rule.Action] {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A rule needs a filter and an action (done, task or handover).", nil)
		return
	}
	if rule.Action == "handover" && !validSessionID(rule.SessionID) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick the agent to hand it to.", nil)
		return
	}
	action := pick(rule.Action == "handover", store.RoutineAgent, rule.Action)
	existing, _ := s.Store.Routines(r.Context())
	for _, x := range existing {
		if x.Match == rule.Match && x.Action == action && x.AgentSession == rule.SessionID {
			s.writeJSON(w, http.StatusOK, map[string]any{"routine": x})
			return
		}
	}
	if len(existing) >= 100 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That is a lot of routines; remove some first.", nil)
		return
	}
	rt := store.Routine{Match: rule.Match, Action: action, Enabled: true}
	if action == store.RoutineAgent {
		rt.AgentSession, rt.AgentTitle = rule.SessionID, rule.Label
		rt.Instruction = "Work out what is being asked and prepare the reply or the next step in my voice."
	}
	saved, err := s.Store.SaveRoutine(r.Context(), rt)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"routine": saved})
}

// DELETE /api/v1/inbox/triage/rules/{id}: kept for older pages. Rules are routines, so this removes the routine.
func (s *Server) handleDeleteTriageRule(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteRoutine(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not remove it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
