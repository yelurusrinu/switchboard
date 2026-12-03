package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

/*
 * The git endpoints.
 *
 * A real repository rather than a fixture, because what these have to survive
 * is git's actual behaviour, and because the interesting cases are the ones
 * where there is no repository at all — sessions run in /tmp as often as in a
 * checkout.
 */

func gitRepoFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "."},
	} {
		if args[0] == "add" {
			if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("first\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := exec.Command("git", "commit", "-qm", "first")
	commit.Dir = dir
	commit.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	return dir
}

func TestGitEndpointReportsWhatChanged(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := gitRepoFixture(t)
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", "/api/v1/sessions/s1/git", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body insights.GitStatus
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Repository || body.Branch != "main" {
		t.Fatalf("body = %+v", body)
	}
	if len(body.Files) != 1 || body.Files[0].Path != "tracked.txt" {
		t.Fatalf("files = %+v", body.Files)
	}
}

/*
 * A session outside a repository answers "no repository", not an error.
 *
 * The panel sits beside the transcript and must never be the reason a session
 * cannot be read, and running in /tmp is ordinary rather than a fault.
 */
func TestGitEndpointOnASessionWithNoRepository(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	server.WorkingDirFor = func(context.Context, string) (string, error) { return t.TempDir(), nil }

	res := do(handler, "GET", "/api/v1/sessions/s1/git", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), `"repository":false`) {
		t.Fatalf("body = %s", res.Body.String())
	}
	// Never null: the UI maps over this.
	if !strings.Contains(res.Body.String(), `"files":[]`) {
		t.Fatalf("files must be an empty array: %s", res.Body.String())
	}
}

// A session whose directory cannot be resolved is the same shape of answer.
func TestGitEndpointWhenTheDirectoryCannotBeResolved(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	server.WorkingDirFor = func(context.Context, string) (string, error) {
		return "", context.DeadlineExceeded
	}

	res := do(handler, "GET", "/api/v1/sessions/s1/git", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with an empty report: %s", res.Code, res.Body.String())
	}
}

func TestGitDiffEndpointReturnsTheDiff(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := gitRepoFixture(t)
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", "/api/v1/sessions/s1/git/diff?path=tracked.txt", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Path string `json:"path"`
		Diff string `json:"diff"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Diff, "-first") || !strings.Contains(body.Diff, "+edited") {
		t.Fatalf("diff = %q", body.Diff)
	}
}

/*
 * A path from a client cannot reach outside the session's directory.
 *
 * This is the one route here that takes a path, so it is the one that has to
 * refuse a traversal. Refused as a bad request rather than a 404, because the
 * two mean different things and only this one is worth logging.
 */
func TestGitDiffEndpointRefusesToLeaveTheSessionDirectory(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := gitRepoFixture(t)
	server.WorkingDirFor = func(context.Context, string) (string, error) { return dir, nil }

	// A file that exists and is definitely not the session's business.
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("private\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"../secret.txt", "../../etc/passwd", "/etc/passwd"} {
		res := do(handler, "GET", "/api/v1/sessions/s1/git/diff?path="+url.QueryEscape(path), token, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("diff for %q = %d, want 400: %s", path, res.Code, res.Body.String())
		}
		if strings.Contains(res.Body.String(), "private") {
			t.Fatalf("a file outside the session leaked: %s", res.Body.String())
		}
	}
}

func TestGitDiffEndpointNeedsAPath(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	server.WorkingDirFor = func(context.Context, string) (string, error) { return t.TempDir(), nil }

	res := do(handler, "GET", "/api/v1/sessions/s1/git/diff", token, "")
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.Code)
	}
}

// Reading what a session changed is still reading a session.
func TestGitEndpointsRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	for _, path := range []string{
		"/api/v1/sessions/s1/git",
		"/api/v1/sessions/s1/git/diff?path=a.txt",
	} {
		if res := do(handler, "GET", path, "", ""); res.Code != http.StatusUnauthorized {
			t.Fatalf("%s = %d, want 401", path, res.Code)
		}
	}
}

/*
 * A subprocess runtime's session knows where it runs, and the panel has to ask
 * it.
 *
 * resolveWorkingDir asked jcode and nobody else, so a Claude Code or Codex
 * session resolved to nothing: jcode has never heard of those ids. Everything
 * keyed on the directory then answered emptily and looked like a fact --
 * "not a git repository" for a session running inside a real checkout, and no
 * project memories at all. Two runtimes silently lost two panels.
 *
 * WorkingDirFor is deliberately NOT set here: it is the test override that
 * short-circuits the very lookup being tested, and setting it would have made
 * this pass against the broken resolver.
 */
func TestGitEndpointResolvesASubprocessRuntimesDirectory(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := gitRepoFixture(t)

	codexID := "codex-in-a-repo"
	server.codex().Adopt(codexID, dir, "", time.Now())

	res := do(handler, "GET", "/api/v1/sessions/"+codexID+"/git", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body insights.GitStatus
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Repository {
		t.Fatal("a Codex session inside a git repository reported no repository")
	}
	if body.Branch != "main" {
		t.Fatalf("branch = %q, want main", body.Branch)
	}
}
