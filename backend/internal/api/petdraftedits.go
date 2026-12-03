package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The pet learns from your changes to a draft it announced.
 *
 * When the pet says "Draft ready" (petdrafts.go), it keeps the agent's text of that draft. It then looks at the
 * draft again every minute. Once you have changed it and left it alone for a look, or the draft is gone (you
 * sent it) after you changed it, the two versions go to the model, the same way the composer's edit card does
 * (learn.go): what the edits say about how you write, and one to three short questions to confirm it. The pet
 * asks them in a card and keeps them in its chat. Your answers become writing rules (Preferences → Writing, and
 * every later draft and your agents' memory) and lines of the pet's own memory about how you write.
 *
 * Quiet by default: one question per draft, at most three a day, only for accounts that let AI read their mail,
 * only Gmail drafts for now (an Outlook draft cannot be read back as text), nothing if you changed nothing, and
 * never for a draft the composer's own edit card has already asked about. In memory only, like the Draft ready
 * card: a restart forgets which drafts it was watching. The same off switch as that card ("pet.drafts.off").
 */

const (
	// petEditPerDay is how many "you changed my draft" questions the pet asks in a day.
	petEditPerDay = 3
	// petEditLook is how often a watched draft is read again.
	petEditLook = time.Minute
)

type watchedDraft struct {
	itemID   string
	original string // the agent's text
	last     string // the text at the last look
	stable   int    // looks in a row that read the same as `last`
	asked    bool   // already looked at (asked about, or found unchanged)
}

// petEditQuestion is what the pet asks about one edited draft.
type petEditQuestion struct {
	ItemID       string          `json:"itemId"`
	Subject      string          `json:"subject"`
	At           time.Time       `json:"at"`
	Observations []string        `json:"observations"`
	Questions    []learnQuestion `json:"questions"`
}

type petEditBook struct {
	mu      sync.Mutex
	watched map[string]*watchedDraft
	open    map[string]petEditQuestion
	day     string
	today   int
}

func normText(s string) string { return normSpace(s) }

// watch starts watching a draft, from the agent's own text.
func (b *petEditBook) watch(itemID, original string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.watched == nil {
		b.watched = map[string]*watchedDraft{}
	}
	if w, ok := b.watched[itemID]; ok && !w.asked {
		return // already watching: the first text is the agent's
	}
	b.watched[itemID] = &watchedDraft{itemID: itemID, original: original, last: original}
}

// handled stops watching (the composer's edit card is asking about it, or it was dealt with).
func (b *petEditBook) handled(itemID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if w := b.watched[itemID]; w != nil {
		w.asked = true
	}
}

func (b *petEditBook) ids() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for id, w := range b.watched {
		if !w.asked {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// look takes one reading of a watched draft: its text now, or gone=true when the draft no longer exists.
// ready says the person has changed it and it is time to ask, with the agent's text and theirs.
func (b *petEditBook) look(itemID, text string, gone bool) (before, after string, ready bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	w := b.watched[itemID]
	if w == nil || w.asked {
		return "", "", false
	}
	if gone {
		w.asked = true
		if normText(w.last) != normText(w.original) {
			return w.original, w.last, true
		}
		return "", "", false
	}
	if normText(text) == normText(w.last) {
		w.stable++
	} else {
		w.last, w.stable = text, 0
	}
	// Changed from the agent's text, and the same on two looks in a row: they have stopped editing.
	if normText(w.last) != normText(w.original) && w.stable >= 1 {
		w.asked = true
		return w.original, w.last, true
	}
	return "", "", false
}

// allowToday says whether another question may be asked today, and counts it.
func (b *petEditBook) allowToday(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := now.Format("2006-01-02")
	if b.day != d {
		b.day, b.today = d, 0
	}
	if b.today >= petEditPerDay {
		return false
	}
	b.today++
	return true
}

func (b *petEditBook) add(q petEditQuestion) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == nil {
		b.open = map[string]petEditQuestion{}
	}
	b.open[q.ItemID] = q
}

func (b *petEditBook) list() []petEditQuestion {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]petEditQuestion, 0, len(b.open))
	for _, q := range b.open {
		out = append(out, q)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func (b *petEditBook) take(itemID string) (petEditQuestion, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q, ok := b.open[itemID]
	delete(b.open, itemID)
	return q, ok
}

// draftBody is what a draft says in its own words (not the thread it quotes).
func draftBody(text string) string { return inbox.OwnWords(text) }

// readDraftText reads a Gmail draft's own words. gone=true when the draft no longer exists.
func (s *Server) readDraftText(ctx context.Context, itemID string) (text string, gone bool, err error) {
	if s.Inbox == nil {
		return "", false, errors.New("no inbox")
	}
	d, err := s.Inbox.GmailDraftOnThread(ctx, itemID)
	if errors.Is(err, inbox.ErrDraftGone) {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	return draftBody(d.Text), false, nil
}

// petWatchAnnounced starts watching the drafts the pet has just announced.
func (s *Server) petWatchAnnounced(ctx context.Context, fresh []petDraft) {
	for _, d := range fresh {
		if !strings.HasPrefix(d.ItemID, "gmail-thread-") {
			continue
		}
		text, gone, err := s.readDraftText(ctx, d.ItemID)
		if err != nil || gone || strings.TrimSpace(text) == "" {
			continue
		}
		s.petEdits.watch(d.ItemID, text)
	}
}

// petEditLookOnce reads every watched draft once, and asks about the ones that were changed.
func (s *Server) petEditLookOnce(ctx context.Context) {
	for _, id := range s.petEdits.ids() {
		text, gone, err := s.readDraftText(ctx, id)
		if err != nil {
			continue
		}
		before, after, ready := s.petEdits.look(id, text, gone)
		if !ready {
			continue
		}
		item, err := s.Store.InboxItem(ctx, id)
		if err != nil || !s.aiAllowed(ctx, item) {
			continue
		}
		if !s.petEdits.allowToday(time.Now()) {
			continue
		}
		mctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		obs, qs, err := s.learnFromEdit(mctx, item, before, after)
		cancel()
		if err != nil || len(qs) == 0 {
			continue
		}
		s.petEdits.add(petEditQuestion{ItemID: id, Subject: item.Title, At: time.Now(), Observations: obs, Questions: qs})
	}
}

// GET /api/v1/pet/draft-edits -> {items: [{itemId, subject, at, observations, questions}]}
func (s *Server) handlePetDraftEdits(w http.ResponseWriter, r *http.Request) {
	if s.petDraftsOff(r.Context()) {
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []petEditQuestion{}, "off": true})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": s.petEdits.list()})
}

// DELETE /api/v1/pet/draft-edits/{id}: not now. Nothing is learned.
func (s *Server) handlePetDraftEditDismiss(w http.ResponseWriter, r *http.Request) {
	s.petEdits.take(r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /api/v1/pet/draft-edits/{id}/answer {"rules":[{"text","source"}]}: the answers. Each rule becomes a
// writing rule (shown in Preferences → Writing, given to later drafts, saved for the agents) and a line of the
// pet's memory about how the person writes.
func (s *Server) handlePetDraftEditAnswer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rules []styleRule `json:"rules"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.Rules) > 6 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many rules.", nil)
		return
	}
	s.petEdits.take(r.PathValue("id"))
	_, added, err := s.addStyleRules(r.Context(), body.Rules)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save.", err)
		return
	}
	owner := petOwner(userFrom(r.Context()))
	kept := 0
	for _, a := range added {
		text := a.Text
		if a.Source != "" {
			text = a.Source + ": " + text
		}
		// What the person showed by changing the draft: a "voice" line, from an edit.
		if _, _, err := s.Store.AddPetMemory(r.Context(), owner, store.PetVoice, text, "edited"); err == nil {
			kept++
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": len(added), "remembered": kept})
}
