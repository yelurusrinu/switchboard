package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Group rules: the person decides, in code, which group a mail goes in.
 *
 * A rule is a filter in the Inbox's own language (inbox/filter.go) and a group (and sub-group):
 *     domain:hdfc.bank.in subject:kit   ->   HDFC > Onboarding follow-ups
 * Terms in one rule are ANDed. Several rules may point at the same group (that is how you say "or"). The
 * FIRST rule, oldest first, that matches a mail files it. The model never overrides a rule, and a rule never
 * overrides a message you moved yourself.
 *
 * Order of authority for where a mail sits: you moved it (by_person) > a rule of yours > the model's guess.
 *
 * Cost: matching is plain string work, no model call. A mail a rule files is never sent to the model to be
 * filed, which saves a call.
 */

// ruleMatch finds the first enabled rule that files this mail, or nil.
func ruleMatch(rules []store.GroupRule, it store.InboxItem, now time.Time) *store.GroupRule {
	for i := range rules {
		r := &rules[i]
		if !r.Enabled || r.Space == "" {
			continue
		}
		if q := inbox.ParseQuery(r.Filter); !q.Empty() && q.Match(it, now) {
			return r
		}
	}
	return nil
}

// applyGroupRules files the mails these rules match. A mail you filed yourself is never touched. withExisting
// also re-files mail the model filed; without it only mail with no group yet is filed (what new mail is).
// It returns how many were filed, and fills `only` rows when given (for a preview, nothing is written).
func (s *Server) applyGroupRules(ctx context.Context, items []*store.InboxItem, withExisting bool) (int, error) {
	rules, err := s.Store.GroupRules(ctx)
	if err != nil || len(rules) == 0 {
		return 0, err
	}
	filed, _ := s.Store.InboxSpacesAll(ctx)
	now := time.Now()
	counts := map[string]int{}
	n := 0
	for _, it := range items {
		cur := filed[it.ID]
		if cur != nil && (cur.ByPerson || (!withExisting && cur.RuleID == "")) {
			continue
		}
		r := ruleMatch(rules, *it, now)
		if r == nil {
			continue
		}
		if cur != nil && cur.Space == r.Space && cur.Issue == r.Issue && cur.RuleID == r.ID {
			continue
		}
		ok, err := s.Store.PutRuleFiling(ctx, it.ID, r.Space, r.Issue, r.ID)
		if err != nil {
			return n, err
		}
		if ok {
			counts[r.ID]++
			n++
		}
	}
	for id, c := range counts {
		_ = s.Store.BumpGroupRule(ctx, id, c)
	}
	return n, nil
}

// whichGroup says where a rule would put a mail now, for the preview: the rule, or none.
type groupPreviewRow struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Sender  string `json:"sender,omitempty"`
	Now     string `json:"now,omitempty"`
	ByYou   bool   `json:"byYou,omitempty"`
	Changes bool   `json:"changes"`
}

func groupLabel(space, issue string) string {
	if space == "" {
		return ""
	}
	if issue != "" {
		return space + " > " + issue
	}
	return space
}

// POST /api/v1/inbox/group-rules/preview {space, issue?, filter}: which mails this filter would catch, today,
// and where each sits now. Writes nothing. Mail you filed yourself is shown but marked: it would not move.
func (s *Server) handleGroupRulePreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Space  string `json:"space"`
		Issue  string `json:"issue"`
		Filter string `json:"filter"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	q := inbox.ParseQuery(strings.TrimSpace(body.Filter))
	if q.Empty() {
		s.writeJSON(w, http.StatusOK, map[string]any{"total": 0, "rows": []groupPreviewRow{}, "empty": true})
		return
	}
	space, issue := tidyName(body.Space, 40), tidyName(body.Issue, 80)
	items, err := s.Store.InboxItems(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the Inbox.", err)
		return
	}
	filed, _ := s.Store.InboxSpacesAll(r.Context())
	now := time.Now()
	rows := []groupPreviewRow{}
	total, changing := 0, 0
	for _, it := range items {
		if !q.Match(*it, now) {
			continue
		}
		total++
		row := groupPreviewRow{ID: it.ID, Title: it.Title, Sender: it.Sender}
		if f := filed[it.ID]; f != nil {
			row.Now, row.ByYou = groupLabel(f.Space, f.Issue), f.ByPerson
			row.Changes = !f.ByPerson && (f.Space != space || f.Issue != issue)
		} else {
			row.Changes = true
		}
		if row.Changes {
			changing++
		}
		if len(rows) < 12 {
			rows = append(rows, row)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"total": total, "wouldChange": changing, "rows": rows})
}

// GET /api/v1/inbox/group-rules
func (s *Server) handleGroupRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.Store.GroupRules(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the rules.", err)
		return
	}
	if rules == nil {
		rules = []store.GroupRule{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// PUT /api/v1/inbox/group-rules {id?, space, issue?, filter, enabled, applyNow?}: add or change a rule. With
// applyNow the mail it matches that has no group yet, or that a rule filed, is filed now.
func (s *Server) handleGroupRuleSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		store.GroupRule
		ApplyNow bool `json:"applyNow"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	body.Space, body.Issue = tidyName(body.Space, 40), tidyName(body.Issue, 80)
	body.Filter = strings.TrimSpace(body.Filter)
	if body.Space == "" || body.Space == noGroup || body.Space == "Not sorted yet" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick the group it files into.", nil)
		return
	}
	if inbox.ParseQuery(body.Filter).Empty() || len(body.Filter) > 400 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Write a filter, for example from:hdfc.bank.in subject:kit.", nil)
		return
	}
	saved, err := s.Store.SaveGroupRule(r.Context(), body.GroupRule)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	filed := 0
	if body.ApplyNow && saved.Enabled {
		if items, err := s.Store.InboxItems(r.Context()); err == nil {
			filed, _ = s.applyGroupRules(r.Context(), items, true)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rule": saved, "filed": filed})
}

// DELETE /api/v1/inbox/group-rules/{id}
func (s *Server) handleGroupRuleDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteGroupRule(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
