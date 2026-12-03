package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * What the pet sent to agents, and where each one stands.
 *
 * GET /api/v1/pet/sent -> {items: [{id, sessionId, title, text, sentAt, state, working,
 * waiting, replied, reply}]}
 *
 * `state` is the session's own state now (RUNNING, WAITING, IDLE ...). `reply` is the agent's
 * last words AFTER the message that was sent, found by looking for the message in the
 * session's history: `replied` is true only when the message was found and the agent has said
 * something after it. When the message cannot be found (a long session scrolled past it) the
 * reply is left empty rather than guessing, and `replied` is false.
 */

const petSentShown = 30

type petSentView struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	SentAt    time.Time `json:"sentAt"`
	State     string    `json:"state"`
	Working   bool      `json:"working"`
	Waiting   bool      `json:"waiting"`
	Replied   bool      `json:"replied"`
	Reply     string    `json:"reply,omitempty"`
	Gone      bool      `json:"gone,omitempty"`
}

// replyAfter finds the sent text in a session's history and returns what the agent said after
// it (its last assistant message), and whether the text was found at all.
func replyAfter(turns []convoTurn, sent string) (reply string, found bool) {
	key := strings.TrimSpace(sent)
	if len(key) > 120 {
		key = key[:120]
	}
	at := -1
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "user" && strings.Contains(turns[i].Text, key) {
			at = i
			break
		}
	}
	if at < 0 {
		return "", false
	}
	for i := len(turns) - 1; i > at; i-- {
		if turns[i].Role == "assistant" {
			return truncateString(turns[i].Text, 1200), true
		}
	}
	return "", true
}

// sentWorking is whether the agent is still on it. A "running" the list only deduced (from how
// recently the transcript changed) yields to an answer after the message; one that is observed does not.
func sentWorking(state string, inferred, replied bool) bool {
	return state == "RUNNING" && !(replied && inferred)
}

// POST /api/v1/pet/sent {sessionId, text}: note a message the pet handed to an agent through
// another door than the session_send tool (a hand over from the pet's chat), so it is followed
// in the Sent tab too. It records only; nothing is sent here.
func (s *Server) handlePetSentAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"sessionId"`
		Text      string `json:"text"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	body.SessionID, body.Text = strings.TrimSpace(body.SessionID), strings.TrimSpace(body.Text)
	if body.SessionID == "" || len(body.SessionID) > 200 || body.Text == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which session and what was sent.", nil)
		return
	}
	if err := s.Store.AddPetSent(r.Context(), petOwner(userFrom(r.Context())), body.SessionID, truncateString(body.Text, 8000)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not note that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET /api/v1/pet/sent
func (s *Server) handlePetSent(w http.ResponseWriter, r *http.Request) {
	sent, err := s.Store.PetSentList(r.Context(), petOwner(userFrom(r.Context())), petSentShown)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read what was sent.", err)
		return
	}
	// One look at the session list for titles and states.
	type row struct{ Title, State, Source string }
	known := map[string]row{}
	var list struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			Title     string `json:"title"`
			State     string `json:"state"`
			Source    string `json:"stateSource"`
		} `json:"items"`
	}
	if code, raw := s.callRoute(r.Context(), http.MethodGet, "/api/v1/sessions?limit=300", nil); code < 300 && json.Unmarshal(raw, &list) == nil {
		for _, it := range list.Items {
			known[it.SessionID] = row{it.Title, it.State, it.Source}
		}
	}
	asked := map[string]bool{}
	for _, a := range s.petAsks.list() {
		asked[a.SessionID] = true
	}
	out := make([]petSentView, 0, len(sent))
	for _, p := range sent {
		v := petSentView{ID: p.ID, SessionID: p.SessionID, Text: p.Text, SentAt: p.SentAt}
		inferred := false
		if k, ok := known[p.SessionID]; ok {
			v.Title, v.State, inferred = k.Title, k.State, k.Source == "INFERRED"
		} else {
			v.Gone = true
		}
		v.Waiting = v.State == "WAITING" || asked[p.SessionID]
		if !v.Gone {
			if reply, found := replyAfter(s.recentConversation(r.Context(), r, p.SessionID), p.Text); found && reply != "" {
				v.Replied, v.Reply = true, reply
			}
		}
		// "Running" in the session list is a deduction from how recently the transcript changed,
		// so for a minute after an agent has answered it still says running. An answer after the
		// message is what the person wants to see, so it wins over that guess; but a session that
		// is observably running still counts as working (it may be on its next step).
		v.Working = sentWorking(v.State, inferred, v.Replied)
		out = append(out, v)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
