package api

import (
	"net/http"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

/**
 * GET /api/v1/fleet?ids=a,b,c: what each of these sessions has been doing
 * lately (ROADMAP A2), from the end of its transcript: last steps, last
 * words, what it was asked. Works for sessions running in a terminal too,
 * without attaching to them. The client sends the running ones it lists.
 */
func (s *Server) handleFleet(w http.ResponseWriter, r *http.Request) {
	raw := strings.Split(r.URL.Query().Get("ids"), ",")
	out := map[string]*insights.Recent{}
	root := s.insightsRoot()
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id == "" || len(out) >= 40 {
			continue
		}
		if rec := root.Recent(id, 6); rec != nil {
			out[id] = rec
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}
