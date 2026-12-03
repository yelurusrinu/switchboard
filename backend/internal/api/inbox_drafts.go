package api

import (
	"context"
	"net/http"
	"sort"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * GET /api/v1/inbox/drafts: drafts waiting to be sent, from every connected
 * mail account (Gmail's DRAFT label, Outlook's Drafts folder), newest first.
 * Read live, like a browsed folder; the rows are kept on this Mac so opening
 * one works as in the inbox. An account that cannot be read is named in
 * "errors" and the rest still show.
 */
func (s *Server) handleInboxDrafts(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	conns, err := s.Store.InboxIntegrations(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the accounts.", err)
		return
	}
	var mail []string
	for _, c := range conns {
		if k := store.ConnKind(c.Source); (k == "gmail" || k == "outlook") && c.Status != "disconnected" {
			mail = append(mail, c.Source)
		}
	}
	results := make([]draftsResult, len(mail))
	var wg sync.WaitGroup
	for i, conn := range mail {
		wg.Add(1)
		go func(i int, conn string) {
			defer wg.Done()
			results[i] = s.draftsOf(r.Context(), conn)
			results[i].conn = conn
		}(i, conn)
	}
	wg.Wait()
	items := []store.InboxItem{}
	errs := map[string]string{}
	more := []string{}
	for _, res := range results {
		if res.err != "" {
			errs[res.conn] = res.err
		}
		if res.more {
			more = append(more, res.conn)
		}
		items = append(items, res.items...)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].SourceTime.After(items[j].SourceTime) })
	// The AI read made earlier travels with each draft's thread, so the Drafts view can show it.
	ptrs := make([]*store.InboxItem, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	s.inboxDecorate(r.Context(), ptrs, s.inboxMe(r.Context(), conns))
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "errors": errs, "more": more})
}

// draftsOf reads one account's drafts (first page) and keeps the rows.
type draftsResult struct {
	items []store.InboxItem
	err   string
	conn  string
	more  bool
}

func (s *Server) draftsOf(ctx context.Context, conn string) (res draftsResult) {
	box := "DRAFT"
	if store.ConnKind(conn) == "outlook" {
		boxes, err := s.Inbox.Mailboxes(ctx, conn)
		if err != nil {
			res.err = err.Error()
			return
		}
		box = ""
		for _, b := range boxes {
			if b.System && b.Name == "Drafts" {
				box = b.ID
			}
		}
		if box == "" {
			return
		}
	}
	page, err := s.Inbox.MailboxList(ctx, conn, box, "")
	if err != nil {
		res.err = err.Error()
		return
	}
	if err := s.Store.KeepBrowsedItems(ctx, page.Items); err != nil {
		res.err = err.Error()
		return
	}
	for i := range page.Items {
		page.Items[i].HasDraft = true
		if it, err := s.Store.InboxItem(ctx, page.Items[i].ID); err == nil {
			it.Starred, it.Read = page.Items[i].Starred, page.Items[i].Read
			it.Summary, it.Channel, it.SourceTime, it.Sender = page.Items[i].Summary, page.Items[i].Channel, page.Items[i].SourceTime, page.Items[i].Sender
			it.HasDraft = true
			page.Items[i] = *it
		}
	}
	res.items, res.more = page.Items, page.Next != ""
	return
}
