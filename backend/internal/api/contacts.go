package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

var contactsBusy sync.Mutex

// learnContacts records the addresses in stored mail (Gmail and Outlook),
// leaving out your own accounts. Runs at start and after each sync.
func (s *Server) learnContacts(ctx context.Context) {
	if !contactsBusy.TryLock() {
		return
	}
	defer contactsBusy.Unlock()
	items, err := s.Store.InboxItems(ctx)
	if err != nil {
		return
	}
	conns, _ := s.Store.InboxIntegrations(ctx)
	var mine []string
	for _, c := range conns {
		if strings.Contains(c.Account, "@") {
			mine = append(mine, c.Account)
		}
	}
	mail := make([]store.InboxItem, 0, len(items))
	for _, it := range items {
		if it.Source == "gmail" || it.Source == "outlook" {
			mail = append(mail, *it)
		}
	}
	if err := s.Store.LearnContacts(ctx, "mail", mail, mine); err != nil {
		s.Log.Warn("contacts: not learned", "error", err)
	}
	// The address books (Outlook's people and contacts, Google's contacts and
	// people you emailed), at most every six hours: they change slowly.
	if s.Inbox != nil && time.Since(lastDirectory) > 6*time.Hour {
		lastDirectory = time.Now()
		if err := s.Store.AddDirectoryContacts(ctx, "outlook", s.Inbox.MicrosoftPeople(ctx)); err != nil {
			s.Log.Warn("contacts: directory not added", "error", err)
		}
		if err := s.Store.AddDirectoryContacts(ctx, "google", s.Inbox.GooglePeople(ctx)); err != nil {
			s.Log.Warn("contacts: Google contacts not added", "error", err)
		}
	}
}

var lastDirectory time.Time

// GET /api/v1/contacts?q=pri&limit=8: addresses seen in your mail, best first.
func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	list, err := s.Store.SearchContacts(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read contacts.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list, "known": s.Store.ContactCount(r.Context())})
}
