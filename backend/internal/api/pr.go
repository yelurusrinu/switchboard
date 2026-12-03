package api

/**
 * The pull request for a session's branch, for the context strip above the
 * message box (ROADMAP T7, question 24: `gh` when it is installed and signed
 * in, otherwise nothing; no new credential is stored).
 *
 * Cached per directory and branch for a minute: the strip asks on focus and
 * after every turn, and `gh` is a network round trip.
 */

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

type pullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	// open, draft, merged or closed.
	State string `json:"state"`
	// passing, failing, pending, or "" when the PR has no checks.
	Checks string `json:"checks,omitempty"`
}

type prCacheEntry struct {
	at time.Time
	pr *pullRequest
}

var prCache = struct {
	sync.Mutex
	m map[string]prCacheEntry
}{m: map[string]prCacheEntry{}}

const prCacheFor = time.Minute

// ghBinary finds gh even when the app was launched from Finder with a bare PATH.
var ghBinary = func() string {
	if p, err := exec.LookPath("gh"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh", "/usr/bin/gh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (s *Server) handleSessionPR(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dir, err := s.resolveWorkingDir(r.Context(), id)
	if err != nil || dir == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"pr": nil})
		return
	}
	status, err := insights.GitStatusFor(r.Context(), dir)
	if err != nil || status == nil || !status.Repository || status.Branch == "" || status.Detached {
		s.writeJSON(w, http.StatusOK, map[string]any{"pr": nil})
		return
	}
	pr := lookupPR(r.Context(), dir, status.Branch)
	s.writeJSON(w, http.StatusOK, map[string]any{"pr": pr, "branch": status.Branch})
}

func lookupPR(ctx context.Context, dir, branch string) *pullRequest {
	key := filepath.Clean(dir) + "#" + branch
	prCache.Lock()
	if e, ok := prCache.m[key]; ok && time.Since(e.at) < prCacheFor {
		prCache.Unlock()
		return e.pr
	}
	prCache.Unlock()

	pr := runGhPRView(ctx, dir, branch)

	prCache.Lock()
	prCache.m[key] = prCacheEntry{at: time.Now(), pr: pr}
	prCache.Unlock()
	return pr
}

func runGhPRView(ctx context.Context, dir, branch string) *pullRequest {
	gh := ghBinary()
	if gh == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "pr", "view", branch,
		"--json", "number,title,url,state,isDraft,statusCheckRollup")
	cmd.Dir = dir
	// gh prompts and pages otherwise; neither is possible here.
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_PAGER=cat", "NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		// No PR for this branch, not signed in, not a GitHub remote: all mean
		// "nothing to show", never an error in the strip.
		return nil
	}
	return parseGhPR(out)
}

func parseGhPR(out []byte) *pullRequest {
	var raw struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		URL     string `json:"url"`
		State   string `json:"state"`
		IsDraft bool   `json:"isDraft"`
		Checks  []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"` // StatusContext uses state
		} `json:"statusCheckRollup"`
	}
	if json.Unmarshal(out, &raw) != nil || raw.Number == 0 {
		return nil
	}
	pr := &pullRequest{Number: raw.Number, Title: raw.Title, URL: raw.URL, State: strings.ToLower(raw.State)}
	if raw.IsDraft && pr.State == "open" {
		pr.State = "draft"
	}
	failing, pending := false, false
	for _, c := range raw.Checks {
		conclusion := strings.ToUpper(c.Conclusion + c.State)
		switch {
		case strings.Contains(conclusion, "FAIL") || conclusion == "ERROR" || conclusion == "TIMED_OUT" ||
			conclusion == "CANCELLED" || conclusion == "ACTION_REQUIRED":
			failing = true
		case c.Status != "" && strings.ToUpper(c.Status) != "COMPLETED":
			pending = true
		case conclusion == "PENDING" || conclusion == "EXPECTED":
			pending = true
		}
	}
	switch {
	case len(raw.Checks) == 0:
	case failing:
		pr.Checks = "failing"
	case pending:
		pr.Checks = "pending"
	default:
		pr.Checks = "passing"
	}
	return pr
}
