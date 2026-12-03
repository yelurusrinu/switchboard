package api

import (
	"net/http"
	"strconv"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// voiceHistoryPerson is whose voice_log rows the caller may see; "" means all (super_admin).
func voiceHistoryPerson(r *http.Request) (string, bool) {
	u := userFrom(r.Context())
	if u == nil {
		return "", false
	}
	if store.Can(u.Role, store.PermManageServer) {
		return "", true
	}
	return u.ID, true
}

func (s *Server) handleVoiceHistory(w http.ResponseWriter, r *http.Request) {
	person, ok := voiceHistoryPerson(r)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	sessions, err := s.Store.VoiceSessions(r.Context(), person, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleVoiceHistorySession(w http.ResponseWriter, r *http.Request) {
	person, ok := voiceHistoryPerson(r)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := r.PathValue("session")
	turns, err := s.Store.VoiceSessionTurns(r.Context(), id, person)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"session": id, "turns": turns})
}
