package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/costs"
)

/**
 * Cost per session and per day (ROADMAP S2).
 *
 * Claude Code and Codex figures come from ccusage; jcode is "included in
 * plan" on a subscription and estimated from its tokens otherwise. The
 * response is always 200: an unavailable cost is `{cost: null}`, never an
 * error, because the panel must not fail over a figure it can live without.
 */

var costRunner struct {
	once sync.Once
	r    *costs.Runner
}

func (s *Server) costs() *costs.Runner {
	if s.CostRunner != nil {
		return s.CostRunner
	}
	costRunner.once.Do(func() { costRunner.r = &costs.Runner{} })
	return costRunner.r
}

func (s *Server) handleSessionCost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch {
	case s.isClaudeSession(id):
		all, err := s.costs().ClaudeSessions(r.Context())
		if err != nil {
			s.writeJSON(w, http.StatusOK, map[string]any{"cost": nil, "reason": "ccusage unavailable"})
			return
		}
		if c, ok := all[id]; ok {
			s.writeJSON(w, http.StatusOK, map[string]any{"cost": c})
			return
		}
	case s.isCodexSession(id):
		session, ok := s.codex().Get(id)
		if !ok || session.ThreadID() == "" {
			break
		}
		all, err := s.costs().CodexSessions(r.Context())
		if err != nil {
			s.writeJSON(w, http.StatusOK, map[string]any{"cost": nil, "reason": "ccusage unavailable"})
			return
		}
		if c, ok := all[session.ThreadID()]; ok {
			s.writeJSON(w, http.StatusOK, map[string]any{"cost": c})
			return
		}
	default:
		root := s.insightsRoot()
		if root.Dir != "" {
			if c, ok := costs.JcodeCost(root.Dir, id, costs.JcodeRoutes(root.Dir)); ok {
				s.writeJSON(w, http.StatusOK, map[string]any{"cost": c})
				return
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"cost": nil})
}

// handleDailyCosts is ccusage's per-day totals for the last 14 days.
func (s *Server) handleDailyCosts(w http.ResponseWriter, r *http.Request) {
	since := time.Now().AddDate(0, 0, -13).Format("20060102")
	days, err := s.costs().Daily(r.Context(), since)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"days": []costs.Day{}, "available": false})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"days": days, "available": true})
}
