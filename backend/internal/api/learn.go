package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Learning how the person writes, from their edits.
 *
 * When they change a text the model wrote (a generated reply, or a draft)
 * before saving or sending it, the two versions go to the model, which says
 * what changed and asks one to three short questions about it ("You took out
 * the greeting: always, or only on Slack?"). Their answers become style
 * rules: kept in the Manager (inbox.style, shown and editable), given to
 * every later draft, and saved as a jcode memory so their agents write the
 * same way.
 *
 *   POST /inbox/items/{id}/learn        {"before","after"}  -> {changed, observations, questions}
 *   POST /inbox/style                   {"itemId","rules"}  -> saves the rules
 *   GET  /inbox/style                                       -> {rules}
 *   PUT  /inbox/style                   {"rules"}           -> replaces them (edit / delete)
 */

const stylePref = "inbox.style"

type styleRule struct {
	Text   string `json:"text"`
	Source string `json:"source,omitempty"` // gmail, slack, ... or "" for everywhere
	At     string `json:"at"`
}

func (s *Server) styleRules(ctx context.Context) []styleRule {
	v, ok, _ := s.Store.Preference(ctx, stylePref)
	var out []styleRule
	if ok {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// styleForPrompt is the rules as lines for a drafting prompt, those for this source and the general ones.
func (s *Server) styleForPrompt(ctx context.Context, source string) string {
	var b strings.Builder
	for _, r := range s.styleRules(ctx) {
		if r.Source == "" || r.Source == source {
			b.WriteString("- " + r.Text + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\nHow the user writes (their own rules, follow them):\n" + b.String()
}

func (s *Server) handleInboxLearn(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Before string `json:"before"`
		After  string `json:"after"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	before, after := strings.TrimSpace(body.Before), strings.TrimSpace(body.After)
	if before == "" || after == "" || len(before)+len(after) > 40000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Both versions are needed.", nil)
		return
	}
	if normSpace(before) == normSpace(after) {
		s.writeJSON(w, http.StatusOK, map[string]any{"changed": false, "observations": []string{}, "questions": []learnQuestion{}})
		return
	}
	item, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	// The composer's own edit card is asking about this message: the pet does not ask it again.
	s.petEdits.handled(item.ID)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	obs, qs, err := s.learnFromEdit(ctx, item, before, after)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not look at the edits: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"changed": true, "observations": obs, "questions": qs})
}

// learnFromEdit sends the model's version and the person's version to the model, which says what the edits say
// about how they write and asks one to three short questions to confirm it. Used by the composer's edit card and
// by the pet's "you changed my draft" question.
func (s *Server) learnFromEdit(ctx context.Context, item *store.InboxItem, before, after string) ([]string, []learnQuestion, error) {
	existing := s.styleForPrompt(ctx, item.Source)
	prompt := `You help the user write their email and Slack messages. The model drafted a message and the user edited it before sending. Compare the two and work out what the edits say about how they write: tone, length, greeting and sign-off, formality, words they avoid, facts they corrected, structure.

Ignore edits that are only about this one message (a date, a fact, a name). Look for habits worth keeping.` + existing + `
Then ask the user 1 to 3 short, specific questions to confirm the habit, each with 2 to 4 short answer options they can tap (the last may be a "just this once" kind of option). Each option carries the rule to save if chosen, written as an instruction for future drafts (e.g. "No greeting in Slack replies"), or "" if nothing should be saved. Say whether the rule is for "` + item.Source + `" only or "" for everywhere.

If the edits show no habit, return no questions.

Reply with JSON only:
{"observations": ["what changed, in a few words", ...], "questions": [{"q": "...", "options": [{"label": "...", "rule": "...", "source": ""}]}]}

Channel: ` + item.Source + `
Conversation subject: ` + item.Title + `

--- Draft by the model ---
` + truncateString(before, 12000) + `
--- What the user sent / saved ---
` + truncateString(after, 12000) + `
--- End ---`
	run, err := runAssistant(ctx, "", prompt)
	if err != nil {
		return nil, nil, err
	}
	obs, qs := parseLearn(run.Text)
	return obs, qs, nil
}

type learnOption struct {
	Label  string `json:"label"`
	Rule   string `json:"rule"`
	Source string `json:"source"`
}
type learnQuestion struct {
	Q       string        `json:"q"`
	Options []learnOption `json:"options"`
}

func parseLearn(text string) ([]string, []learnQuestion) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	obs, qs := []string{}, []learnQuestion{}
	if start < 0 || end <= start {
		return obs, qs
	}
	var raw struct {
		Observations []string        `json:"observations"`
		Questions    []learnQuestion `json:"questions"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &raw) != nil {
		return obs, qs
	}
	for _, o := range raw.Observations {
		if o = strings.TrimSpace(o); o != "" && len(obs) < 5 {
			obs = append(obs, o)
		}
	}
	for _, q := range raw.Questions {
		if strings.TrimSpace(q.Q) == "" || len(q.Options) == 0 || len(qs) >= 3 {
			continue
		}
		if len(q.Options) > 4 {
			q.Options = q.Options[:4]
		}
		qs = append(qs, q)
	}
	return obs, qs
}

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func (s *Server) handleInboxStyleGet(w http.ResponseWriter, r *http.Request) {
	rules := s.styleRules(r.Context())
	if rules == nil {
		rules = []styleRule{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// addStyleRules keeps new rules (a rule already kept is not added twice, and at most 60 are kept), and saves
// each new one as a jcode memory so the person's agents write the same way. Returns every rule now kept and
// the ones that were new.
func (s *Server) addStyleRules(ctx context.Context, in []styleRule) (kept, added []styleRule, err error) {
	kept = s.styleRules(ctx)
	for _, n := range in {
		n.Text = strings.TrimSpace(n.Text)
		if n.Text == "" || len(n.Text) > 300 {
			continue
		}
		dup := false
		for _, e := range kept {
			if strings.EqualFold(normSpace(e.Text), normSpace(n.Text)) && e.Source == n.Source {
				dup = true
			}
		}
		if dup {
			continue
		}
		n.At = time.Now().UTC().Format(time.RFC3339)
		kept = append(kept, n)
		added = append(added, n)
	}
	if len(kept) > 60 {
		kept = kept[len(kept)-60:]
	}
	if kept == nil {
		kept = []styleRule{}
	}
	b, _ := json.Marshal(kept)
	if err := s.Store.SetPreference(ctx, stylePref, string(b)); err != nil {
		return nil, nil, err
	}
	for _, a := range added {
		where := "messages"
		if a.Source != "" {
			where = a.Source + " messages"
		}
		if _, err := importMemory(ctx, s.jcodeBinary(), "global", "", "How the user writes "+where+": "+a.Text); err != nil {
			s.Log.Warn("inbox style: memory not saved", "error", err)
		}
	}
	return kept, added, nil
}

// POST adds rules (from answers); a rule already kept is not added twice.
func (s *Server) handleInboxStyleAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules []styleRule `json:"rules"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	rules, added, err := s.addStyleRules(r.Context(), body.Rules)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "added": len(added)})
}

func (s *Server) handleInboxStylePut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules []styleRule `json:"rules"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.Rules) > 60 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many rules.", nil)
		return
	}
	if !s.saveStyle(w, r, body.Rules) {
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": body.Rules})
}

func (s *Server) saveStyle(w http.ResponseWriter, r *http.Request, rules []styleRule) bool {
	if rules == nil {
		rules = []styleRule{}
	}
	b, _ := json.Marshal(rules)
	if err := s.Store.SetPreference(r.Context(), stylePref, string(b)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return false
	}
	return true
}

// DELETE /api/v1/inbox/items/{id}/drafts/{message}: discard the draft in Gmail.
func (s *Server) handleInboxDraftDiscard(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if err := s.Inbox.DiscardGmailDraft(r.Context(), r.PathValue("id"), r.PathValue("message")); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"discarded": true})
}

// POST /api/v1/inbox/items/{id}/drafts/{message}/send: send the draft as it is in Gmail.
func (s *Server) handleInboxDraftSend(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	// {"noTrail": true}: send it without the earlier emails under it. No body means the default, with them.
	var opt struct {
		NoTrail bool `json:"noTrail"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&opt)
	}
	if err := s.Inbox.SendGmailDraft(r.Context(), r.PathValue("id"), r.PathValue("message"), opt.NoTrail); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}
