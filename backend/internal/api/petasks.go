package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * When an agent is asking you something, the pet says so.
 *
 * There is no flag for "this session is waiting for the user": jcode's state never says it. What
 * there is, is a turn that ended, and the agent's last message. So when a turn ends, the pet reads
 * that message, and if it ends in a question (or offers numbered options) it is remembered as an ask:
 * which agent, what it asked, and the options if it gave any. The pet window polls
 * GET /api/v1/pet/asks, shows a card with quick replies, and the reply goes to the agent like any
 * other message you send it.
 *
 * An ask is forgotten as soon as the agent starts another turn (you answered it, here or in the
 * session) or you dismiss it. They are kept in memory only: after a restart the pet no longer
 * knows, which is fine for something that is only useful for a few minutes.
 *
 * This is a guess from the words, so it can be wrong in both directions: a rhetorical question
 * shows a card nobody needed, and an agent that asks without a question mark is missed. The card
 * says what the agent said, so a wrong one costs a glance.
 */

// petAsk is one question an agent is waiting on.
type petAsk struct {
	SessionID string    `json:"sessionId"`
	Title     string    `json:"title"`
	Question  string    `json:"question"`
	Options   []string  `json:"options,omitempty"`
	At        time.Time `json:"at"`
}

type petAskBook struct {
	mu   sync.Mutex
	asks map[string]petAsk
}

func (b *petAskBook) put(a petAsk) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.asks == nil {
		b.asks = map[string]petAsk{}
	}
	b.asks[a.SessionID] = a
}

func (b *petAskBook) drop(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.asks, id)
}

func (b *petAskBook) list() []petAsk {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]petAsk, 0, len(b.asks))
	for _, a := range b.asks {
		out = append(out, a)
	}
	// Newest first.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].At.After(out[j-1].At); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

var (
	optionLine = regexp.MustCompile(`^\s*(?:[-*]\s+)?\**(?:option\s+)?(\d{1,2}|[A-Ca-c])[.):]\**\s+\S`)
	askPhrases = []string{"let me know", "tell me which", "which one", "which would you", "should i ", "do you want", "would you like", "please confirm", "waiting for your"}
)

// askedQuestion decides whether an agent's last message is asking the user something, and returns
// the part to show and the options it offered (their labels: "1", "2", "A"...).
func askedQuestion(text string) (question string, options []string, ok bool) {
	t := strings.TrimSpace(text)
	if t == "" {
		return "", nil, false
	}
	if len(t) > 6000 {
		t = t[len(t)-6000:]
	}
	paras := regexp.MustCompile(`\n\s*\n`).Split(t, -1)
	tail := paras
	if len(tail) > 2 {
		tail = tail[len(tail)-2:]
	}
	joined := strings.TrimSpace(strings.Join(tail, "\n\n"))
	// What is shown can take one more paragraph of lead-in than what decides: "Two ways to proceed:" is
	// the line that makes the options make sense.
	shown := paras
	if len(shown) > 3 {
		shown = shown[len(shown)-3:]
	}
	shownText := strings.TrimSpace(strings.Join(shown, "\n\n"))
	plain := strings.TrimRight(strings.NewReplacer("*", "", "_", "", "`", "", "\"", "", "'", "").Replace(joined), " \n")
	asks := false
	for _, ln := range strings.Split(plain, "\n") {
		if strings.HasSuffix(strings.TrimSpace(ln), "?") {
			asks = true
		}
	}
	low := strings.ToLower(plain)
	for _, p := range askPhrases {
		if strings.Contains(low, p) {
			asks = true
		}
	}
	seen := map[string]bool{}
	for _, ln := range strings.Split(joined, "\n") {
		if m := optionLine.FindStringSubmatch(ln); m != nil && !seen[strings.ToUpper(m[1])] {
			seen[strings.ToUpper(m[1])] = true
			options = append(options, strings.ToUpper(m[1]))
		}
	}
	if len(options) < 2 || len(options) > 6 {
		options = nil
	}
	// Numbered options with no question around them are a plan, not a question.
	if !asks {
		return "", nil, false
	}
	return keepEnd(shownText, askShownMax), options, true
}

// askShownMax is how much of the question the card carries.
const askShownMax = 1200

// keepEnd cuts a long text from the START, never the end: with an agent's message the question is
// the last thing it says, and cutting the end hid exactly that. A cut is shown as a leading "…" and
// starts at a word, never in the middle of a character.
func keepEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := len(s) - n
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	if i := strings.IndexAny(s[cut:], " \n"); i >= 0 && i < 80 {
		cut += i + 1
	}
	return "…" + strings.TrimLeft(s[cut:], " \n")
}

// lastAssistantMessage is the agent's last message in a session, whole, or "" when the last thing in
// the session is not the agent speaking (the user spoke last, or nothing was said).
func (s *Server) lastAssistantMessage(ctx context.Context, id string) string {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/"+id+"/history", nil).WithContext(ctx)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	s.handleHistory(rec, req)
	if rec.Code >= 300 {
		return ""
	}
	var out struct {
		Messages []map[string]any `json:"messages"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		return ""
	}
	for i := len(out.Messages) - 1; i >= 0; i-- {
		m := out.Messages[i]
		role, _ := m["role"].(string)
		if role == "tool" {
			continue
		}
		if role != "assistant" {
			return ""
		}
		for _, k := range []string{"content", "text", "message"} {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}
	return ""
}

// StartPetAsks listens for turns ending and starting (desktop only).
func (s *Server) StartPetAsks(ctx context.Context) {
	if !s.personalFeatures() || s.Bus == nil {
		return
	}
	sub := s.Bus.Subscribe(1024)
	go func() {
		defer sub.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-sub.Events():
				if !ok {
					return
				}
				switch e.Type {
				case events.TypeTurnStarted:
					// Answered (here or in the session), or the agent went on by itself.
					s.petAsks.drop(e.SessionID)
				case events.TypeTurnCompleted:
					id := e.SessionID
					// The transcript is written a moment after the turn ends.
					go func() {
						select {
						case <-ctx.Done():
							return
						case <-time.After(2 * time.Second):
						}
						if q, opts, ok := askedQuestion(s.lastAssistantMessage(ctx, id)); ok {
							s.petAsks.put(petAsk{SessionID: id, Question: q, Options: opts, At: time.Now()})
						}
					}()
				}
			}
		}
	}()
}

// GET /api/v1/pet/asks -> {items: [{sessionId, title, question, options, at}]}
func (s *Server) handlePetAsks(w http.ResponseWriter, r *http.Request) {
	asks := s.petAsks.list()
	if len(asks) == 0 {
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []petAsk{}})
		return
	}
	// Only sessions the person can see in their list (this leaves the pet's own sessions out, and
	// any that are gone), with their titles.
	titles := map[string]string{}
	var list struct {
		Items []struct {
			SessionID string `json:"sessionId"`
			Title     string `json:"title"`
		} `json:"items"`
	}
	if code, raw := s.callRoute(r.Context(), http.MethodGet, "/api/v1/sessions?limit=300", nil); code < 300 && json.Unmarshal(raw, &list) == nil {
		for _, it := range list.Items {
			titles[it.SessionID] = it.Title
		}
	}
	out := make([]petAsk, 0, len(asks))
	for _, a := range asks {
		t, ok := titles[a.SessionID]
		if !ok {
			continue
		}
		a.Title = t
		out = append(out, a)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// DELETE /api/v1/pet/asks/{id}: the person dismissed it.
func (s *Server) handlePetAskDismiss(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which session.", nil)
		return
	}
	s.petAsks.drop(id)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
