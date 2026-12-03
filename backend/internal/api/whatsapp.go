package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/*
 * What the Mac app read from WhatsApp Web (docs/PLAN-whatsapp.md).
 *
 * The Mac app opens WhatsApp Web in its own window, which the person signs in to themselves, and reads text that is
 * already on the page. It posts what it saw here. Nothing in this file, or anywhere in Dispatch, sends a message to
 * WhatsApp, marks anything read, or opens a chat: that is what keeps a personal number out of harm's way.
 *
 * Only this Mac may post (the same rule as the MCP endpoint), and only the chats the person picked are kept.
 */

// POST /api/v1/whatsapp/snapshot: one look at the page.
func (s *Server) handleWhatsAppSnapshot(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var snap store.WASnapshot
	if !s.decodeLimited(w, r, &snap, 4<<20) {
		return
	}
	switch snap.State {
	case "loading", "qr", "ready", "unsupported":
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Unknown page state.", nil)
		return
	}
	if err := s.Inbox.WhatsAppIngest(r.Context(), snap); err != nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	out := map[string]any{"ok": true}
	// Loading older messages asks how many messages of the open chat are kept now, so it knows when it has enough.
	if snap.Open != nil {
		if n, err := s.Store.WAOpenCount(r.Context(), strings.TrimSpace(snap.Open.Name)); err == nil {
			out["openCount"] = n
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/whatsapp/history: the person asked to load older messages of one picked chat. This records the request (the
// trail is written by the audit middleware) and checks it is allowed; the Mac app's window does the loading, only when the
// page then asks it to. Nothing runs by itself.
func (s *Server) handleWhatsAppHistory(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		Chat  string `json:"chat"`
		Count int    `json:"count"`
	}
	if !s.decodeLimited(w, r, &body, 4<<10) {
		return
	}
	body.Chat = strings.TrimSpace(body.Chat)
	if body.Count < 1 || body.Count > 100 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Pick how many messages to load.", nil)
		return
	}
	picked := false
	for _, c := range s.Store.InboxSettingsFor(r.Context(), "whatsapp").Channels {
		if strings.TrimSpace(c) == body.Chat {
			picked = true
		}
	}
	if !picked {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That chat is not one you picked.", nil)
		return
	}
	s.auditSystem(r.Context(), "whatsapp", "load-older", body.Chat, "started", "count="+strconv.Itoa(body.Count))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": body.Count})
}

// GET /api/v1/whatsapp/photo?chat=&key=: the small preview kept for one photo of a picked chat, so the thread can show it. It is
// read-only, answers only for a chat the person picked, and carries the picture as an image that cannot run anything.
func (s *Server) handleWhatsAppPhoto(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	chat := strings.TrimSpace(r.URL.Query().Get("chat"))
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	picked := false
	for _, c := range s.Store.InboxSettingsFor(r.Context(), "whatsapp").Channels {
		if strings.TrimSpace(c) == chat {
			picked = true
		}
	}
	if !picked || key == "" {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "There is no such photo.", nil)
		return
	}
	data, err := s.Store.WAPhoto(r.Context(), chat, key)
	if err != nil || len(data) == 0 {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "There is no such photo.", nil)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// GET /api/v1/whatsapp/state: what the window last reported, and which chats are picked (the Mac app reads this to know
// what to keep an eye on, and the page to show the right words).
func (s *Server) handleWhatsAppState(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	st := s.Inbox.WhatsAppState()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"state":  st.State,
		"at":     st.At,
		"rows":   st.Rows,
		"picked": s.Store.InboxSettingsFor(r.Context(), "whatsapp").Channels,
	})
}
