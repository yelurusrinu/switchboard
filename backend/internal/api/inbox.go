package api

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Inbox routes (ROADMAP I1). Single-user only: every route answers
 * "unavailable" when the service is not running (a shared server).
 */

func (s *Server) inboxReady(w http.ResponseWriter, r *http.Request) bool {
	if s.Inbox == nil {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeUnsupportedCapability,
			"The Inbox is available in the desktop app, where the connected accounts are yours.", nil)
		return false
	}
	if s.Inbox.AdminOnly && !store.Can(userRole(userFrom(r.Context())), store.PermManageServer) {
		s.fail(w, r, http.StatusForbidden, sessions.CodeOperationRejected,
			"Only the instance owner can use this Manager's inbox.", nil)
		return false
	}
	// The hosted Manager's connections are the team's: connecting,
	// disconnecting or changing one is for whoever manages the instance.
	// Everyone signed in reads and answers the tickets.
	if s.Inbox.Shared && sharedAdminRoutes[r.Pattern] && !store.Can(userRole(userFrom(r.Context())), store.PermManageSettings) {
		s.fail(w, r, http.StatusForbidden, sessions.CodeOperationRejected,
			"Only an administrator can change the team's connectors.", nil)
		return false
	}
	return true
}

// sharedAdminRoutes change a shared connection (the hosted Manager).
var sharedAdminRoutes = map[string]bool{
	"POST /api/v1/inbox/sources/{source}/connect": true,
	"DELETE /api/v1/inbox/sources/{source}":       true,
	"DELETE /api/v1/inbox/sources/{source}/data":  true,
	"PUT /api/v1/inbox/sources/{source}/settings": true,
	"POST /api/v1/inbox/sources/{source}/mute":    true,
	"DELETE /api/v1/inbox/sources/{source}/mute":  true,
	"POST /api/v1/inbox/sources/{source}/pinned":  true,
	"POST /api/v1/inbox/credentials":              true,
	"PUT /api/v1/inbox/microsoft/orgs":            true,
	"GET /api/v1/inbox/setup/export":              true,
}

// validSource accepts a source kind ("gmail") or one connection of it
// ("gmail~2", a second account).
func validSource(src string) bool {
	kind, suffix := store.ConnKind(src), store.ConnSuffix(src)
	if suffix != "" {
		n, err := strconv.Atoi(suffix[1:])
		if err != nil || n < 2 || n > 20 {
			return false
		}
	}
	for _, s := range inbox.Sources {
		if s == kind {
			return true
		}
	}
	return false
}

// offered: a source this Manager can connect (the hosted one offers only
// shared sources such as Freshdesk).
func (s *Server) offered(src string) bool {
	return validSource(src) && s.Inbox.Offers(store.ConnKind(src))
}

type inboxSourceView struct {
	Source string `json:"source"`
	// Conn is this connection's id ("gmail", "gmail~2"): what the
	// connection's settings, sync, mute and disconnect are addressed to.
	Conn           string `json:"conn"`
	Connected      bool   `json:"connected"`
	HasCredentials bool   `json:"hasCredentials"`
	Syncing        bool   `json:"syncing"`
	store.InboxIntegration
}

// inboxLoad reads every kept item the way the list shows it: leave-out rules applied (unless all), and each
// item given its kind, whether it mentions or addresses you, its triage and its filing. hidden counts the waiting
// items the rules keep out, by tab. Shared by the whole list and the paged list so they cannot disagree.
func (s *Server) inboxLoad(ctx context.Context, all bool) (items []*store.InboxItem, hidden map[string]int, conns []store.InboxIntegration, err error) {
	items, err = s.Store.InboxItems(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	conns, _ = s.Store.InboxIntegrations(ctx)
	// Leave-out rules apply to what is already stored too, so a new rule
	// empties the list at once rather than on the next sync.
	rules := map[string][]inbox.Query{}
	for _, c := range conns {
		rules[c.Source] = inbox.LeaveOutRules(c.Settings.Muted)
	}
	ruleFor := func(it *store.InboxItem) []inbox.Query {
		if it.Conn != "" {
			return rules[it.Conn]
		}
		return rules[it.Source]
	}
	me := s.inboxMe(ctx, conns)
	// ?all=1 skips them: Connectors counts what each rule is hiding. Either
	// way, how many waiting items the rules hide (by tab), so an empty tab
	// can say why it is empty instead of looking broken.
	hidden = map[string]int{"mentions": 0, "other": 0, "you": 0, "foryou": 0}
	if !all {
		now := time.Now()
		kept := items[:0]
		for _, it := range items {
			if !inbox.LeftOut(ruleFor(it), *it, now) {
				kept = append(kept, it)
			} else if it.Status == store.InboxPending {
				// Each hidden message is counted under the one tab it would have been in (You first).
				if inbox.AddressedYou(*it, me) {
					hidden["you"]++
					hidden["foryou"]++
				} else if mentioned, _ := inbox.Categorize(*it, me); mentioned {
					hidden["mentions"]++
					hidden["foryou"]++
				} else {
					hidden["other"]++
				}
			}
		}
		items = kept
	}
	s.inboxDecorate(ctx, items, me)
	return items, hidden, conns, nil
}

// inboxDecorate gives items what the list shows beyond what is stored: kind, mentions you, addressed to you,
// the triage read and the filing.
func (s *Server) inboxDecorate(ctx context.Context, items []*store.InboxItem, me inbox.Me) {
	triage, _ := s.Store.InboxTriageAll(ctx)
	filed, _ := s.Store.InboxSpacesAll(ctx)
	matches, _ := s.Store.RoutineMatchesAll(ctx)
	names := map[string]string{}
	if len(matches) > 0 {
		rs, _ := s.Store.Routines(ctx)
		for _, r := range rs {
			names[r.ID] = r.Name
		}
	}
	for _, it := range items {
		if m, ok := matches[it.ID]; ok {
			if m.RoutineID == "" {
				it.Routine = &store.RoutineOutcome{None: true, Reason: m.Reason}
			} else if n, ok := names[m.RoutineID]; ok {
				it.Routine = &store.RoutineOutcome{ID: m.RoutineID, Name: n, Reason: m.Reason}
			}
		}
		it.Mentioned, it.Kind = inbox.Categorize(*it, me)
		it.Addressed = inbox.AddressedYou(*it, me)
		if len(me.Always) > 0 {
			it.AlwaysForYou = me.Always[inbox.SenderKey(*it)]
		}
		if t := triage[it.ID]; t != nil {
			t.Stale = t.Covers != it.ExternalID
			it.Triage = t
		}
		if f := filed[it.ID]; f != nil {
			it.Space = f
		}
	}
}

// inboxSources is one entry per connection (your Gmail, then support@), each kind in order; a kind with no
// connection yet gets one to connect.
func (s *Server) inboxSources(conns []store.InboxIntegration) []inboxSourceView {
	syncing := s.Inbox.Syncing()
	sources := []inboxSourceView{}
	for _, kind := range s.Inbox.Kinds() {
		any := false
		for _, c := range conns {
			if store.ConnKind(c.Source) != kind {
				continue
			}
			any = true
			sources = append(sources, inboxSourceView{
				Source: kind, Conn: c.Source, Connected: true, HasCredentials: s.Inbox.HasCredentials(kind),
				Syncing: syncing[c.Source], InboxIntegration: c,
			})
		}
		if !any {
			sources = append(sources, inboxSourceView{Source: kind, Conn: kind, HasCredentials: s.Inbox.HasCredentials(kind)})
		}
	}
	return sources
}

// whatsappReadOnly is said wherever someone tries to answer a WhatsApp chat from Dispatch.
const whatsappReadOnly = "WhatsApp is read only in Dispatch: answer it in WhatsApp. (Dispatch never sends from your number, so it cannot put it at risk.)"

// GET /api/v1/inbox: items plus the state of each source.
func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	if s.Inbox == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"available": false, "items": []any{}, "sources": []any{}})
		return
	}
	items, hidden, conns, err := s.inboxLoad(r.Context(), r.URL.Query().Get("all") == "1")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the inbox.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"items":     items,
		"sources":   s.inboxSources(conns),
		"durable":   s.Inbox.Secrets.Durable(),
		"hidden":    hidden,
		// shared: the hosted Manager (team sources only, everyone sees them).
		"shared": s.Inbox.Shared,
	})
}

// PATCH /api/v1/inbox/items/{id}: done, snooze, reopen, read.
func (s *Server) handlePatchInboxItem(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body store.InboxPatch
	if !s.decode(w, r, &body) {
		return
	}
	if body.Status != nil && *body.Status == store.InboxSnoozed {
		if body.SnoozeUntil == nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Snoozing needs a time to come back.", nil)
			return
		}
		if t, err := time.Parse(time.RFC3339, *body.SnoozeUntil); err != nil || !t.After(time.Now()) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Snooze until a time in the future.", nil)
			return
		}
	}
	item, err := s.Store.PatchInboxItem(r.Context(), r.PathValue("id"), body)
	if errors.Is(err, sql.ErrNoRows) {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), nil)
		return
	}
	if body.Status != nil {
		// Done, snoozed or reopened from the pet (its own window) or a phone: every open page is told, or the main window
		// keeps showing the message as waiting until its next scheduled read (30 seconds, and refocusing does not read).
		s.announceInboxChange("inbox_status")
		s.syncInboxTask(r.Context(), item, *body.Status)
		// Two-way (A4): archive or bring back at the source, if asked for.
		go func(it store.InboxItem, status string) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s.Inbox.MirrorStatus(ctx, &it, status)
		}(*item, *body.Status)
	}
	// Chats too (C9): reading it here moves your read mark in Slack or Teams.
	if body.Read != nil && *body.Read && (item.Source == "slack" || item.Source == "teams") {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.Inbox.ChatMarkRead(ctx, id); err != nil && !errors.Is(err, inbox.ErrNeedsReconnect) {
				s.Log.Warn("inbox: could not mark read in chat", "error", err)
			}
		}(item.ID)
	}
	if body.Read != nil && *body.Read && (item.Source == "outlook" || item.Source == "github") {
		go func(it store.InboxItem) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s.Inbox.MarkReadAtSource(ctx, &it)
		}(*item)
	}
	// Reading it here marks it read in Gmail too, best effort: the source
	// agreeing is nice, not required.
	if body.Read != nil && *body.Read && item.Source == "gmail" {
		base, _ := store.SplitItemID(item.ID)
		conn := inbox.ItemConn(item.ID, "gmail")
		go func(threadID string) {
			g := &inbox.Gmail{Token: func(ctx context.Context) (string, error) {
				return inbox.GoogleAccessToken(ctx, s.Inbox.Secrets, nil, conn)
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = g.MarkRead(ctx, threadID)
		}(strings.TrimPrefix(base, "gmail-thread-"))
	}
	s.writeJSON(w, http.StatusOK, item)
}

// POST /api/v1/inbox/sync: sync every source (or ?source=) now.
func (s *Server) handleInboxSync(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.URL.Query().Get("source")
	if src != "" && !validSource(src) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown source.", nil)
		return
	}
	go func() {
		if src == "" {
			s.Inbox.SyncAll(context.Background())
		} else {
			s.Inbox.SyncSource(context.Background(), src)
		}
	}()
	s.writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// POST /api/v1/inbox/sources/{source}/connect: returns the consent URL.
func (s *Server) handleInboxConnect(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	if !validSource(src) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown source.", nil)
		return
	}
	if !s.offered(src) {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeUnsupportedCapability, "Only team sources (Freshdesk) can be connected here; your own mail and chats are in the desktop app.", nil)
		return
	}
	// Outlook and Teams are one Microsoft 365 sign-in.
	kind, suffix := store.ConnKind(src), store.ConnSuffix(src)
	// WhatsApp: no sign-in here. It is read from WhatsApp Web in a window of the Mac app, which the person signs in to
	// themselves; connecting only records that this Mac reads it.
	if kind == "whatsapp" {
		if err := s.Inbox.WhatsAppConnect(r.Context()); err != nil {
			s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"connected": true, "account": "WhatsApp Web"})
		return
	}
	// Freshdesk: a helpdesk address and an agent's API key ({"domain","key"}).
	if kind == "freshdesk" {
		var b struct {
			Domain string `json:"domain"`
			Key    string `json:"key"`
		}
		if r.ContentLength > 0 {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&b)
		}
		conn := src
		if r.URL.Query().Get("another") == "1" {
			conn = s.Inbox.NextConn(r.Context(), kind)
		}
		account, err := s.Inbox.ConnectFreshdesk(r.Context(), conn, b.Domain, b.Key)
		if err != nil {
			s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"connected": true, "account": account})
		return
	}
	// GitHub: no OAuth app. The GitHub CLI's token on this Mac, or a
	// personal access token pasted once ({"token"}).
	if kind == "github" {
		var b struct {
			Token string `json:"token"`
		}
		if r.ContentLength > 0 {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&b)
		}
		conn := src
		if r.URL.Query().Get("another") == "1" {
			conn = s.Inbox.NextConn(r.Context(), kind)
		}
		login, err := s.Inbox.ConnectGitHub(r.Context(), conn, b.Token)
		if err != nil {
			s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"connected": true, "account": login})
		return
	}
	if kind == "outlook" || kind == "teams" {
		kind = "microsoft"
	}
	conn := kind + suffix
	// "Add another account": a new connection id; the account picker opens.
	if r.URL.Query().Get("another") == "1" {
		conn = s.Inbox.NextConn(r.Context(), kind)
	}
	// A Microsoft account in another organisation brings that tenant's own
	// app registration: kept for this connection only.
	var app struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		Tenant       string `json:"tenant"`
		// Org: sign in to a known organisation ("onemoney.in") with its kept app.
		Org string `json:"org"`
	}
	if r.ContentLength > 0 {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&app)
	}
	if org := strings.TrimSpace(app.Org); org != "" && kind == "microsoft" {
		c, ok := inbox.CredentialsForOrg(s.Inbox.Secrets, org)
		if !ok {
			s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
				"This organisation's app secret is not on this Mac yet: add it once in Preferences → Connectors → Microsoft 365.", nil)
			return
		}
		shared, _ := inbox.LoadCredentials(s.Inbox.Secrets, "microsoft")
		if c.ClientID != shared.ClientID {
			// Its own app: kept for this connection (a new one if needed).
			if conn == kind {
				conn = s.Inbox.NextConn(r.Context(), kind)
				if conn == kind {
					conn = kind + "~2"
				}
			}
			app.ClientID, app.ClientSecret, app.Tenant = c.ClientID, c.ClientSecret, c.Tenant
		}
	}
	if app.ClientID != "" || app.ClientSecret != "" || app.Tenant != "" {
		if kind != "microsoft" {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Your own app is only for Microsoft accounts.", nil)
			return
		}
		id, secret, tenant := strings.TrimSpace(app.ClientID), strings.TrimSpace(app.ClientSecret), strings.TrimSpace(app.Tenant)
		if !guidLike(id) || secret == "" || len(secret) > 200 || (tenant != "" && !guidLike(tenant) && !strings.Contains(tenant, ".")) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
				"Needs the app's Application (client) ID, a client secret value, and the Directory (tenant) ID (or domain, e.g. onemoney.in).", nil)
			return
		}
		if conn == kind {
			// Never overwrite the shared app: a custom app is always its own connection.
			conn = s.Inbox.NextConn(r.Context(), kind)
			if conn == kind {
				conn = kind + "~2"
			}
		}
		if err := inbox.SaveCredentials(s.Inbox.Secrets, conn, inbox.Credentials{ClientID: id, ClientSecret: secret, Tenant: tenant}); err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not save to the keychain.", err)
			return
		}
	}
	consent, err := s.Inbox.OAuth.Start(kind, conn)
	if errors.Is(err, inbox.ErrNoCredentials) {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
			"Set up the sign-in app first: Preferences → Connectors → Set up (a teammate's setup file, or the app's id and secret).", err)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"url": consent})
}

// DELETE /api/v1/inbox/sources/{source}: forget tokens and items.
func (s *Server) handleInboxDisconnect(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	if !validSource(src) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown source.", nil)
		return
	}
	if err := s.Inbox.Disconnect(r.Context(), src); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not disconnect.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"disconnected": true})
}

/**
 * POST /api/v1/inbox/credentials: set up the OAuth apps.
 *
 * `{"import":"focus"}` copies them from equal-focus's .env (same apps, same
 * registered redirect); `{"provider":"google","clientId":..,"clientSecret":..}`
 * sets one by hand. Nothing secret is ever returned.
 */
func (s *Server) handleInboxCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Import       string `json:"import"`
		FocusDir     string `json:"focusDir"`
		Provider     string `json:"provider"`
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		Tenant       string `json:"tenant"`
		// Setup: a Dispatch setup file (from another Mac's Export).
		Setup *inbox.SetupBundle `json:"setup"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if body.Setup != nil {
		done, err := inbox.ImportSetup(s.Inbox.Secrets, *body.Setup)
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"imported": done, "from": "setup file"})
		return
	}
	if body.Import == "focus" {
		dir := body.FocusDir
		if dir == "" {
			dir = inbox.DefaultFocusDir()
		}
		done, err := s.Inbox.ImportFocusCredentials(dir)
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError,
				fmt.Sprintf("Could not read equal-focus's settings at %s.", dir), err)
			return
		}
		if len(done) == 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "equal-focus has no Google, Slack or Microsoft app configured.", nil)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"imported": done, "from": dir})
		return
	}
	if (body.Provider != "google" && body.Provider != "slack" && body.Provider != "microsoft") || strings.TrimSpace(body.ClientID) == "" || strings.TrimSpace(body.ClientSecret) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A provider (google, slack or microsoft), client id and client secret are required.", nil)
		return
	}
	if err := inbox.SaveCredentials(s.Inbox.Secrets, body.Provider, inbox.Credentials{ClientID: strings.TrimSpace(body.ClientID), ClientSecret: strings.TrimSpace(body.ClientSecret), Tenant: strings.TrimSpace(body.Tenant)}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not save to the keychain.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": body.Provider})
}

/**
 * GET /api/v1/inbox/setup: which sign-in apps this Mac has (google, slack,
 * microsoft), whether an equal-focus checkout is here to copy them from,
 * and where Connect sends the browser back (to register in each app).
 */
func (s *Server) handleInboxSetup(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"apps":      inbox.AppStatus(s.Inbox.Secrets),
		"focus":     inbox.FocusAvailable(inbox.DefaultFocusDir()),
		"redirects": s.Inbox.OAuth.CallbackURLs(),
	})
}

// GET /api/v1/inbox/setup/export: this Mac's sign-in apps as a setup file,
// for a teammate's new install. It holds secrets, so it is a download the
// user saves and shares privately; never logged.
func (s *Server) handleInboxSetupExport(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	b, err := inbox.ExportSetup(s.Inbox.Secrets)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, err.Error(), nil)
		return
	}
	raw, _ := json.MarshalIndent(b, "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="dispatch-setup.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

/**
 * POST /api/v1/inbox/items/{id}/task: make it a task.
 *
 * Tasks hang off a session; an inbox item has none until an agent works on
 * it, so the task is filed under the item itself (`inbox:<id>`) and shows in
 * the Tasks area under "Inbox". If the item already has a session, the task
 * goes there instead.
 */
func (s *Server) handleInboxToTask(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	item, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if item.TaskID != "" {
		if t, err := s.Store.Task(r.Context(), item.TaskID); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{"task": t, "item": item})
			return
		}
	}
	var body struct {
		Title string `json:"title"`
	}
	// The body is optional: an empty one means "use the default title".
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body)
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = inboxTaskTitle(item)
	}
	sessionID := "inbox:" + item.ID
	if item.SessionID != "" {
		sessionID = item.SessionID
	}
	detail := fmt.Sprintf("From %s (%s)\n%s", orText(item.Sender, item.Source), item.ExternalURL, item.Summary)
	task, err := s.Store.AddTask(r.Context(), sessionID, "Inbox", title, detail, userID(userFrom(r.Context())))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not add the task.", err)
		return
	}
	updated, _ := s.Store.PatchInboxItem(r.Context(), item.ID, store.InboxPatch{TaskID: &task.ID})
	s.writeJSON(w, http.StatusCreated, map[string]any{"task": task, "item": updated})
}

// POST /api/v1/inbox/items/{id}/session: link a session started from it.
func (s *Server) handleInboxLinkSession(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
	}
	if !s.decode(w, r, &body) || strings.TrimSpace(body.SessionID) == "" {
		if body.SessionID == "" {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A session id is required.", nil)
		}
		return
	}
	sid := strings.TrimSpace(body.SessionID)
	item, err := s.Store.PatchInboxItem(r.Context(), r.PathValue("id"), store.InboxPatch{SessionID: &sid})
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	s.writeJSON(w, http.StatusOK, item)
}

func inboxTaskTitle(item *store.InboxItem) string {
	verb := "Reply to"
	if item.Source == "slack" {
		verb = "Answer"
	}
	who := orText(item.Sender, "")
	if item.Source == "gmail" || item.Source == "outlook" {
		return fmt.Sprintf("%s %s: %s", verb, orText(who, "email"), item.Title)
	}
	return fmt.Sprintf("%s %s in %s", verb, orText(who, "message"), orText(item.Channel, "Slack"))
}

func orText(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// PUT /api/v1/inbox/sources/{source}/settings: what to sync; a sync follows.
func (s *Server) handleInboxSettings(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	if !validSource(src) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown source.", nil)
		return
	}
	var body store.InboxSettings
	if !s.decode(w, r, &body) {
		return
	}
	if body.WindowDays < 0 || body.WindowDays > 30 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Look back between 1 and 30 days.", nil)
		return
	}
	if len(body.Labels) > 25 || len(body.Channels) > 50 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Choose at most 25 labels and 50 channels.", nil)
		return
	}
	if len(body.Pinned) > 20 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pin at most 20 folders.", nil)
		return
	}
	if err := s.Store.PutInboxSettings(r.Context(), src, body); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Connect this source first.", nil)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return
	}
	go s.Inbox.SyncSource(context.Background(), src)
	s.writeJSON(w, http.StatusOK, body)
}

// POST /api/v1/inbox/sources/{source}/pinned {"id","name","pin"}: pin a
// label or folder next to Inbox (or unpin it). No sync: pinned folders are
// read live when opened.
func (s *Server) handleInboxPin(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	if !validSource(src) || (store.ConnKind(src) != "gmail" && store.ConnKind(src) != "outlook") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pin folders of a Gmail or Outlook account.", nil)
		return
	}
	var body struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Pin  bool   `json:"pin"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" || len(id) > 300 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which folder.", nil)
		return
	}
	st := s.Store.InboxSettingsFor(r.Context(), src)
	kept := st.Pinned[:0:0]
	for _, p := range st.Pinned {
		if p != id {
			kept = append(kept, p)
		}
	}
	if body.Pin {
		if len(kept) >= 20 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pin at most 20 folders.", nil)
			return
		}
		kept = append(kept, id)
		if name := strings.TrimSpace(body.Name); name != "" {
			if st.Names == nil {
				st.Names = map[string]string{}
			}
			st.Names[id] = name
		}
	}
	st.Pinned = kept
	if err := s.Store.PutInboxSettings(r.Context(), src, st); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Connect this source first.", nil)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, st)
}

// GET /api/v1/inbox/sources/{src}/counts?ids=a,b: starred folders' totals
// and unread counts, for the left bar. Kept 2 minutes per account, so the
// rail asking every minute costs Gmail a call per label every 2 minutes.
func (s *Server) handleInboxFolderCounts(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	conn := r.PathValue("src")
	if !s.kindAllowed(w, r, "gmail", "outlook") {
		return
	}
	var ids []string
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" && len(ids) < 20 {
			ids = append(ids, id)
		}
	}
	key := conn + "|" + strings.Join(ids, ",")
	if v, ok := folderCountCache.Load(key); ok {
		if c := v.(cachedCounts); time.Since(c.at) < 2*time.Minute {
			s.writeJSON(w, http.StatusOK, map[string]any{"counts": c.counts})
			return
		}
	}
	counts, err := s.Inbox.FolderCounts(r.Context(), conn, ids)
	if err != nil && len(counts) == 0 {
		// Gmail asked to wait, or the account is not readable: the rail
		// just shows no number.
		s.writeJSON(w, http.StatusOK, map[string]any{"counts": map[string]any{}})
		return
	}
	folderCountCache.Store(key, cachedCounts{at: time.Now(), counts: counts})
	s.writeJSON(w, http.StatusOK, map[string]any{"counts": counts})
}

type cachedCounts struct {
	at     time.Time
	counts map[string]inbox.FolderCount
}

var folderCountCache sync.Map

// GET /api/v1/inbox/sources/{source}/options: Gmail labels or Slack channels to choose from.
func (s *Server) handleInboxOptions(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var (
		out any
		err error
	)
	conn := r.PathValue("source")
	switch store.ConnKind(conn) {
	case "gmail":
		out, err = s.Inbox.GmailLabels(r.Context(), conn)
	case "slack":
		out, err = s.Inbox.SlackChannels(r.Context(), conn)
	case "whatsapp":
		out, err = s.Inbox.WhatsAppChats(r.Context())
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown source.", nil)
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read the list from the source: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// POST /api/v1/inbox/done: mark several items done (a folder's "mark all done").
func (s *Server) handleInboxBulkDone(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > 500 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Between 1 and 500 items.", nil)
		return
	}
	n, err := s.Store.DoneInboxItems(r.Context(), body.IDs)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not update.", err)
		return
	}
	for _, id := range body.IDs {
		if it, err := s.Store.InboxItem(r.Context(), id); err == nil {
			s.syncInboxTask(r.Context(), it, store.InboxDone)
			go func(it store.InboxItem) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				s.Inbox.MirrorStatus(ctx, &it, store.InboxDone)
			}(*it)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"done": n})
}

// POST /api/v1/inbox/sources/{source}/mute: hide a sender or channel from now on.
// DELETE /api/v1/inbox/sources/{source}/mute {"match"}: take a leave-out rule
// back off (undoing a mute), and sync so its items return.
func (s *Server) handleInboxUnmute(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	var body struct {
		Match string `json:"match"`
	}
	if !validSource(src) || !s.decode(w, r, &body) {
		return
	}
	match := strings.TrimSpace(body.Match)
	st := s.Store.InboxSettingsFor(r.Context(), src)
	kept := st.Muted[:0]
	removed := false
	for _, m := range st.Muted {
		if strings.EqualFold(m, match) {
			removed = true
			continue
		}
		kept = append(kept, m)
	}
	if removed {
		st.Muted = kept
		if err := s.Store.PutInboxSettings(r.Context(), src, st); err != nil {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Connect this source first.", err)
			return
		}
		go s.Inbox.SyncSource(context.Background(), src)
	}
	s.writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleInboxMute(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	src := r.PathValue("source")
	var body struct {
		Match string `json:"match"`
	}
	if !validSource(src) || !s.decode(w, r, &body) {
		return
	}
	match := strings.TrimSpace(body.Match)
	if len(match) < 2 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say who or what to mute.", nil)
		return
	}
	st := s.Store.InboxSettingsFor(r.Context(), src)
	for _, m := range st.Muted {
		if strings.EqualFold(m, match) {
			s.writeJSON(w, http.StatusOK, st)
			return
		}
	}
	st.Muted = append(st.Muted, match)
	if err := s.Store.PutInboxSettings(r.Context(), src, st); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "Connect this source first.", err)
		return
	}
	go s.Inbox.SyncSource(context.Background(), src)
	s.writeJSON(w, http.StatusOK, st)
}

// POST /api/v1/inbox/items/{id}/reply {"text"}: answer a Slack item from here.
func (s *Server) handleInboxReply(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
		To []string `json:"to"`
		Cc []string `json:"cc"`
		// Mentions: the Teams chat members picked with @ (C5), to notify.
		Mentions []inbox.TeamsMember `json:"mentions"`
		// Undo: hold an email for the undo window (the composer asks for it;
		// the assistant and tools, already approved, do not).
		Undo bool `json:"undo"`
		// Note: Freshdesk only, a private note agents see instead of a reply.
		Note bool `json:"note"`
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	text := strings.TrimSpace(body.Text)
	// Files alone are a message too (a screenshot pasted into Slack, an
	// attachment on an email reply); only nothing at all is refused.
	if (text == "" && len(body.Files) == 0 && len(body.Thread) == 0) || len(text) > 40000 || len(body.HTML) > 400000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Write a message, or attach a file, to send.", nil)
		return
	}
	if len(body.To)+len(body.Cc) > 50 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many recipients.", nil)
		return
	}
	id := r.PathValue("id")
	// WhatsApp is read only: it is read from a page nobody drives, so there is no way to answer from here.
	if strings.HasPrefix(id, "whatsapp-") {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, whatsappReadOnly, nil)
		return
	}
	// Freshdesk: a public reply to the customer, or a private note.
	if strings.HasPrefix(id, "freshdesk-") {
		if len(body.Files) > 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Files cannot be attached to a Freshdesk reply from here yet.", nil)
			return
		}
		if body.Undo {
			e := s.queueSend("Reply", func(ctx context.Context) error { return s.Inbox.FreshdeskReply(ctx, id, text, body.Note) })
			s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
			return
		}
		if err := s.Inbox.FreshdeskReply(r.Context(), id, text, body.Note); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "note": body.Note})
		return
	}
	// Gmail threads get a threaded reply-all (or to the list the person
	// edited); Slack a message in the DM or thread.
	if strings.HasPrefix(id, "github-") {
		if len(body.Files) > 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Files cannot be attached to a GitHub comment from here.", nil)
			return
		}
		if body.Undo {
			e := s.queueSend("Reply", func(ctx context.Context) error { return s.Inbox.GitHubReply(ctx, id, text) })
			s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
			return
		}
		if err := s.Inbox.GitHubReply(r.Context(), id, text); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
		return
	}
	if strings.HasPrefix(id, "outlook-") {
		mb, err := body.body()
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
			return
		}
		mb.Text = text
		if len(body.Thread) > 0 {
			// Outlook's reply carries no earlier files; it needs them attached again.
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Attaching the thread's files is for Gmail for now; forward the conversation instead.", nil)
			return
		}
		if body.Undo {
			rc := inbox.ReplyRecipients{To: body.To, Cc: body.Cc}
			e := s.queueSend("Reply", func(ctx context.Context) error { return s.Inbox.OutlookSend(ctx, id, "reply", mb, rc) })
			s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
			return
		}
		if err := s.Inbox.OutlookSend(r.Context(), id, "reply", mb, inbox.ReplyRecipients{To: body.To, Cc: body.Cc}); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": body.To, "cc": body.Cc})
		return
	}
	if strings.HasPrefix(id, "teams-") {
		if len(body.Files) > 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Sending files to Teams from here is not available yet.", nil)
			return
		}
		if body.Undo {
			e := s.queueSend("Reply", func(ctx context.Context) error { return s.Inbox.TeamsSendRich(ctx, id, text, body.Mentions) })
			s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
			return
		}
		if err := s.Inbox.TeamsSendRich(r.Context(), id, text, body.Mentions); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
		return
	}
	if strings.HasPrefix(id, "gmail-thread-") {
		var override []inbox.ReplyRecipients
		if body.To != nil || body.Cc != nil {
			override = append(override, inbox.ReplyRecipients{To: body.To, Cc: body.Cc})
		}
		mb, err := body.body()
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
			return
		}
		mb.Text = text
		owner := petOwner(userFrom(r.Context()))
		if body.Undo {
			e := s.queueSend("Reply", func(ctx context.Context) error {
				plan, err := s.Inbox.GmailReply(ctx, id, mb, override...)
				// Learned only once it has really gone out (not when it was queued: it can be undone).
				if err == nil {
					s.learnGreeting(ctx, owner, append(append([]string{}, plan.To...), plan.Cc...), text, time.Now())
				}
				return err
			})
			s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
			return
		}
		plan, err := s.Inbox.GmailReply(r.Context(), id, mb, override...)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.learnGreeting(r.Context(), owner, append(append([]string{}, plan.To...), plan.Cc...), text, time.Now())
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": plan.To, "cc": plan.Cc})
		return
	}
	var ups []inbox.SlackUpload
	for _, f := range body.Files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, f.Name+" could not be read.", err)
			return
		}
		ups = append(ups, inbox.SlackUpload{Name: f.Name, Mimetype: f.Mimetype, Data: data})
	}
	if body.Undo {
		e := s.queueSend("Reply", func(ctx context.Context) error { return s.Inbox.SlackReply(ctx, id, text, ups...) })
		s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
		return
	}
	if err := s.Inbox.SlackReply(r.Context(), id, text, ups...); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// POST /api/v1/inbox/items/{id}/react {"emoji"}: react to a Slack item.
func (s *Server) handleInboxReact(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Emoji string `json:"emoji"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	emoji := strings.Trim(strings.TrimSpace(body.Emoji), ":")
	if emoji == "" || len(emoji) > 64 || strings.ContainsAny(emoji, " /\\") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick an emoji.", nil)
		return
	}
	react := s.Inbox.SlackReact
	if strings.HasPrefix(r.PathValue("id"), "teams-") {
		react = s.Inbox.TeamsReact
	}
	if err := react(r.Context(), r.PathValue("id"), emoji); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"reacted": true})
}

// GET /api/v1/inbox/items/{id}/full: the whole Gmail thread, HTML included.
// GET /api/v1/inbox/items/{id}/trail: the earlier emails a reply on this item would carry, newest first, so the person
// sees under the editor what the people on the thread will see under their text. `supported` is false where the mail
// system adds the conversation itself (Outlook) or there is no thread (chat).
func (s *Server) handleInboxTrail(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	t, supported, err := s.Inbox.MailTrail(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"supported": supported, "messages": t.Messages, "cut": t.Cut})
}

func (s *Server) handleInboxFull(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	id := r.PathValue("id")
	// Outlook: the conversation with each message's HTML, as for Gmail.
	if strings.HasPrefix(id, "outlook-") {
		msgs, err := s.Inbox.OutlookConversation(r.Context(), id)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read the message from Outlook: "+err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
		return
	}
	// Freshdesk: the ticket's description, replies and notes.
	if strings.HasPrefix(id, "freshdesk-") {
		msgs, err := s.Inbox.FreshdeskConversation(r.Context(), id)
		if err != nil || len(msgs) == 0 {
			s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"slack": msgs})
		return
	}
	// GitHub: the issue or pull request with its comments and reviews.
	if strings.HasPrefix(id, "github-") {
		msgs, err := s.Inbox.GitHubConversation(r.Context(), id)
		if err != nil || len(msgs) == 0 {
			s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"slack": msgs})
		return
	}
	// Teams: the chat's recent history, live, in the chat reader's shape.
	// If Graph refuses (meeting chats can need admin consent), the reader
	// falls back to what the sync stored.
	if strings.HasPrefix(id, "teams-") {
		msgs, err := s.Inbox.TeamsConversation(r.Context(), id)
		if err != nil || len(msgs) == 0 {
			s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"slack": msgs})
		return
	}
	if strings.HasPrefix(id, "slack-") {
		msgs, err := s.Inbox.SlackConversation(r.Context(), id)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read the conversation from Slack: "+err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"slack": msgs})
		return
	}
	// ?fresh=1 (the message's Refresh button): read it from Gmail now, not from the copy kept from earlier.
	read := s.Inbox.GmailThread
	if r.URL.Query().Get("fresh") == "1" {
		read = s.Inbox.GmailThreadFresh
	}
	msgs, err := read(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read the message from Gmail: "+err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// GET /api/v1/inbox/slack-file?url=: a private Slack image, fetched with your token.
func (s *Server) handleInboxSlackFile(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	res, err := s.Inbox.SlackFile(r.Context(), r.URL.Query().Get("url"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	defer res.Body.Close()
	ct := res.Header.Get("Content-Type")
	// Slack answers a token without files:read with its sign-in page (HTML),
	// not an error; say so instead of drawing a broken image.
	if res.StatusCode != http.StatusOK || strings.HasPrefix(ct, "text/html") {
		s.fail(w, r, http.StatusForbidden, sessions.CodeOperationRejected, "Slack would not share this file: reconnect Slack in Preferences → Connectors to allow files.", nil)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, io.LimitReader(res.Body, 50<<20))
}

// GET /api/v1/inbox/gmail-attachment?message=&id=&name=&type=[&download=1]
func (s *Server) handleInboxGmailAttachment(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	q := r.URL.Query()
	// An Outlook file comes from Microsoft with the same safe handling as a Gmail one (below): which
	// mail account it is for is told by `conn` ("outlook", "outlook~2").
	var data []byte
	var err error
	from := "Gmail"
	if strings.HasPrefix(q.Get("conn"), "outlook") {
		from = "Outlook"
		data, err = s.Inbox.OutlookAttachment(r.Context(), q.Get("message"), q.Get("id"), q.Get("conn"))
	} else {
		data, err = s.Inbox.GmailAttachment(r.Context(), q.Get("message"), q.Get("id"))
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not download the attachment from "+from+": "+err.Error(), err)
		return
	}
	ct := q.Get("type")
	// Only images and PDFs are shown inline; anything else downloads, so an
	// HTML attachment can never run as a page of this app.
	inline := strings.HasPrefix(ct, "image/") || ct == "application/pdf"
	if !inline || ct == "image/svg+xml" {
		ct = "application/octet-stream"
		inline = false
	}
	name := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(q.Get("name"))
	disp := "inline"
	if !inline || q.Get("download") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, name))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// inboxMe is who "you" are for the Mentions split: the Gmail address, and
// the name on it and on the Manager account.
func (s *Server) inboxMe(ctx context.Context, conns []store.InboxIntegration) inbox.Me {
	var me inbox.Me
	me.ByConn = map[string]string{}
	// Each mail account is you for the mail that came to it (your Gmail, your
	// Outlook). The first Gmail is the default, for names and for items
	// without a connection.
	for _, c := range conns {
		addr := c.Account
		if addr == "" {
			addr = c.Config["email"]
		}
		kind, _, _ := strings.Cut(c.Source, "~")
		if kind == "gmail" || kind == "outlook" {
			if strings.Contains(addr, "@") {
				me.ByConn[c.Source] = addr
			}
			if kind == "gmail" && me.Email == "" {
				me.Email = addr
			}
		}
	}
	if at := strings.Index(me.Email, "@"); at > 0 {
		local := me.Email[:at]
		for _, p := range strings.FieldsFunc(local, func(r rune) bool { return r == '.' || r == '_' || r == '-' }) {
			if len(p) >= 3 {
				me.Names = append(me.Names, p)
			}
		}
	}
	if u := userFrom(ctx); u != nil && u.Name != "" {
		me.Names = append(me.Names, strings.Fields(u.Name)...)
	}
	if keys := s.alwaysSenders(ctx); len(keys) > 0 {
		me.Always = make(map[string]bool, len(keys))
		for _, k := range keys {
			me.Always[k] = true
		}
	}
	return me
}

// alwaysSendersKey holds the senders chosen to always show under For you (inbox.SenderKey), a JSON list.
const alwaysSendersKey = "inbox.alwaysSenders"

func (s *Server) alwaysSenders(ctx context.Context) []string {
	raw, ok, err := s.Store.Preference(ctx, alwaysSendersKey)
	if err != nil || !ok {
		return nil
	}
	var keys []string
	if json.Unmarshal([]byte(raw), &keys) != nil {
		return nil
	}
	return keys
}

// POST /api/v1/inbox/items/{id}/always-for-you {"on": true|false}: always show this item's sender under For you (or
// stop). Nothing is hidden or moved anywhere else: their mail simply counts as yours. Returns who, and the full list.
// It is audited like any change (the route is not on the quiet list).
func (s *Server) handleInboxAlwaysForYou(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		On bool `json:"on"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	item, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	key := inbox.SenderKey(*item)
	if key == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "There is no sender to follow on this one.", nil)
		return
	}
	keys := []string{}
	for _, k := range s.alwaysSenders(r.Context()) {
		if k != key {
			keys = append(keys, k)
		}
	}
	if body.On {
		keys = append(keys, key)
	}
	raw, _ := json.Marshal(keys)
	if err := s.Store.SetPreference(r.Context(), alwaysSendersKey, string(raw)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sender": key, "on": body.On, "senders": keys})
}

/**
 * POST /api/v1/inbox/activity: record what the person just did with an item.
 * The item's sender, folder and kind are filled in here from the stored item,
 * so the client sends only what it knows (action, how, which session).
 */
func (s *Server) handleInboxActivity(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body store.InboxActivity
	if !s.decode(w, r, &body) {
		return
	}
	if !store.InboxActions[body.Action] {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown action.", nil)
		return
	}
	if item, err := s.Store.InboxItem(r.Context(), body.ItemID); err == nil {
		body.Source = item.Source
		body.Folder = item.Folder
		body.Subject = item.Title
		body.Sender = item.Sender
		if addr := headerLineValue(item.FullContent, "From: "); addr != "" {
			body.Sender = addr
		}
		conns, _ := s.Store.InboxIntegrations(r.Context())
		_, body.Category = inbox.Categorize(*item, s.inboxMe(r.Context(), conns))
		if body.SessionID == "" {
			body.SessionID = item.SessionID
		}
	} else if body.Action != "why" {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	body.ID, body.CreatedAt = 0, time.Time{}
	if err := s.Store.AddInboxActivity(r.Context(), body); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not record that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"recorded": true})
}

// GET /api/v1/inbox/activity?days=30: recent actions, newest first.
func (s *Server) handleInboxActivityList(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	list, err := s.Store.InboxActivitySince(r.Context(), time.Now().AddDate(0, 0, -days), 2000)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read activity.", err)
		return
	}
	if list == nil {
		list = []store.InboxActivity{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func headerLineValue(content, prefix string) string {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(line[len(prefix):])
		}
	}
	return ""
}

/**
 * POST /api/v1/inbox/items/{id}/compose {"mode": "summary"|"reply"|"forward", "hint"}
 *
 * A one-shot model call, apart from the assistant's conversation: a summary
 * of the thread, or a reply / forward note in the person's voice. Nothing is
 * sent; the text comes back for the person to edit. The assistant's memory
 * (people, clients, how they write) is available to it.
 */
func (s *Server) handleInboxCompose(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Mode string `json:"mode"`
		Hint string `json:"hint"`
		To   string `json:"to"`
		// Current is the message as the person has it now (without their
		// signature), and Selection the part of it they selected. With Current
		// the writer rewrites it the way the person would answer, reading the
		// thread; with Selection as well it rewrites only that passage.
		Current   string `json:"current"`
		Selection string `json:"selection"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	item, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if !s.aiAllowed(r.Context(), item) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, noAIMessage, nil)
		return
	}
	var task string
	switch body.Mode {
	case "summary":
		task = summaryTask
	case "reply":
		task = "Write the user's reply to the latest message. Their voice: brief, clear, polite, no filler. Plain text, with a greeting and a sign-off using their first name, unless their writing rules or notes below say how they open, close or how long they write. Only the reply, nothing else."
	case "forward":
		task = "Write a short note for the user to put above this conversation when forwarding it" + ifThen(body.To != "", " to "+body.To) + ": who it is from, what is needed, and what they are asking the recipient to do. Plain text, 2 to 4 sentences, their voice. Only the note."
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "mode is summary, reply or forward.", nil)
		return
	}
	if body.Mode != "summary" {
		task += rewriteTask(body.Current, body.Selection)
		task += s.styleForPrompt(r.Context(), item.Source)
		// What the pet has learned about this person and how they write, so the
		// draft sounds like them (notes, never orders: see petmemory.go).
		task += s.petNotesFor(r)
	}
	if h := strings.TrimSpace(body.Hint); h != "" {
		task += "\nThe user's instructions: " + truncateString(h, 1000)
	}
	// The greeting this person gets from the user, when they have a settled habit (greetings.go): told
	// to the model, and set in the text afterwards, because the model alone kept getting it wrong.
	greeting := ""
	if body.Mode == "reply" && strings.HasPrefix(item.ID, "gmail-thread-") && s.Inbox != nil {
		if plan, perr := s.Inbox.GmailReplyPlan(r.Context(), item.ID); perr == nil {
			if g, ok := s.greetingFor(r.Context(), petOwner(userFrom(r.Context())), recipientOf(append(append([]string{}, plan.To...), plan.Cc...))); ok {
				greeting = g
				task += greetingNote(g)
			}
		}
	}
	me := s.inboxMe(r.Context(), nil)
	if u := userFrom(r.Context()); u != nil {
		task += "\nThe user is " + u.Name + "."
	}
	_ = me
	prompt := "You help the user with their email and Slack. You have no tools except memory; use what you remember about the people and how the user writes, if it helps.\n\n" +
		task + "\n\nSubject: " + item.Title + "\nFrom: " + item.Sender + "\n\n--- Conversation (oldest first) ---\n" + truncateString(inbox.WithoutQuotedHistory(item.FullContent), 24000) + "\n--- End ---\n\nWrite it now:"
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	started := time.Now()
	// A fresh session each time, in the assistant's folder (for its memory),
	// so drafting does not wait on or clutter the assistant's conversation.
	run, err := runAssistant(ctx, "", prompt)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not write that: "+err.Error(), err)
		return
	}
	text := strings.TrimSpace(run.Text)
	text = strings.TrimPrefix(strings.TrimSuffix(text, "```"), "```")
	text = applyGreeting(strings.TrimSpace(text), greeting)
	s.writeJSON(w, http.StatusOK, map[string]any{"text": text, "model": run.Model, "tookMs": time.Since(started).Milliseconds(), "greeting": greeting})
}

func ifThen(c bool, s string) string {
	if c {
		return s
	}
	return ""
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Never split a character (a broken one makes the text invalid UTF-8).
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// POST /api/v1/inbox/items/{id}/forward {"to": ["a@b.com"], "text": "note"}: forward an email thread.
func (s *Server) handleInboxForward(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
		To   []string `json:"to"`
		Undo bool     `json:"undo"`
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	if len(body.To) == 0 || len(body.To) > 20 || len(body.Text) > 40000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say who to forward it to.", nil)
		return
	}
	mb, err := body.body()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	if body.Undo {
		id, to := r.PathValue("id"), body.To
		e := s.queueSend("Forward to "+strings.Join(to, ", "), func(ctx context.Context) error {
			if strings.HasPrefix(id, "outlook-") {
				return s.Inbox.OutlookSend(ctx, id, "forward", mb, inbox.ReplyRecipients{To: to})
			}
			return s.Inbox.GmailForward(ctx, id, to, mb)
		})
		s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
		return
	}
	if id := r.PathValue("id"); strings.HasPrefix(id, "outlook-") {
		if err := s.Inbox.OutlookSend(r.Context(), id, "forward", mb, inbox.ReplyRecipients{To: body.To}); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": body.To})
		return
	}
	if err := s.Inbox.GmailForward(r.Context(), r.PathValue("id"), body.To, mb); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": body.To})
}

/**
 * POST /api/v1/inbox/why {"itemId", "action", "answer"}: the person's answer
 * to the pet's "why did you do that?". Kept with the activity, and saved as a
 * global jcode memory (in their words, with the sender and kind) so the
 * assistant and their agents can act on it: "Mail from hdfc.bank.in about PAN
 * failures goes to the Issue Debug session".
 */
func (s *Server) handleInboxWhy(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		ItemID string `json:"itemId"`
		Action string `json:"action"`
		Answer string `json:"answer"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	answer := strings.TrimSpace(body.Answer)
	if len(answer) < 2 || len(answer) > 2000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say a few words.", nil)
		return
	}
	item, err := s.Store.InboxItem(r.Context(), body.ItemID)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	conns, _ := s.Store.InboxIntegrations(r.Context())
	_, kind := inbox.Categorize(*item, s.inboxMe(r.Context(), conns))
	from := headerLineValue(item.FullContent, "From: ")
	if from == "" {
		from = item.Sender
	}
	_ = s.Store.AddInboxActivity(r.Context(), store.InboxActivity{
		ItemID: item.ID, Source: item.Source, Action: "why", Sender: from, Folder: item.Folder, Category: kind,
		Subject: item.Title, SessionID: item.SessionID, Note: body.Action + ": " + answer,
	})
	what := map[string]string{"done": "marked it done", "handover": "handed it to an agent", "snooze": "snoozed it", "mute": "muted it", "task": "made it a task", "reply": "replied"}[body.Action]
	if what == "" {
		what = body.Action
	}
	domain := store.DomainOf(from)
	memo := fmt.Sprintf("Inbox habit: for %s mail from %s (e.g. %q) the user %s, because: %s", orText(kind, "this kind of"), orText(domain, from), truncateString(item.Title, 80), what, answer)
	id, err := importMemory(r.Context(), s.jcodeBinary(), "global", "", memo)
	if err != nil {
		// Still recorded in the activity; the memory is a bonus.
		s.Log.Warn("inbox why: memory not saved", "error", err)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "memory": id})
}

// GET /api/v1/inbox/slack/people: people and channels to @mention / #link in a reply.
func (s *Server) handleSlackDirectory(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	people, err := s.Inbox.SlackPeople(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	channels, _ := s.Inbox.SlackChannels(r.Context())
	if people == nil {
		people = []inbox.SlackPerson{}
	}
	if channels == nil {
		channels = []inbox.SlackChannel{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": people, "channels": channels, "emoji": s.Inbox.SlackEmoji(r.Context())})
}

/**
 * The thread's summary, kept (not remade on every click).
 *
 *   GET  /inbox/items/{id}/summary          -> the kept one ({summary: null} if none), with stale
 *   POST /inbox/items/{id}/summary          -> make it (or remake: {"refresh": true}); a
 *                                              corrected one is kept unless refresh is asked
 *   PUT  /inbox/items/{id}/summary {"text"} -> the person's correction
 */
func (s *Server) handleInboxSummaryGet(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	sm, err := s.summaryView(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the summary.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"summary": sm})
}

func (s *Server) summaryView(ctx context.Context, id string) (*store.InboxSummary, error) {
	sm, err := s.Store.InboxSummaryFor(ctx, id)
	if err != nil || sm == nil {
		return sm, err
	}
	if covers, err := s.Store.InboxItemCovers(ctx, id); err == nil && covers != "" && sm.Covers != "" && covers != sm.Covers {
		sm.Stale = true
	}
	return sm, nil
}

func (s *Server) handleInboxSummaryMake(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Refresh bool `json:"refresh"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body)
	id := r.PathValue("id")
	if !body.Refresh {
		if sm, err := s.summaryView(r.Context(), id); err == nil && sm != nil && !sm.Stale {
			s.writeJSON(w, http.StatusOK, map[string]any{"summary": sm, "cached": true})
			return
		}
	}
	item, err := s.Store.InboxItem(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if !s.aiAllowed(r.Context(), item) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, noAIMessage, nil)
		return
	}
	prompt := "You help the user with their email and Slack. You have no tools except memory; use what you remember about the people, if it helps.\n\n" +
		summaryTask + "\n\nSubject: " + item.Title + "\nFrom: " + item.Sender + "\n\n--- Conversation (oldest first) ---\n" + truncateString(inbox.WithoutQuotedHistory(item.FullContent), 24000) + "\n--- End ---\n\nWrite it now:"
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	run, err := runAssistant(ctx, "", prompt)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not summarise: "+err.Error(), err)
		return
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(run.Text), "```"), "```"))
	sm := store.InboxSummary{ItemID: id, Text: text, Covers: item.ExternalID, Model: run.Model}
	if err := s.Store.PutInboxSummary(r.Context(), sm); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not keep the summary.", err)
		return
	}
	out, _ := s.summaryView(r.Context(), id)
	s.writeJSON(w, http.StatusOK, map[string]any{"summary": out, "cached": false})
}

func (s *Server) handleInboxSummaryEdit(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > 8000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Write the summary.", nil)
		return
	}
	id := r.PathValue("id")
	covers, err := s.Store.InboxItemCovers(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	prev, _ := s.Store.InboxSummaryFor(r.Context(), id)
	model := ""
	if prev != nil {
		model = prev.Model
	}
	// A correction is "as of now": it covers the latest message.
	if err := s.Store.PutInboxSummary(r.Context(), store.InboxSummary{ItemID: id, Text: text, Covers: covers, Edited: true, Model: model}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not keep the summary.", err)
		return
	}
	out, _ := s.summaryView(r.Context(), id)
	s.writeJSON(w, http.StatusOK, map[string]any{"summary": out})
}

const summaryTask = "Summarise this conversation for the user in at most 5 short bullets: what is being asked, of whom, by when, what has been said so far, and what the user needs to do. Plain text, each line starting with '- '."

// GET /api/v1/inbox/items/{id}/reply-to: who a reply goes to by default.
func (s *Server) handleInboxReplyTo(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if id := r.PathValue("id"); strings.HasPrefix(id, "outlook-") {
		rc, subject, err := s.Inbox.OutlookReplyPlan(r.Context(), id)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		if rc.To == nil {
			rc.To = []string{}
		}
		if rc.Cc == nil {
			rc.Cc = []string{}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"to": rc.To, "cc": rc.Cc, "subject": subject})
		return
	}
	plan, err := s.Inbox.GmailReplyPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if plan.To == nil {
		plan.To = []string{}
	}
	if plan.Cc == nil {
		plan.Cc = []string{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"to": plan.To, "cc": plan.Cc, "subject": plan.Subject})
}

// GET /api/v1/inbox/items/{id}/signature: the signature the mail provider (Gmail) has for the account this thread is in, as HTML, for
// the reply box to start with. {"html": "", "source": ""} when there is none to offer (Outlook has no signature in its API).
func (s *Server) handleInboxSignature(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	sig := s.Inbox.GmailSignature(r.Context(), r.PathValue("id"))
	src := ""
	if sig != "" {
		src = "gmail"
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"html": sig, "source": src})
}

// GET /api/v1/inbox/items/{id}/drafts/{message}: a draft on the thread, to edit.
func (s *Server) handleInboxDraft(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	d, err := s.Inbox.GmailDraft(r.Context(), r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, d)
}

// PUT /api/v1/inbox/items/{id}/drafts/{message} {"text","to","cc","send"}:
// save the edited draft in Gmail (it stays a draft), or send it.
func (s *Server) handleInboxDraftSave(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
		To   []string `json:"to"`
		Cc   []string `json:"cc"`
		Send bool     `json:"send"`
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	if len(body.Text) > 40000 || len(body.To)+len(body.Cc) > 50 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too long, or too many recipients.", nil)
		return
	}
	if body.Send && strings.TrimSpace(body.Text) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Write a message to send.", nil)
		return
	}
	mb, err := body.body()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	id, err := s.Inbox.SaveGmailDraft(r.Context(), r.PathValue("id"), r.PathValue("message"), mb, inbox.ReplyRecipients{To: body.To, Cc: body.Cc}, body.Send)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "sent": body.Send, "messageId": id})
}

/**
 * syncInboxTask keeps an item's task in step with it: marking the message
 * done completes its task (you dealt with it), and moving it back to the
 * inbox reopens the task, but only one this completed (a task you closed
 * yourself stays closed). Best effort: the item's change already stands.
 */
func (s *Server) syncInboxTask(ctx context.Context, item *store.InboxItem, status string) {
	if item == nil || item.TaskID == "" {
		return
	}
	t, err := s.Store.Task(ctx, item.TaskID)
	if err != nil {
		return
	}
	switch status {
	case store.InboxDone:
		if t.Status == store.TaskOpen || t.Status == store.TaskWaiting || t.Status == store.TaskBlocked {
			_, _ = s.Store.SetTaskUserState(ctx, t.ID, store.TaskUserDone, inboxDoneBy)
		}
	case store.InboxPending:
		if t.ClosedBy == inboxDoneBy {
			_, _ = s.Store.SetTaskUserState(ctx, t.ID, "", "")
		}
	}
}

// inboxDoneBy marks a task completed because its message was marked done.
const inboxDoneBy = "inbox"

// guidLike: 8-4-4-4-12 hex, the shape of Azure ids.
func guidLike(v string) bool {
	if len(v) != 36 {
		return false
	}
	for i, r := range v {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}

// POST /api/v1/inbox/slack/message {"to", "text"}: a Slack DM to a person as
// you, whether or not you have messaged them before. `to` is their email,
// name or user id.
func (s *Server) handleSlackMessage(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		To    string `json:"to"`
		Text  string `json:"text"`
		Conn  string `json:"conn"`
		Files []struct {
			Name     string `json:"name"`
			Mimetype string `json:"mimetype"`
			Data     string `json:"data"`
		} `json:"files"`
	}
	// Its own, larger limit than mail's (composedLimit, 26 MB, because Gmail refuses about 25 MB): Slack takes 50 MB.
	if !s.decodeLimited(w, r, &body, slackMessageLimit) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > 40000 || strings.TrimSpace(body.To) == "" || len(body.To) > 200 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say who to message and what to say.", nil)
		return
	}
	var ups []inbox.SlackUpload
	for _, f := range body.Files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil || f.Name == "" {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, f.Name+" could not be read.", err)
			return
		}
		ups = append(ups, inbox.SlackUpload{Name: f.Name, Mimetype: f.Mimetype, Data: data})
	}
	p, err := s.Inbox.SlackMessageFiles(r.Context(), body.To, text, ups, body.Conn)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": orText(p.RealName, p.Name)})
}

/**
 * Microsoft organisations for Add account (no form): GET lists them with
 * whether each is ready; PUT {domain, clientSecret} keeps a known
 * organisation's secret once (its app id and tenant are already known).
 */
func (s *Server) handleMicrosoftOrgs(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": inbox.MicrosoftOrgChoices(s.Inbox.Secrets), "googleDomain": inbox.GoogleDomain})
}

func (s *Server) handleMicrosoftOrgSecret(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Domain       string `json:"domain"`
		ClientSecret string `json:"clientSecret"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	k, ok := inbox.KnownOrgApp(body.Domain)
	secret := strings.TrimSpace(body.ClientSecret)
	if !ok || k.ClientID == "" || secret == "" || len(secret) > 200 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Paste the app's client secret (its Value) for a known organisation.", nil)
		return
	}
	if err := inbox.SaveMicrosoftOrg(s.Inbox.Secrets, inbox.MicrosoftOrg{Domain: k.Domain, Label: k.Label, Credentials: inbox.Credentials{ClientID: k.ClientID, ClientSecret: secret, Tenant: k.Tenant}}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not save to the keychain.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": inbox.MicrosoftOrgChoices(s.Inbox.Secrets)})
}

// aiAllowed reports whether an item's account lets AI read its text
// (Preferences → Privacy, "Let AI read this account").
func (s *Server) aiAllowed(ctx context.Context, it *store.InboxItem) bool {
	conn := it.Conn
	if conn == "" {
		conn = it.Source
	}
	return !s.Store.InboxSettingsFor(ctx, conn).NoAI
}

const noAIMessage = "AI is turned off for this account (Preferences → Privacy), so Dispatch does not send its messages to the AI."

// DELETE /api/v1/inbox/sources/{source}/data: delete everything this Mac
// keeps from one account (messages, summaries, triage reads). The account
// stays connected; nothing is deleted at the source. The next sync brings
// back only what is waiting now.
func (s *Server) handleInboxPurge(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	n, err := s.Store.PurgeInboxItems(r.Context(), r.PathValue("source"), time.Time{})
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}

// POST /api/v1/inbox/items/{id}/source {"action": archive|unarchive|trash|untrash|star|unstar}
// does it in Gmail or Outlook, and here: archive and trash take it off the
// list (unarchive and untrash bring it back), star marks it.
func (s *Server) handleInboxSourceAction(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	item, err := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if err := s.Inbox.SourceAction(r.Context(), item, body.Action); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	ctx := r.Context()
	switch body.Action {
	case "archive", "trash":
		_ = s.Store.SetInboxGone(ctx, item.ID, true)
		done := store.InboxDone
		_, _ = s.Store.PatchInboxItem(ctx, item.ID, store.InboxPatch{Status: &done})
		s.syncInboxTask(ctx, item, store.InboxDone)
	case "unarchive", "untrash":
		_ = s.Store.SetInboxGone(ctx, item.ID, false)
		pending := store.InboxPending
		_, _ = s.Store.PatchInboxItem(ctx, item.ID, store.InboxPatch{Status: &pending})
	case "star":
		_ = s.Store.SetInboxStarred(ctx, item.ID, true)
	case "unstar":
		_ = s.Store.SetInboxStarred(ctx, item.ID, false)
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"done": body.Action})
}

// POST /api/v1/inbox/items/{id}/move {"to": folder id, "name": shown name}
// files an email in a Gmail label or Outlook folder (drag to a folder). It
// leaves the inbox there, so it leaves Waiting on you here (Done, in that
// folder); "INBOX" brings it back.
func (s *Server) handleInboxMove(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		To   string `json:"to"`
		Name string `json:"name"`
		// From: the folder it is coming back from (undo), to leave it.
		From string `json:"from"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	ctx := r.Context()
	item, err := s.Store.InboxItem(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if err := s.Inbox.MoveItem(ctx, item, body.To, body.From); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	back := body.To == "INBOX" || strings.EqualFold(body.To, "inbox")
	switch {
	case back:
		_ = s.Store.SetInboxGone(ctx, item.ID, false)
		pending := store.InboxPending
		_, _ = s.Store.PatchInboxItem(ctx, item.ID, store.InboxPatch{Status: &pending})
	case body.To == "STARRED" || body.To == "flagged":
		_ = s.Store.SetInboxStarred(ctx, item.ID, true)
	default:
		done := store.InboxDone
		_, _ = s.Store.PatchInboxItem(ctx, item.ID, store.InboxPatch{Status: &done})
		s.syncInboxTask(ctx, item, store.InboxDone)
		if body.To == "TRASH" || body.To == "deleteditems" {
			_ = s.Store.SetInboxGone(ctx, item.ID, true)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"moved": body.To, "name": body.Name})
}

// GET /api/v1/inbox/search?q=: everything stored on this Mac, any status,
// Gmail-style filters (from:, to:, subject:, in:, is:unread|starred|done,
// newer_than:7d) and plain words. Read from the local copy, so it works
// offline; message text is decrypted here and never leaves the Mac.
func (s *Server) handleInboxSearch(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "total": 0})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	items, err := s.Store.AllInboxItems(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not search.", err)
		return
	}
	query := inbox.ParseQuery(strings.ToLower(q))
	now := time.Now()
	var out []*store.InboxItem
	total := 0
	for _, it := range items {
		if !query.Match(*it, now) {
			continue
		}
		total++
		if len(out) < limit {
			out = append(out, it)
		}
	}
	if out == nil {
		out = []*store.InboxItem{}
	}
	s.attachFiling(r.Context(), out)
	// People too (D1): contacts whose name or address matches plain words.
	people := []store.Contact{}
	if words := strings.TrimSpace(q); words != "" && !strings.Contains(words, ":") {
		if found, err := s.Store.SearchContacts(r.Context(), words, 6); err == nil && found != nil {
			people = found
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total, "people": people})
}

// POST /api/v1/inbox/items/{id}/unsubscribe: leave the mailing list the
// way its sender asked (one-click or an unsubscribe email from this
// account). A plain link comes back for the person to open.
func (s *Server) handleInboxUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	how, link, err := s.Inbox.UnsubscribeFrom(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"how": how, "link": link})
}

// GET /api/v1/inbox/items/{id}/attachments.zip: every file in a Gmail thread
// in one zip (Inbox v2, B9). Images shown inside the mail are left out, as
// the attachments list leaves them out.
func (s *Server) handleInboxAttachmentsZip(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	id := r.PathValue("id")
	// Outlook items are read and downloaded from Microsoft; the rest are Gmail threads.
	outlook := strings.HasPrefix(id, "outlook-conv-")
	// Which Outlook account: the item id's "~2" suffix says ("" is the first).
	_, outlookSuffix := store.SplitItemID(id)
	outlookConn := "outlook" + outlookSuffix
	var msgs []inbox.GmailFullMessage
	var err error
	if outlook {
		msgs, err = s.Inbox.OutlookConversation(r.Context(), id)
	} else {
		msgs, err = s.Inbox.GmailThread(r.Context(), id)
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not read the thread: "+err.Error(), err)
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]int{}
	n := 0
	for _, m := range msgs {
		for _, a := range m.Attachments {
			if a.ContentID != "" && strings.Contains(strings.ToLower(m.HTML), "cid:"+strings.ToLower(a.ContentID)) {
				continue
			}
			var data []byte
			var err error
			if outlook {
				data, err = s.Inbox.OutlookAttachment(r.Context(), m.ID, a.ID, outlookConn)
			} else {
				data, err = s.Inbox.GmailAttachment(r.Context(), m.ID, a.ID)
			}
			if err != nil {
				s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, "Could not download "+a.Name+": "+err.Error(), err)
				return
			}
			name := filepath.Base(strings.ReplaceAll(a.Name, "\\", "/"))
			if name == "" || name == "." || name == "/" {
				name = "attachment"
			}
			if k := used[name]; k > 0 {
				ext := filepath.Ext(name)
				name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), k+1, ext)
			}
			used[filepath.Base(a.Name)]++
			f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
			if err == nil {
				_, _ = f.Write(data)
				n++
			}
		}
	}
	_ = zw.Close()
	if n == 0 {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "This thread has no attachments", nil)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="attachments.zip"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}

// GET /api/v1/inbox/sources/{src}/folders: the account's folders and labels.
func (s *Server) handleInboxMailboxes(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if !s.kindAllowed(w, r, "gmail", "outlook") {
		return
	}
	boxes, err := s.Inbox.Mailboxes(r.Context(), r.PathValue("src"))
	if err != nil && len(boxes) == 0 {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"folders": boxes})
}

// GET /api/v1/inbox/sources/{src}/folders/{box}?page=: one page of a folder,
// newest first. The rows are kept on this Mac (out of Waiting and Done) so
// opening one works as in the inbox.
func (s *Server) handleInboxMailbox(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	conn := r.PathValue("src")
	page, err := s.Inbox.MailboxList(r.Context(), conn, r.PathValue("box"), r.URL.Query().Get("page"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if err := s.Store.KeepBrowsedItems(r.Context(), page.Items); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not keep the list", err)
		return
	}
	// The person's own state (snooze, task, read here) wins over the list's.
	for i := range page.Items {
		if it, err := s.Store.InboxItem(r.Context(), page.Items[i].ID); err == nil {
			it.Starred = page.Items[i].Starred
			it.Read = page.Items[i].Read
			// The list's newest message and count are the live ones.
			it.Summary, it.Channel, it.SourceTime, it.Sender = page.Items[i].Summary, page.Items[i].Channel, page.Items[i].SourceTime, page.Items[i].Sender
			page.Items[i] = *it
		}
	}
	if page.Items == nil {
		page.Items = []store.InboxItem{}
	}
	s.writeJSON(w, http.StatusOK, page)
}

// GET /api/v1/inbox/sources/{src}/chats: a Slack or Teams account's
// conversations, recently active first (C1). Read live, not stored.
func (s *Server) handleInboxChats(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if !s.kindAllowed(w, r, "slack", "teams") {
		return
	}
	chats, err := s.Inbox.Chats(r.Context(), r.PathValue("src"), r.URL.Query().Get("fresh") == "1")
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if chats == nil {
		chats = []inbox.Chat{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
}

// GET /api/v1/inbox/sources/{src}/threads: Slack threads you are in (C2).
func (s *Server) handleInboxChatThreads(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if !s.kindAllowed(w, r, "slack") {
		return
	}
	threads, err := s.Inbox.ChatThreads(r.Context(), r.PathValue("src"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if threads == nil {
		threads = []inbox.ChatThread{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

// POST /api/v1/inbox/sources/{src}/chats/open {chat}: a conversation picked
// in the browser, as an inbox item (kept on this Mac like a browsed mail:
// out of Waiting and Done), so the reader and composer work on it.
func (s *Server) handleInboxChatOpen(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	conn := r.PathValue("src")
	var c inbox.Chat
	if !s.decode(w, r, &c) {
		return
	}
	kind := store.ConnKind(conn)
	_, suffix := store.SplitItemID(c.ItemID)
	if (kind != "slack" && kind != "teams") || !strings.HasPrefix(c.ItemID, kind+"-") || suffix != store.ConnSuffix(conn) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That conversation is not from this account.", nil)
		return
	}
	it := inbox.ChatItem(conn, c)
	if err := s.Store.KeepBrowsedItems(r.Context(), []store.InboxItem{it}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not open the conversation", err)
		return
	}
	got, err := s.Store.InboxItem(r.Context(), it.ID)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not open the conversation", err)
		return
	}
	// Opened is read (C9): here and in Slack or Teams.
	if c.Unread > 0 {
		read := true
		_, _ = s.Store.PatchInboxItem(r.Context(), it.ID, store.InboxPatch{Read: &read})
		got.Read = true
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.Inbox.ChatMarkRead(ctx, id); err != nil && !errors.Is(err, inbox.ErrNeedsReconnect) {
				s.Log.Warn("inbox: could not mark read in chat", "error", err)
			}
		}(it.ID)
	}
	s.writeJSON(w, http.StatusOK, got)
}

// kindAllowed answers 400 when an account of the wrong kind is asked for
// (chats of a mail account, folders of a chat account).
func (s *Server) kindAllowed(w http.ResponseWriter, r *http.Request, kinds ...string) bool {
	kind := store.ConnKind(r.PathValue("src"))
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Not available for "+kind+" accounts.", nil)
	return false
}

// PATCH /api/v1/inbox/items/{id}/messages/{msg} {text}: edit one of your
// own chat messages (C4). DELETE the same path removes it.
func (s *Server) handleInboxChatEdit(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if err := s.Inbox.ChatEdit(r.Context(), r.PathValue("id"), r.PathValue("msg"), body.Text); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"edited": true})
}

func (s *Server) handleInboxChatDelete(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	if err := s.Inbox.ChatDelete(r.Context(), r.PathValue("id"), r.PathValue("msg")); err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// POST /api/v1/inbox/items/{id}/mark-read: mark the conversation read in
// Slack or Teams (C9). A permission not yet granted is not an error the
// person needs to see: it answers {"marked":false,"reconnect":true}.
func (s *Server) handleInboxChatMarkRead(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	err := s.Inbox.ChatMarkRead(r.Context(), r.PathValue("id"))
	if errors.Is(err, inbox.ErrNeedsReconnect) {
		s.writeJSON(w, http.StatusOK, map[string]any{"marked": false, "reconnect": true})
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"marked": true})
}

// POST /api/v1/inbox/items/{id}/invite {message, answer}: answer a meeting request (accept, tentative, decline). The organizer is told.
// Audited like any change. {"reconnect": true} when the account was connected before Dispatch could write to the calendar.
func (s *Server) handleInboxInviteRespond(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var in struct {
		Message string `json:"message"`
		Answer  string `json:"answer"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Message == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected, "message and answer are needed", err)
		return
	}
	err := s.Inbox.OutlookRespondInvite(r.Context(), r.PathValue("id"), in.Message, in.Answer)
	if errors.Is(err, inbox.ErrNeedsReconnect) {
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": false, "reconnect": true})
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// GET /api/v1/inbox/items/{id}/members: a Teams chat's people, to @mention.
func (s *Server) handleInboxTeamsMembers(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	people, err := s.Inbox.TeamsMembers(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	if people == nil {
		people = []inbox.TeamsMember{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": people})
}

// POST /api/v1/inbox/teams/message {to, text, conn}: a Teams message to a
// person, in your one-to-one chat with them (C5).
func (s *Server) handleTeamsMessage(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		To   string `json:"to"`
		Text string `json:"text"`
		Conn string `json:"conn"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > 28000 || strings.TrimSpace(body.To) == "" || len(body.To) > 200 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say who to message and what to say.", nil)
		return
	}
	id, err := s.Inbox.TeamsMessage(r.Context(), body.Conn, body.To, text)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sent": true, "itemId": id})
}

// GET /api/v1/inbox/items/{id}/presence: whether the other person in a
// Slack DM is active (C6). Empty for anything else.
func (s *Server) handleInboxPresence(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	p, err := s.Inbox.Presence(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"presence": p})
}

// POST /api/v1/inbox/items/{id}/remind {at} (Inbox v2, E1): bring this
// conversation back at `at` if they still have not answered. {at:""} clears.
func (s *Server) handleInboxRemind(w http.ResponseWriter, r *http.Request) {
	var body struct {
		At string `json:"at"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	var at time.Time
	if body.At != "" {
		t, err := time.Parse(time.RFC3339, body.At)
		if err != nil || t.Before(time.Now()) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick a time in the future.", err)
			return
		}
		at = t
	}
	if _, err := s.Store.InboxItem(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	if err := s.Store.SetReplyReminder(r.Context(), r.PathValue("id"), at); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not set the reminder.", err)
		return
	}
	it, _ := s.Store.InboxItem(r.Context(), r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, it)
}

// GET /api/v1/inbox/items/{id}/safety (Inbox v2, E6): reasons to be careful
// with an email, from the message and who you have heard from. Empty when
// nothing looks off.
func (s *Server) handleInboxSafety(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	id := r.PathValue("id")
	hints := []inbox.SafetyHint{}
	if !strings.HasPrefix(id, "gmail-") && !strings.HasPrefix(id, "outlook-") {
		s.writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
		return
	}
	var msgs []inbox.GmailFullMessage
	var err error
	if strings.HasPrefix(id, "outlook-") {
		msgs, err = s.Inbox.OutlookConversation(r.Context(), id)
	} else {
		msgs, err = s.Inbox.GmailThread(r.Context(), id)
	}
	if err != nil || len(msgs) == 0 {
		s.writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
		return
	}
	// The latest message from someone else is the one being read.
	var m *inbox.GmailFullMessage
	for i := len(msgs) - 1; i >= 0; i-- {
		if !msgs[i].Sent && !msgs[i].Draft {
			m = &msgs[i]
			break
		}
	}
	if m == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
		return
	}
	addr, domain := inbox.AddressDomain(m.From)
	known := s.Store.KnownDomains(r.Context(), 200)
	if conns, err := s.Store.InboxIntegrations(r.Context()); err == nil {
		for _, c := range conns {
			if _, d := inbox.AddressDomain(c.Account); d != "" {
				known = append(known, d)
			}
		}
	}
	if like := inbox.Lookalike(domain, known); like != "" {
		hints = append(hints, inbox.SafetyHint{Kind: "lookalike", Text: "The sender's domain " + domain + " looks like " + like + ", which you know. Check it is really them."})
	}
	seen, _ := s.Store.ContactSeen(r.Context(), addr)
	// Seen counts this message too: once is the first time.
	if seen <= 1 && len(msgs) == 1 && addr != "" {
		hints = append(hints, inbox.SafetyHint{Kind: "first_time", Text: "First message from " + addr + "."})
	}
	for _, mm := range inbox.LinkMismatches(m.HTML) {
		hints = append(hints, inbox.SafetyHint{Kind: "link_mismatch", Text: "Careful: " + mm + "."})
		if len(hints) > 4 {
			break
		}
	}
	// A first-time sender is ordinary (new clients, notifications): it only
	// matters next to another sign, never on its own.
	if len(hints) == 1 && hints[0].Kind == "first_time" {
		hints = hints[:0]
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"hints": hints})
}

// rewriteTask is added to a reply or forward-note task when the person already
// has text. Read the thread, then make it what they would send: the same
// meaning and facts, in their voice, answering what was asked. With a selection
// only that passage is rewritten and only its replacement is returned, so the
// page can put it back in place and leave the rest of the message alone.
func rewriteTask(current, selection string) string {
	cur, sel := strings.TrimSpace(current), strings.TrimSpace(selection)
	if cur == "" {
		return ""
	}
	cur, sel = truncateString(cur, 8000), truncateString(sel, 4000)
	if sel != "" {
		return "\n\nThe user has already written part of the message and selected one passage of it to be rewritten. Read the conversation, then rewrite ONLY the selected passage the way the user would say it, so it answers what the thread needs and fits the text around it. Keep their meaning and every fact, name, date and number they gave. Do not change anything outside the passage. Return ONLY the replacement for the selected passage: no greeting, no sign-off, no quotes, no explanation, and not the rest of the message.\n--- The message so far ---\n" + cur + "\n--- The selected passage ---\n" + sel + "\n--- End of selection ---"
	}
	return "\n\nThe user has already written this message. Read the conversation, then update it the way the user would respond: keep their meaning and every fact, name, date and number they gave, answer what the thread actually asks, fix wording and tone, and add only what the thread clearly needs. Return the full updated message, plain text, nothing else. Do not add an email signature block: it is added separately.\n--- The user's message so far ---\n" + cur + "\n--- End of the user's message ---"
}

// handleAccountSignature: the signature a connected Gmail account sends with, for the new-email box.
func (s *Server) handleAccountSignature(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	sig := s.Inbox.AccountSignature(r.Context(), r.URL.Query().Get("conn"))
	src := ""
	if sig != "" {
		src = "gmail"
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"html": sig, "source": src})
}
