package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The Inbox a page at a time.
 *
 * The page used to download every kept message (1,000 of them, 1.7 MB compressed, most of it message text) on
 * each refresh and filter them itself. Now it asks for what it is showing:
 *
 *   GET /api/v1/inbox/page?view=waiting&source=&conn=&folder=&tab=all|you|mentions|other&kind=&q=&offset=0&limit=100&tz=330
 *       -> {items, total, offset, limit, days: [{day, count}], tabs: {all, you, mentions, other, kinds}, hidden}
 *     The newest `limit` messages of the view from `offset`, how many the view holds in all, how many fall on
 *     each day (the whole view, in the caller's time zone: `tz` is minutes ahead of UTC), and the counts of the
 *     tabs over the whole view (before the tab is applied). `q` is the search box, in the same filter language
 *     as search, over the whole view.
 *   GET /api/v1/inbox/counts
 *       -> {views: {waiting: {total, unread, conns: {conn: {total, unread, folders: {name: {total, unread}}}}}, ...}}
 *     What the left bar counts, per view, account and folder.
 *   GET /api/v1/inbox/items/{id}
 *       -> one item, as the list shows it (the open message, a link from a task or a notification).
 *
 * The rules for what is in a view are the web's inView/folderOf, in Go. GET /api/v1/inbox is unchanged (the
 * assistant, the tools and older clients read the whole list).
 */

const (
	pageDefault = 100
	pageMax     = 500
)

// inboxInView mirrors the web's inView: whether an item belongs in a view.
func inboxInView(it *store.InboxItem, view string) bool {
	switch view {
	case "meetings":
		return it.Source == "meetings"
	case "tasks":
		return false
	}
	if it.Source == "meetings" && view != "saved" {
		return false
	}
	switch view {
	case "awaiting":
		return it.AwaitingSince != nil && it.Status == store.InboxDone
	case "drafts":
		return it.HasDraft && (it.Source == "gmail" || it.Source == "outlook")
	case "saved":
		return it.Starred
	case "waiting":
		return it.Status == store.InboxPending
	}
	return it.Status == view
}

// inboxFolderOf mirrors the web's folderOf: the folder a message is shown under in the left bar.
func inboxFolderOf(it *store.InboxItem) string {
	if it.Folder != "" {
		return it.Folder
	}
	if it.Source == "gmail" || it.Source == "outlook" {
		return "Inbox"
	}
	if it.Channel == "Direct message" || strings.HasPrefix(it.Channel, "Group") {
		return "Direct messages"
	}
	return "Mentions"
}

// inboxConnOf is the account an item belongs to.
func inboxConnOf(it *store.InboxItem) string {
	if it.Conn != "" {
		return it.Conn
	}
	return it.Source
}

type pageDay struct {
	Day   string `json:"day"` // 2026-10-28, in the caller's time zone
	Count int    `json:"count"`
}

type pageTabs struct {
	All      int `json:"all"`
	You      int `json:"you"`
	Mentions int `json:"mentions"`
	// ForYou is You and Mentions together: the simple Inbox's one tab for mail that is for you (Other is the other).
	ForYou int            `json:"forYou"`
	Other  int            `json:"other"`
	Kinds  map[string]int `json:"kinds"`
}

// pageTabCounts is the web's splitCounts, over the whole view.
func pageTabCounts(items []*store.InboxItem) pageTabs {
	t := pageTabs{Kinds: map[string]int{}}
	for _, it := range items {
		t.All++
		switch {
		case it.Addressed:
			t.You++
			t.ForYou++
		case it.Mentioned:
			t.Mentions++
			t.ForYou++
		default:
			t.Other++
			k := it.Kind
			if k == "" {
				k = "other"
			}
			t.Kinds[k]++
		}
	}
	return t
}

// inTab: whether an item is under a tab (the web's split).
func inTab(it *store.InboxItem, tab, kind string) bool {
	switch tab {
	case "you":
		return it.Addressed
	case "mentions":
		return it.Mentioned && !it.Addressed
	case "foryou":
		return it.Addressed || it.Mentioned
	case "other":
		if it.Mentioned || it.Addressed {
			return false
		}
		k := it.Kind
		if k == "" {
			k = "other"
		}
		return kind == "" || k == kind
	}
	return true
}

// GET /api/v1/inbox/page
func (s *Server) handleInboxPage(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false, "items": []any{}, "total": 0})
		return
	}
	q := r.URL.Query()
	view := q.Get("view")
	if view == "" {
		view = "waiting"
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = pageDefault
	}
	if limit > pageMax {
		limit = pageMax
	}
	tz, _ := strconv.Atoi(q.Get("tz"))
	loc := time.FixedZone("caller", tz*60)
	items, hidden, _, err := s.inboxLoad(r.Context(), false)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	source, conn, folder := q.Get("source"), q.Get("conn"), q.Get("folder")
	search := strings.TrimSpace(q.Get("q"))
	var query inbox.Query
	if search != "" {
		query = inbox.ParseQuery(strings.ToLower(search))
	}
	now := time.Now()
	var base []*store.InboxItem
	for _, it := range items {
		if !inboxInView(it, view) {
			continue
		}
		if source != "" && it.Source != source {
			continue
		}
		if conn != "" && inboxConnOf(it) != conn {
			continue
		}
		if folder != "" && inboxFolderOf(it) != folder {
			continue
		}
		if search != "" && !query.Match(*it, now) {
			continue
		}
		base = append(base, it)
	}
	tabs := pageTabCounts(base)
	tab, kind := q.Get("tab"), q.Get("kind")
	var list []*store.InboxItem
	for _, it := range base {
		if inTab(it, tab, kind) {
			list = append(list, it)
		}
	}
	// Waiting longest first: the ones to chase.
	if view == "awaiting" {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i].AwaitingSince, list[j].AwaitingSince
			if a == nil || b == nil {
				return a == nil && b != nil
			}
			return a.Before(*b)
		})
	}
	// The days of the whole list, newest first, so the heading can say how many are on a day.
	counts := map[string]int{}
	var order []string
	for _, it := range list {
		d := it.SourceTime.In(loc).Format("2006-01-02")
		if _, ok := counts[d]; !ok {
			order = append(order, d)
		}
		counts[d]++
	}
	days := make([]pageDay, 0, len(order))
	for _, d := range order {
		days = append(days, pageDay{Day: d, Count: counts[d]})
	}
	total := len(list)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	out := list[offset:end]
	if out == nil {
		out = []*store.InboxItem{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"available": true, "items": out, "total": total, "offset": offset, "limit": limit,
		"days": days, "tabs": tabs, "hidden": hidden,
	})
}

type countPair struct {
	Total  int `json:"total"`
	Unread int `json:"unread"`
}

type connCount struct {
	countPair
	Folders map[string]countPair `json:"folders"`
}

type viewCount struct {
	countPair
	Conns map[string]*connCount `json:"conns"`
}

// GET /api/v1/inbox/counts: what the left bar counts.
func (s *Server) handleInboxCounts(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false, "views": map[string]any{}})
		return
	}
	items, hidden, _, err := s.inboxLoad(r.Context(), false)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	views := map[string]*viewCount{}
	for _, v := range []string{"waiting", "snoozed", "done", "awaiting", "saved", "drafts", "meetings"} {
		views[v] = &viewCount{Conns: map[string]*connCount{}}
	}
	for _, it := range items {
		for name, vc := range views {
			if !inboxInView(it, name) {
				continue
			}
			vc.Total++
			if !it.Read {
				vc.Unread++
			}
			c := inboxConnOf(it)
			cc := vc.Conns[c]
			if cc == nil {
				cc = &connCount{Folders: map[string]countPair{}}
				vc.Conns[c] = cc
			}
			cc.Total++
			if !it.Read {
				cc.Unread++
			}
			f := inboxFolderOf(it)
			p := cc.Folders[f]
			p.Total++
			if !it.Read {
				p.Unread++
			}
			cc.Folders[f] = p
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"available": true, "views": views, "hidden": hidden})
}

// GET /api/v1/inbox/state: the accounts and their state, without any message. What the page needs to know which
// accounts are connected and syncing; cheap, so it can be asked every few seconds while a sync runs.
func (s *Server) handleInboxState(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false, "sources": []any{}})
		return
	}
	conns, _ := s.Store.InboxIntegrations(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"sources":   s.inboxSources(conns),
		"durable":   s.Inbox.Secrets.Durable(),
		"shared":    s.Inbox.Shared,
	})
}

// GET /api/v1/inbox/brief?tz=330: the lists the morning brief shows, worked out here (the web's buildDigest):
// waiting mail that arrived since 6 pm yesterday (the caller's time), waiting items the AI read calls urgent
// (or high priority where there is no read, other than Gmail's own flag), and conversations you wrote last
// in more than two days ago with no answer.
func (s *Server) handleInboxBrief(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false, "overnight": []any{}, "urgent": []any{}, "waitingOnOthers": []any{}})
		return
	}
	tz, _ := strconv.Atoi(r.URL.Query().Get("tz"))
	loc := time.FixedZone("caller", tz*60)
	items, _, _, err := s.inboxLoad(r.Context(), false)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	now := time.Now()
	y := now.In(loc).AddDate(0, 0, -1)
	since := time.Date(y.Year(), y.Month(), y.Day(), 18, 0, 0, 0, loc)
	twoDays := now.Add(-48 * time.Hour)
	overnight, urgent, waiting := []*store.InboxItem{}, []*store.InboxItem{}, []*store.InboxItem{}
	for _, it := range items {
		if it.Status == store.InboxPending {
			if !it.SourceTime.Before(since) {
				overnight = append(overnight, it)
			}
			if it.Triage != nil && !it.Triage.Stale {
				if it.Triage.Urgency == "high" {
					urgent = append(urgent, it)
				}
			} else if it.Priority == "high" && it.Source != "gmail" {
				urgent = append(urgent, it)
			}
		}
		if it.Status == store.InboxDone && it.AwaitingSince != nil && it.AwaitingSince.Before(twoDays) {
			waiting = append(waiting, it)
		}
	}
	sort.SliceStable(overnight, func(i, j int) bool { return overnight[i].SourceTime.After(overnight[j].SourceTime) })
	sort.SliceStable(waiting, func(i, j int) bool { return waiting[i].AwaitingSince.Before(*waiting[j].AwaitingSince) })
	s.writeJSON(w, http.StatusOK, map[string]any{"available": true, "overnight": overnight, "urgent": urgent, "waitingOnOthers": waiting})
}

// GET /api/v1/inbox/by-task/{task}: the message a task came from, as the list shows it (404 when none).
func (s *Server) handleInboxItemByTask(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	task := r.PathValue("task")
	items, err := s.Store.InboxItems(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	for _, it := range items {
		if task != "" && it.TaskID == task {
			conns, _ := s.Store.InboxIntegrations(r.Context())
			s.inboxDecorate(r.Context(), []*store.InboxItem{it}, s.inboxMe(r.Context(), conns))
			s.writeJSON(w, http.StatusOK, it)
			return
		}
	}
	s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
}

// GET /api/v1/inbox/items/{id}: one item, as the list shows it.
func (s *Server) handleInboxItemGet(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	it, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	conns, _ := s.Store.InboxIntegrations(r.Context())
	s.inboxDecorate(r.Context(), []*store.InboxItem{it}, s.inboxMe(r.Context(), conns))
	s.writeJSON(w, http.StatusOK, it)
}
