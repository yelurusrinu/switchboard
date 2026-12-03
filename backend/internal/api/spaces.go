package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * Spaces: the Inbox organised by what things are about, with no setup.
 *
 * Triage already reads every item; it now also names the space (a client,
 * partner, team or project: "HDFC") and the issue in it ("RH153308
 * onboarding kit error"). Items with the same names are one branch of the
 * Inbox's map (List | Map). Names are reused across reads (the prompt is
 * given the ones in use), so a new email about the same matter joins it.
 *
 * Nothing to create or maintain: you correct a misfiled item by moving it
 * (PUT /inbox/items/{id}/space), and the next reads follow that.
 */

// spaceIssueRule: how to name an issue. Broad enough that a stream of
// related messages lands together (a founder scans 5 issues, not 40 case
// numbers); the case IDs stay in the items.
const spaceIssueRule = `- issue: the workstream or matter in that space, 2-5 words, broad enough that related messages land together: "BGV document collection", "RippleHire ATS tickets", "Auditor comments", "IP whitelisting". Do NOT put case, ticket or candidate IDs in it, and do not make one issue per case: many cases of the same kind are one issue. Only a one-off problem big enough to track alone gets its own ("Production outage 12 Oct"). Prefer an issue already in use. For "Other" use a short kind ("Newsletters", "Login alerts").` + "\n\n"

// tidyName: a name from the model, trimmed, one line, capped.
func tidyName(s string, max int) string {
	s = strings.Join(strings.Fields(strings.Trim(s, ` "'.`)), " ")
	if s == "" {
		return ""
	}
	return truncateString(s, max)
}

// spaceNames: the spaces and issues in use, most items first, for the prompt
// ("HDFC: RH153308 onboarding kit error; BGV not initiated, 12 cases").
func spaceNames(kept map[string]*store.InboxSpace, max int) []string {
	type issueCount struct {
		name string
		n    int
	}
	spaces := map[string]map[string]int{}
	total := map[string]int{}
	for _, t := range kept {
		if t.Space == "" {
			continue
		}
		if spaces[t.Space] == nil {
			spaces[t.Space] = map[string]int{}
		}
		if t.Issue != "" {
			spaces[t.Space][t.Issue]++
		}
		total[t.Space]++
	}
	names := make([]string, 0, len(spaces))
	for s := range spaces {
		names = append(names, s)
	}
	sort.Slice(names, func(i, j int) bool {
		return total[names[i]] > total[names[j]] || (total[names[i]] == total[names[j]] && names[i] < names[j])
	})
	var out []string
	for _, s := range names {
		if len(out) >= max {
			break
		}
		var issues []issueCount
		for name, n := range spaces[s] {
			issues = append(issues, issueCount{name, n})
		}
		sort.Slice(issues, func(i, j int) bool {
			return issues[i].n > issues[j].n || (issues[i].n == issues[j].n && issues[i].name < issues[j].name)
		})
		var ins []string
		for i, ic := range issues {
			if i == 8 {
				break
			}
			ins = append(ins, ic.name)
		}
		line := s
		if len(ins) > 0 {
			line += ": " + strings.Join(ins, "; ")
		}
		out = append(out, line)
	}
	return out
}

type spaceItem struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Title     string `json:"title"`
	Sender    string `json:"sender"`
	Ask       string `json:"ask,omitempty"`
	Urgency   string `json:"urgency,omitempty"`
	Waiting   bool   `json:"waiting"`
	Unread    bool   `json:"unread"`
	At        string `json:"at"`
	Suggested string `json:"suggestion,omitempty"`
}

type spaceIssue struct {
	Name    string      `json:"name"`
	Waiting int         `json:"waiting"`
	Urgent  int         `json:"urgent"`
	Latest  string      `json:"latest"`
	Items   []spaceItem `json:"items"`
}

type spaceGroup struct {
	Name    string       `json:"name"`
	Waiting int          `json:"waiting"`
	Urgent  int          `json:"urgent"`
	Total   int          `json:"total"`
	Latest  string       `json:"latest"`
	Issues  []spaceIssue `json:"issues"`
}

// GET /api/v1/inbox/spaces?days=30: space -> issue -> items, what needs you
// first. Items triage has not read yet are in "Not sorted yet".
func (s *Server) handleInboxSpaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the Inbox.", err)
		return
	}
	kept, _ := s.Store.InboxTriageAll(ctx)
	filed, _ := s.Store.InboxSpacesAll(ctx)
	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		if n, err := time.ParseDuration(d + "h"); err == nil && n > 0 {
			days = int(n.Hours())
		}
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	spaces := map[string]map[string][]spaceItem{}
	for _, it := range items {
		at := it.SourceTime
		waiting := it.Status == store.InboxPending
		// Done and older than the window: not on the map (still searchable).
		if !waiting && at.Before(since) {
			continue
		}
		t := kept[it.ID]
		space, issue := "Not sorted yet", ""
		si := spaceItem{ID: it.ID, Source: it.Source, Title: it.Title, Sender: it.Sender, Waiting: waiting, Unread: !it.Read, At: at.UTC().Format(time.RFC3339)}
		if t != nil {
			si.Ask, si.Urgency, si.Suggested = t.Ask, t.Urgency, t.Suggestion
		}
		if f := filed[it.ID]; f != nil {
			if f.Space != "" {
				space, issue = f.Space, f.Issue
			} else if f.ByPerson {
				// Taken out of its group by the person: kept out.
				space = noGroup
			}
		}
		if issue == "" {
			issue = it.Title
		}
		if spaces[space] == nil {
			spaces[space] = map[string][]spaceItem{}
		}
		spaces[space][issue] = append(spaces[space][issue], si)
	}
	out := make([]spaceGroup, 0, len(spaces))
	for name, issues := range spaces {
		g := spaceGroup{Name: name}
		for iname, its := range issues {
			sort.Slice(its, func(i, j int) bool {
				if its[i].Waiting != its[j].Waiting {
					return its[i].Waiting
				}
				return its[i].At > its[j].At
			})
			is := spaceIssue{Name: iname, Items: its}
			for _, x := range its {
				if x.Waiting {
					is.Waiting++
				}
				if x.Waiting && x.Urgency == "high" {
					is.Urgent++
				}
				if x.At > is.Latest {
					is.Latest = x.At
				}
			}
			g.Issues = append(g.Issues, is)
			g.Waiting += is.Waiting
			g.Urgent += is.Urgent
			g.Total += len(its)
			if is.Latest > g.Latest {
				g.Latest = is.Latest
			}
		}
		sort.Slice(g.Issues, func(i, j int) bool {
			return rankBefore(g.Issues[i].Urgent, g.Issues[i].Waiting, g.Issues[i].Latest, g.Issues[j].Urgent, g.Issues[j].Waiting, g.Issues[j].Latest)
		})
		out = append(out, g)
	}
	// What needs you first: urgent, then waiting, then most recent. The
	// catch-alls last.
	sort.Slice(out, func(i, j int) bool {
		li, lj := lastPlace(out[i].Name), lastPlace(out[j].Name)
		if li != lj {
			return lj
		}
		if li {
			// The catch-alls in a fixed order: Other, No group, Not sorted yet.
			return catchAllOrder[out[i].Name] < catchAllOrder[out[j].Name]
		}
		return rankBefore(out[i].Urgent, out[i].Waiting, out[i].Latest, out[j].Urgent, out[j].Waiting, out[j].Latest)
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"spaces": out, "days": days})
}

func lastPlace(name string) bool {
	return name == "Other" || name == "Not sorted yet" || name == noGroup
}

// noGroup holds what the person took out of every group; reads leave it be.
const noGroup = "No group"

var catchAllOrder = map[string]int{"Other": 0, noGroup: 1, "Not sorted yet": 2}

func rankBefore(ui, wi int, li string, uj, wj int, lj string) bool {
	if ui != uj {
		return ui > uj
	}
	if wi != wj {
		return wi > wj
	}
	return li > lj
}

// PUT /api/v1/inbox/items/{id}/space {"space", "issue"}: file an item
// elsewhere (moved on the map, or changed on the message). The next reads
// reuse the name. An empty space takes it out of every group, for good:
// later reads leave it there until it is filed again.
func (s *Server) handleInboxSetSpace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Space string `json:"space"`
		Issue string `json:"issue"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	space, issue := tidyName(body.Space, 40), tidyName(body.Issue, 80)
	if space == "" {
		issue = ""
	}
	if space == noGroup || space == "Not sorted yet" {
		space, issue = "", ""
	}
	if _, err := s.Store.InboxItem(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such item.", err)
		return
	}
	if err := s.Store.PutInboxSpace(r.Context(), store.InboxSpace{ItemID: r.PathValue("id"), Space: space, Issue: issue, ByPerson: true}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not file it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"space": space, "issue": issue})
}

// parseSpaces reads "space" and "issue" from the model's JSON array (the
// triage answer or a filing answer), by item id.
func parseSpaces(text string) map[string]store.InboxSpace {
	start, end := strings.Index(text, "["), strings.LastIndex(text, "]")
	if start < 0 || end <= start {
		return nil
	}
	var raw []struct {
		ID    string `json:"id"`
		Space string `json:"space"`
		Issue string `json:"issue"`
	}
	if json.Unmarshal([]byte(text[start:end+1]), &raw) != nil {
		return nil
	}
	out := map[string]store.InboxSpace{}
	for _, r := range raw {
		space := tidyName(r.Space, 40)
		if r.ID == "" || space == "" {
			continue
		}
		out[r.ID] = store.InboxSpace{ItemID: r.ID, Space: space, Issue: tidyName(r.Issue, 80)}
	}
	return out
}

// One filing pass at a time.
var filingBusy sync.Mutex

const filingBatch = 30

// fileSpaces files recent items that have none yet (done ones too: the map
// shows the last weeks), a short look per item, many per model call. Runs
// after each sync, a few batches at a time so a large backlog drains over
// a few syncs rather than in one long burst.
func (s *Server) fileSpaces(ctx context.Context, maxBatches int) (int, error) {
	if !filingBusy.TryLock() {
		return 0, nil
	}
	defer filingBusy.Unlock()
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return 0, err
	}
	// The person's own rules first: they file in code, and what they file is not sent to the model.
	if n, err := s.applyGroupRules(ctx, items, false); err != nil {
		s.Log.Warn("group rules", "error", err)
	} else if n > 0 {
		s.Log.Info("group rules filed", "items", n)
	}
	// Then the group descriptions: for mail no filter filed, which group's written description fits, if any.
	// A mail one of them files is not sent to the model to be filed.
	if n, err := s.applyGroupDescriptions(ctx, items, false); err != nil {
		s.Log.Warn("group descriptions", "error", err)
	} else if n > 0 {
		s.Log.Info("group descriptions filed", "items", n)
	}
	filed, _ := s.Store.InboxSpacesAll(ctx)
	since := time.Now().Add(-30 * 24 * time.Hour)
	var todo []*store.InboxItem
	for _, it := range items {
		if filed[it.ID] != nil {
			continue
		}
		if it.Status != store.InboxPending && it.SourceTime.Before(since) {
			continue
		}
		if !s.aiAllowed(ctx, it) {
			continue
		}
		todo = append(todo, it)
	}
	done := 0
	var lastErr error
	for b := 0; b < maxBatches && b*filingBatch < len(todo); b++ {
		batch := todo[b*filingBatch : min((b+1)*filingBatch, len(todo))]
		callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		run, err := runAssistant(callCtx, "", filingPrompt(batch, filed, s.groupNotesPrompt(ctx)+s.petBriefFor(ctx)))
		cancel()
		if err != nil {
			lastErr = err
			s.Log.Warn("inbox filing failed", "items", len(batch), "error", err)
			break
		}
		got := parseSpaces(run.Text)
		for _, it := range batch {
			if f, ok := got[it.ID]; ok {
				if s.Store.PutInboxSpace(ctx, f) == nil {
					filed[it.ID] = &f
					done++
				}
			}
		}
	}
	return done, lastErr
}

func filingPrompt(batch []*store.InboxItem, filed map[string]*store.InboxSpace, notes string) string {
	var b strings.Builder
	b.WriteString("You sort a busy startup founder's inbox (email, Slack, Teams, GitHub) by what each item is about, so related messages sit together.\n\n")
	b.WriteString("For each item give:\n")
	b.WriteString(`- space: 1-3 words: the client, partner, team or project it concerns ("HDFC", "RippleHire", "Hiring", "Infra", "Finance"). Not a person unless they ARE the topic. "Other" for newsletters, promotions, notifications and noise.` + "\n")
	b.WriteString(spaceIssueRule)
	b.WriteString(notes)
	if names := spaceNames(filed, 40); len(names) > 0 {
		b.WriteString("Spaces and issues already in use (reuse these exact names when an item belongs; only make a new one when none fits):\n")
		for _, n := range names {
			b.WriteString("- " + n + "\n")
		}
		b.WriteString("\n")
	}
	for _, it := range batch {
		body := it.Summary
		if body == "" {
			body = it.FullContent
		}
		b.WriteString("=== id: " + it.ID + "\n")
		b.WriteString("Source: " + it.Source + ifThen(it.Channel != "", " · "+it.Channel) + "\nFrom: " + it.Sender + "\nSubject: " + it.Title + "\n")
		b.WriteString(truncateString(strings.TrimSpace(body), 400) + "\n\n")
	}
	b.WriteString(`Answer with ONLY a JSON array, one object per item: [{"id":"...","space":"...","issue":"..."}]`)
	return strings.ToValidUTF8(b.String(), "")
}

// POST /api/v1/inbox/spaces/sort: file what has no space yet, now.
func (s *Server) handleInboxSpacesSort(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	n, err := s.fileSpaces(r.Context(), 4)
	if err != nil && n == 0 {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not sort: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"filed": n})
}

// PUT /api/v1/inbox/spaces/rename {"space", "issue"?, "name"}: rename a
// space, or one issue in it, everywhere.
func (s *Server) handleInboxSpaceRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Space string `json:"space"`
		Issue string `json:"issue"`
		Name  string `json:"name"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	limit := 40
	if body.Issue != "" {
		limit = 80
	}
	name := tidyName(body.Name, limit)
	if body.Space == "" || name == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say what to rename and to what.", nil)
		return
	}
	n, err := s.Store.RenameInboxSpace(r.Context(), body.Space, body.Issue, name)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not rename.", err)
		return
	}
	// What was said about the group goes with its new name.
	_ = s.Store.RenameGroupNotes(r.Context(), body.Space, body.Issue, name)
	s.writeJSON(w, http.StatusOK, map[string]any{"renamed": n, "name": name})
}

// attachFiling puts each item's group and AI read on it (for lists other
// than the main Inbox list: search, a person's page), so the client can
// draw any list as a map.
func (s *Server) attachFiling(ctx context.Context, items []*store.InboxItem) {
	filed, _ := s.Store.InboxSpacesAll(ctx)
	triage, _ := s.Store.InboxTriageAll(ctx)
	for _, it := range items {
		if f := filed[it.ID]; f != nil {
			it.Space = f
		}
		if t := triage[it.ID]; t != nil && it.Triage == nil {
			t.Stale = t.Covers != it.ExternalID
			it.Triage = t
		}
	}
}
