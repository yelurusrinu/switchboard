package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Custom message actions (store/actions.go): saved replies or forwards that
 * add the same people with the same ask, offered on the messages they fit,
 * and suggested once the person has done the same thing by hand three times.
 */

// GET /api/v1/inbox/actions[?item=id]: the saved actions and the open
// suggestions; with item, also which actions fit that message.
func (s *Server) handleInboxActions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actions, err := s.Store.InboxCustomActions(ctx)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the actions.", err)
		return
	}
	var items []*store.InboxItem
	common := func(word string) int { return 0 }
	if all, err := s.Store.InboxItems(ctx); err == nil {
		items = all
		counts := map[string]int{}
		for _, it := range all {
			for _, w := range store.MessageWords(it.Title + " " + it.Summary) {
				counts[w]++
			}
		}
		common = func(word string) int { return counts[word] }
	}
	sugg, err := s.Store.InboxActionSuggestions(ctx, common)
	if err != nil {
		sugg = []store.InboxActionSuggestion{}
	}
	out := map[string]any{"actions": actions, "suggestions": sugg}
	if id := r.URL.Query().Get("item"); id != "" {
		var it *store.InboxItem
		for _, x := range items {
			if x.ID == id {
				it = x
				break
			}
		}
		if it == nil {
			it, _ = s.Store.InboxItem(ctx, id)
		}
		matching := []string{}
		if it != nil {
			for _, a := range actions {
				if actionFits(a, it) {
					matching = append(matching, a.ID)
				}
			}
		}
		out["matching"] = matching
	}
	s.writeJSON(w, http.StatusOK, out)
}

// actionFits: the message mentions one of the action's keywords (title or text).
func actionFits(a store.InboxCustomAction, it *store.InboxItem) bool {
	if len(a.Keywords) == 0 || it == nil {
		return false
	}
	if it.Source != "gmail" && it.Source != "outlook" {
		return false
	}
	hay := strings.ToLower(it.Title + "\n" + it.Summary + "\n" + it.FullContent)
	for _, k := range a.Keywords {
		if k != "" && strings.Contains(hay, k) {
			return true
		}
	}
	return false
}

// POST /api/v1/inbox/actions {action}: save a new action (no id) or change one.
// A suggestion saved this way ("sig") is closed, so it is not offered again.
func (s *Server) handleInboxActionSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		store.InboxCustomAction
		Sig string `json:"sig"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	saved, err := s.Store.SaveInboxCustomAction(r.Context(), body.InboxCustomAction)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such action.", nil)
			return
		}
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), nil)
		return
	}
	if body.Sig != "" && body.Sig != store.ActionSig(saved.Mode, saved.AddTo, saved.AddCc) {
		// Saved from a suggestion but with other people: close the suggestion too.
		_ = s.Store.DismissInboxActionSuggestion(r.Context(), body.Sig)
	}
	s.writeJSON(w, http.StatusOK, saved)
}

// DELETE /api/v1/inbox/actions/{id}
func (s *Server) handleInboxActionDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteInboxCustomAction(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such action.", nil)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not delete it.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// POST /api/v1/inbox/actions/{id}/used: a run of the action was sent.
func (s *Server) handleInboxActionUsed(w http.ResponseWriter, r *http.Request) {
	_ = s.Store.UsedInboxCustomAction(r.Context(), r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /api/v1/inbox/actions/dismiss {"sig"}: "not now" on a suggestion.
func (s *Server) handleInboxActionDismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sig string `json:"sig"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Sig) == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Which suggestion?", nil)
		return
	}
	if err := s.Store.DismissInboxActionSuggestion(r.Context(), body.Sig); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"dismissed": true})
}

// POST /api/v1/inbox/actions/observe {"itemId","mode","addTo","addCc","text"}:
// a reply or forward the person sent that added people. The message's title
// and words are taken from the stored item. Answers with a suggestion when
// this was the third time.
func (s *Server) handleInboxActionObserve(w http.ResponseWriter, r *http.Request) {
	var body store.InboxActionObservation
	if !s.decode(w, r, &body) {
		return
	}
	if len(body.AddTo)+len(body.AddCc) > 50 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too many people.", nil)
		return
	}
	it, err := s.Store.InboxItem(r.Context(), body.ItemID)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such inbox item.", nil)
		return
	}
	body.Title = it.Title
	var mine []string
	if conns, err := s.Store.InboxIntegrations(r.Context()); err == nil {
		for _, c := range conns {
			if c.Account != "" {
				mine = append(mine, c.Account)
			}
		}
	}
	body.Words = store.MessageWords(it.Title + "\n" + latestMessage(it.FullContent, mine...))
	body.At = body.At.UTC()
	if err := s.Store.ObserveInboxAction(r.Context(), body); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not record that.", err)
		return
	}
	sig := store.ActionSig(body.Mode, body.AddTo, body.AddCc)
	out := map[string]any{"recorded": true}
	if sugg, err := s.Store.InboxActionSuggestions(r.Context(), nil); err == nil {
		for _, sg := range sugg {
			if sg.Sig == sig {
				out["suggestion"] = sg
			}
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// mergeRecipients adds people to a reply-all list: To gets addTo (and anyone
// moved up from Cc), Cc keeps the rest plus addCc. Nobody appears twice, and
// someone the action puts in To is taken out of Cc.
func mergeRecipients(to, cc, addTo, addCc []string) ([]string, []string) {
	seen := map[string]bool{}
	var outTo, outCc []string
	inTo := map[string]bool{}
	for _, a := range addTo {
		inTo[store.AddrOf(a)] = true
	}
	for _, a := range append(append([]string{}, to...), addTo...) {
		k := store.AddrOf(a)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		outTo = append(outTo, a)
	}
	for _, a := range append(append([]string{}, cc...), addCc...) {
		k := store.AddrOf(a)
		if k == "" || seen[k] || inTo[k] {
			continue
		}
		seen[k] = true
		outCc = append(outCc, a)
	}
	if outTo == nil {
		outTo = []string{}
	}
	if outCc == nil {
		outCc = []string{}
	}
	return outTo, outCc
}

// latestMessage is the newest message from someone else in a stored
// conversation ("--- date ---" blocks, oldest first), without its quoted
// history: what the message is about, not your own earlier answer.
func latestMessage(full string, me ...string) string {
	blocks := strings.Split("\n"+full, "\n--- ")
	pick := blocks[len(blocks)-1]
	for i := len(blocks) - 1; i >= 1; i-- {
		from := ""
		for _, l := range strings.SplitN(blocks[i], "\n", 6) {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(l)), "from:") {
				from = strings.ToLower(l)
			}
		}
		mine := false
		for _, m := range me {
			if m != "" && strings.Contains(from, strings.ToLower(m)) {
				mine = true
			}
		}
		if !mine {
			pick = blocks[i]
			break
		}
	}
	full = pick
	for _, cut := range []string{"\nOn ", "\n> ", "________________"} {
		if i := strings.Index(full, cut); i > 200 {
			full = full[:i]
		}
	}
	// Only what was said: no "From:/To:/Cc:" lines or addresses (names and
	// domains are on every message from those people, not what it is about).
	var keep []string
	for _, line := range strings.Split(full, "\n") {
		t := strings.TrimSpace(line)
		low := strings.ToLower(t)
		if strings.HasPrefix(t, "--- ") || strings.HasPrefix(low, "from:") || strings.HasPrefix(low, "to:") || strings.HasPrefix(low, "cc:") ||
			strings.HasPrefix(low, "subject:") || strings.HasPrefix(low, "date:") || strings.HasPrefix(low, "sent:") {
			continue
		}
		var words []string
		for _, w := range strings.Fields(t) {
			if !strings.Contains(w, "@") && !strings.Contains(w, "://") {
				words = append(words, w)
			}
		}
		keep = append(keep, strings.Join(words, " "))
	}
	return strings.Join(keep, "\n")
}
