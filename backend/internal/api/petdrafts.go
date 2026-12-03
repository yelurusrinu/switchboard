package api

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * When an agent leaves a draft for you, the pet says so ("Draft ready").
 *
 * Nothing in a draft says who made it, so this does not pretend to know. The rule is: a draft that is NEW in
 * your Drafts (read from Gmail and Outlook as the Drafts view does) and appeared soon after an agent session
 * finished a turn is shown as a card with Open. A draft you start typing yourself, with no session working,
 * is left alone. It can still be wrong in both directions (a draft you wrote while an agent happened to be
 * finishing; a draft an agent made long after its turn), so the card only offers to open it. It never sends,
 * edits or deletes anything.
 *
 * The first look after the app starts only learns what is already there: nothing that existed before is
 * announced. A draft is announced once; closing the card or opening the draft is remembered until it goes.
 * In memory only, like the Ask card. Off with the "pet.drafts.off" preference.
 */

// draftWindow is how soon after a turn ends a new draft counts as that agent's.
const draftWindow = 10 * time.Minute

// petDraft is one draft waiting for a look.
type petDraft struct {
	ItemID  string    `json:"itemId"`
	Subject string    `json:"subject"`
	To      string    `json:"to,omitempty"`
	Account string    `json:"account,omitempty"`
	At      time.Time `json:"at"`
}

type petDraftBook struct {
	mu       sync.Mutex
	known    map[string]bool // every draft seen so far (so it is announced once)
	primed   bool            // the first look has been taken
	lastTurn time.Time       // when any session last finished a turn
	shown    map[string]petDraft
}

func (b *petDraftBook) turnEnded(at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lastTurn = at
}

// observe takes the current drafts (item id -> draft) and returns the ones to announce: new since the last
// look, with an agent turn within draftWindow. The very first look only records.
func (b *petDraftBook) observe(now time.Time, current []petDraft) []petDraft {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.known == nil {
		b.known = map[string]bool{}
		b.shown = map[string]petDraft{}
	}
	present := map[string]bool{}
	var fresh []petDraft
	for _, d := range current {
		present[d.ItemID] = true
		if b.known[d.ItemID] {
			continue
		}
		b.known[d.ItemID] = true
		if b.primed && !b.lastTurn.IsZero() && now.Sub(b.lastTurn) <= draftWindow {
			d.At = now
			fresh = append(fresh, d)
			b.shown[d.ItemID] = d
		}
	}
	// A draft that is gone (sent, discarded) is no longer waiting, and may be announced again if it returns.
	for id := range b.shown {
		if !present[id] {
			delete(b.shown, id)
		}
	}
	for id := range b.known {
		if !present[id] {
			delete(b.known, id)
		}
	}
	b.primed = true
	return fresh
}

func (b *petDraftBook) list() []petDraft {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]petDraft, 0, len(b.shown))
	for _, d := range b.shown {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func (b *petDraftBook) drop(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.shown, id)
}

const petDraftsOffPref = "pet.drafts.off"

func (s *Server) petDraftsOff(ctx context.Context) bool {
	v, ok, _ := s.Store.Preference(ctx, petDraftsOffPref)
	return ok && v == "true"
}

// currentDrafts reads the person's drafts from every mail account (the same read as the Drafts view).
func (s *Server) currentDrafts(ctx context.Context) []petDraft {
	if s.Inbox == nil {
		return nil
	}
	conns, err := s.Store.InboxIntegrations(ctx)
	if err != nil {
		return nil
	}
	var out []petDraft
	for _, c := range conns {
		if k := store.ConnKind(c.Source); (k == "gmail" || k == "outlook") && c.Status != "disconnected" {
			res := s.draftsOf(ctx, c.Source)
			if res.err != "" {
				continue
			}
			for _, it := range res.items {
				out = append(out, petDraft{ItemID: it.ID, Subject: it.Title, To: it.Sender, Account: c.Account})
			}
		}
	}
	return out
}

// StartPetDrafts watches for turns ending and looks at the drafts a little after each (desktop only).
func (s *Server) StartPetDrafts(ctx context.Context) {
	if !s.personalFeatures() || s.Bus == nil {
		return
	}
	sub := s.Bus.Subscribe(1024)
	look := func() {
		if s.petDraftsOff(ctx) {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		fresh := s.petDrafts.observe(time.Now(), s.currentDrafts(cctx))
		// Keep the agent's own text of each draft just announced, to see later what you changed.
		s.petWatchAnnounced(cctx, fresh)
	}
	go func() {
		defer sub.Close()
		// Learn what is already there, so nothing old is announced.
		look()
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		// A draft the pet announced is read again every minute, to see whether you changed it.
		editTick := time.NewTicker(petEditLook)
		defer editTick.Stop()
		var pending <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-sub.Events():
				if !ok {
					return
				}
				if e.Type == events.TypeTurnCompleted {
					s.petDrafts.turnEnded(time.Now())
					// The draft is saved just before the turn ends; look shortly after.
					pending = time.After(15 * time.Second)
				}
			case <-pending:
				pending = nil
				look()
			case <-tick.C:
				look()
			case <-editTick.C:
				if !s.petDraftsOff(ctx) {
					ectx, cancel := context.WithTimeout(ctx, 3*time.Minute)
					s.petEditLookOnce(ectx)
					cancel()
				}
			}
		}
	}()
}

// GET /api/v1/pet/drafts -> {items: [{itemId, subject, to, account, at}]}
func (s *Server) handlePetDrafts(w http.ResponseWriter, r *http.Request) {
	if s.petDraftsOff(r.Context()) {
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []petDraft{}, "off": true})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": s.petDrafts.list()})
}

// DELETE /api/v1/pet/drafts/{id}: closed or opened; not shown again unless the draft goes and returns.
func (s *Server) handlePetDraftDismiss(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say which draft.", nil)
		return
	}
	s.petDrafts.drop(id)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// PUT /api/v1/pet/drafts/off {"off": true|false}: turn the card off or on.
func (s *Server) handlePetDraftsOff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Off bool `json:"off"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	v := "false"
	if body.Off {
		v = "true"
	}
	if err := s.Store.SetPreference(r.Context(), petDraftsOffPref, v); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"off": body.Off})
}
