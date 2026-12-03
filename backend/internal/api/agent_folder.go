package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/dispatchhome"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Where an agent runs when Dispatch starts it by itself (docs/ADR/015-dispatch-home.md, section 5).
 *
 * One decision, on the server, used by every path that starts an agent without the person choosing a folder: a
 * hand-over from the Inbox or the pet, a routine, a session made with no folder. In this order:
 *
 *   1. the folder the person named, when it is fit to work in;
 *   2. their "Default agent location" (Preferences → Agents), when it is fit to work in;
 *   3. a fresh folder under the Dispatch home, named for the task.
 *
 * "Fit" is dispatchhome.RefusedForAgent: never the root of the disk, a system folder, the whole home folder or the
 * places that hold secrets. That guard is what makes "choose any folder" safe, because a person may LOOK anywhere
 * but nothing may START there by accident. The web used to guess this itself (the folder picker's root), which is
 * how an agent ended up running in "/" once the desktop app could browse the whole Mac.
 */

// defaultAgentDirKey is the Preferences value for "Default agent location". Empty or missing: use the Dispatch home.
const defaultAgentDirKey = "agents.defaultDir"

// dispatchHome resolves (and creates) the Dispatch home. A failure is logged and falls back to the personal workspace
// in the callers, so a broken home never stops an agent from starting.
func (s *Server) dispatchHome() (dispatchhome.Home, error) {
	h, err := dispatchhome.Resolve()
	if err != nil {
		return dispatchhome.Home{}, err
	}
	return h, h.Ensure()
}

// defaultAgentDir reads the person's chosen default location ("" when unset).
func (s *Server) defaultAgentDir(ctx context.Context) string {
	raw, ok, err := s.Store.Preference(ctx, defaultAgentDirKey)
	if err != nil || !ok {
		return ""
	}
	return strings.Trim(strings.TrimSpace(raw), `"`)
}

// agentFolder returns where an agent for `label` should run. requested is what the caller asked for ("" for "you
// choose"). Only the person at the Mac, in local trust, gets the Dispatch home: a shared-server account or a phone
// keeps its own workspace, as before.
func (s *Server) agentFolder(ctx context.Context, user *store.User, requested, label string) (string, error) {
	requested = strings.TrimSpace(requested)
	if !isThisMachine(user) {
		// Confined accounts: their workspace, or the folder they named inside it (the caller's own check applies).
		if requested != "" {
			return requested, nil
		}
		return personalWorkspace(user)
	}
	if requested != "" {
		if why := dispatchhome.RefusedForAgent(requested); why == "" {
			return requested, nil
		} else {
			s.Log.Warn("agent folder not used", "folder", requested, "why", why)
		}
	}
	home, err := s.dispatchHome()
	if err != nil {
		s.Log.Warn("the Dispatch home is not available, using your workspace", "error", err)
		return personalWorkspace(user)
	}
	dir, why, err := home.DefaultAgentFolder(s.defaultAgentDir(ctx), label, time.Now())
	if why != "" {
		s.Log.Warn("agent folder", "why", why)
	}
	return dir, err
}

// GET /api/v1/agents/location: what an agent started by itself would use now, for Preferences.
func (s *Server) handleAgentLocation(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	out := map[string]any{"editable": isThisMachine(user), "chosen": s.defaultAgentDir(r.Context())}
	if h, err := dispatchhome.Resolve(); err == nil {
		out["home"] = h.Root
		out["fallback"] = h.DefaultAgent()
	}
	if chosen, _ := out["chosen"].(string); chosen != "" {
		if why := dispatchhome.RefusedForAgent(chosen); why != "" {
			out["problem"] = why
		} else if st, err := os.Stat(chosen); err != nil || !st.IsDir() {
			out["problem"] = "that folder does not exist"
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// PUT /api/v1/agents/location {"dir": "..."}: set it, or clear it with "". Only the person at the Mac, and only to
// a folder that is fit to work in: a default the guard would refuse every time is a setting that does nothing.
func (s *Server) handleAgentLocationSet(w http.ResponseWriter, r *http.Request) {
	if !isThisMachine(userFrom(r.Context())) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Only the person at this Mac can change where agents run.", nil)
		return
	}
	var body struct {
		Dir string `json:"dir"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	dir := strings.TrimSpace(body.Dir)
	if dir != "" {
		if why := dispatchhome.RefusedForAgent(dir); why != "" {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Agents cannot run there: "+why+".", nil)
			return
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That folder does not exist.", nil)
			return
		}
	}
	if err := s.Store.SetPreference(r.Context(), defaultAgentDirKey, `"`+strings.ReplaceAll(dir, `"`, ``)+`"`); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not save that.", err)
		return
	}
	s.handleAgentLocation(w, r)
}

// firstLine is a short label for a task folder: the first non-empty line of a prompt, capped.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			if len(t) > 80 {
				t = t[:80]
			}
			return t
		}
	}
	return ""
}
