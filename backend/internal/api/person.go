package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Person page (Inbox v2, D2): everything with one person across mail,
// Slack and Teams, newest first, from what is kept on this Mac. A person is
// matched by their email (exact, in the conversation's From/To/Cc lines)
// and by their name as the sender, so a Slack DM and an email from the same
// person both come up.

type personSummary struct {
	Name     string             `json:"name"`
	Email    string             `json:"email,omitempty"`
	Items    []*store.InboxItem `json:"items"`
	Sources  map[string]int     `json:"sources"`
	Usual    string             `json:"usual,omitempty"`
	Waiting  int                `json:"waiting"`
	Awaiting int                `json:"awaiting"`
}

// GET /api/v1/inbox/person?name=&email=
func (s *Server) handleInboxPerson(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	email := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("email")))
	if name == "" && email == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say who.", nil)
		return
	}
	// A name alone: its email from contacts, when one person has it.
	if email == "" && name != "" {
		if found, err := s.Store.SearchContacts(r.Context(), name, 3); err == nil {
			for _, c := range found {
				if strings.EqualFold(c.Name, name) {
					email = strings.ToLower(c.Email)
					break
				}
			}
		}
	}
	if name == "" && email != "" {
		if found, err := s.Store.SearchContacts(r.Context(), email, 1); err == nil && len(found) == 1 {
			name = found[0].Name
		}
	}
	items, err := s.Store.AllInboxItems(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	out := personSummary{Name: name, Email: email, Sources: map[string]int{}, Items: []*store.InboxItem{}}
	lname := strings.ToLower(name)
	for _, it := range items {
		if !personMatches(it, lname, email) {
			continue
		}
		out.Items = append(out.Items, it)
		out.Sources[it.Source]++
		if it.Status == store.InboxPending {
			out.Waiting++
		}
		if it.AwaitingSince != nil && it.Status == store.InboxDone {
			out.Awaiting++
		}
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return out.Items[i].SourceTime.After(out.Items[j].SourceTime) })
	// Their usual channel: where most of it is (ties to the most recent).
	best := 0
	for src, n := range out.Sources {
		if n > best || (n == best && len(out.Items) > 0 && out.Items[0].Source == src) {
			best, out.Usual = n, src
		}
	}
	for _, it := range out.Items {
		it.FullContent = ""
	}
	if len(out.Items) > 200 {
		out.Items = out.Items[:200]
	}
	s.attachFiling(r.Context(), out.Items)
	s.writeJSON(w, http.StatusOK, out)
}

// personMatches: the email in the conversation's headers, or the name as
// its sender (exactly, ignoring case) or in a DM's title.
func personMatches(it *store.InboxItem, lname, email string) bool {
	if email != "" {
		for _, line := range strings.Split(it.FullContent, "\n") {
			if (strings.HasPrefix(line, "From: ") || strings.HasPrefix(line, "To: ") || strings.HasPrefix(line, "Cc: ")) && strings.Contains(strings.ToLower(line), email) {
				return true
			}
		}
	}
	if lname == "" {
		return false
	}
	if strings.EqualFold(it.Sender, lname) {
		return true
	}
	// Chats: "Group: Usha Kiran, ..." or a one-to-one titled with their name.
	if (it.Source == "slack" || it.Source == "teams") && strings.Contains(strings.ToLower(it.Channel+" "+it.Title), lname) && len(lname) >= 4 {
		return true
	}
	return false
}
