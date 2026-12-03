package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * Checking for and installing jcode updates, from AI Providers.
 *
 * "Installed" is asked of the binary itself (`jcode version --json`), not
 * the version the bridge reported when the Manager connected, so a fresh
 * update shows at once. "Latest" is the newest GitHub release, cached for
 * an hour: the check runs whenever the page opens, and GitHub rate-limits
 * anonymous calls.
 *
 * Updating runs `jcode update`, jcode's own updater, so it installs the way
 * jcode means to be installed. Sessions already running keep their process;
 * new ones use the new binary.
 */

const jcodeReleasesURL = "https://api.github.com/repos/1jehuang/jcode/releases/latest"

type jcodeUpdateInfo struct {
	Installed  string `json:"installed,omitempty"`
	Latest     string `json:"latest,omitempty"`
	Available  bool   `json:"available"`
	ReleaseURL string `json:"releaseUrl,omitempty"`
	Published  string `json:"published,omitempty"`
	CheckedAt  string `json:"checkedAt"`
	Error      string `json:"error,omitempty"`
}

var (
	jcodeLatestMu    sync.Mutex
	jcodeLatestCache struct {
		at                  time.Time
		tag, url, published string
	}
	jcodeUpdating sync.Mutex
)

// installedJcodeVersion asks the binary on PATH for its version.
func installedJcodeVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, jcodeCommand(), "version", "--json").Output()
	if err != nil {
		return "", err
	}
	var v struct {
		Semver string `json:"semver"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Semver == "" {
		return "", errors.New("jcode did not report a version")
	}
	return v.Semver, nil
}

func latestJcodeRelease(ctx context.Context, force bool) (tag, url, published string, err error) {
	jcodeLatestMu.Lock()
	defer jcodeLatestMu.Unlock()
	if !force && time.Since(jcodeLatestCache.at) < time.Hour && jcodeLatestCache.tag != "" {
		return jcodeLatestCache.tag, jcodeLatestCache.url, jcodeLatestCache.published, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, jcodeReleasesURL, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("GitHub answered %d", res.StatusCode)
	}
	var rel struct {
		Tag       string `json:"tag_name"`
		URL       string `json:"html_url"`
		Published string `json:"published_at"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil {
		return "", "", "", err
	}
	jcodeLatestCache.at = time.Now()
	jcodeLatestCache.tag, jcodeLatestCache.url, jcodeLatestCache.published = rel.Tag, rel.URL, rel.Published
	return rel.Tag, rel.URL, rel.Published, nil
}

// newerVersion reports whether latest (v1.2.3) is above installed (1.2.3).
func newerVersion(latest, installed string) bool {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, " -+("); i >= 0 {
			v = v[:i]
		}
		var out []int
		for _, p := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	a, b := parse(latest), parse(installed)
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func (s *Server) jcodeUpdateInfo(ctx context.Context, force bool) jcodeUpdateInfo {
	info := jcodeUpdateInfo{CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	installed, err := installedJcodeVersion(ctx)
	if err != nil {
		info.Error = "jcode is not installed, or did not answer."
		return info
	}
	info.Installed = installed
	tag, url, published, err := latestJcodeRelease(ctx, force)
	if err != nil {
		info.Error = "Could not reach GitHub to check for a newer release."
		return info
	}
	info.Latest = strings.TrimPrefix(tag, "v")
	info.ReleaseURL = url
	info.Published = published
	info.Available = newerVersion(tag, installed)
	return info
}

// GET /api/v1/jcode/update[?force=1]
func (s *Server) handleJcodeUpdateCheck(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.jcodeUpdateInfo(r.Context(), r.URL.Query().Get("force") == "1"))
}

// POST /api/v1/jcode/update: run `jcode update`, then report the new version.
func (s *Server) handleJcodeUpdate(w http.ResponseWriter, r *http.Request) {
	if !jcodeUpdating.TryLock() {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "An update is already running.", nil)
		return
	}
	defer jcodeUpdating.Unlock()
	before, _ := installedJcodeVersion(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), installTimeout)
	defer cancel()
	s.Log.Info("updating jcode", "from", before)
	out, runErr := exec.CommandContext(ctx, jcodeCommand(), "update").CombinedOutput()
	after, _ := installedJcodeVersion(context.Background())
	body := map[string]any{"before": before, "after": after, "log": tailLines(string(out), 30), "updated": after != "" && after != before}
	if runErr != nil && after == before {
		body["error"] = fmt.Sprintf("The update did not finish: %v", runErr)
	}
	s.Log.Info("jcode update finished", "before", before, "after", after, "error", runErr)
	s.writeJSON(w, http.StatusOK, body)
}
