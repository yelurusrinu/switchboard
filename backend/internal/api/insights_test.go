package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/costs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

// The side panel reads jcode's state directory. These tests point the server at
// a temporary one, so they prove the wiring without depending on this machine's
// real ~/.jcode, which differs per developer and changes while tests run.

func writeFixture(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInsightsRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)
	// The panel exposes the agent's plan and the project's memories, which are
	// as sensitive as the transcript itself.
	// The file list is the same: it names every path in the project.
	for _, path := range []string{
		"/api/v1/sessions/s1/insights", "/api/v1/usage", "/api/v1/sessions/s1/files",
	} {
		res := do(handler, "GET", path, "", "")
		if res.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", path, res.Code)
		}
	}
}

// The composer's `@` mention needs the project's files, ranked by what has been
// typed. Anything outside the working directory is not the project's business.
func TestFilesEndpointListsProjectFiles(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	project := t.TempDir()
	writeFixture(t, filepath.Join(project, "main.go"), "package main")
	writeFixture(t, filepath.Join(project, "web", "src", "api.ts"), "export {}")
	// A dependency tree is never what `@` means.
	writeFixture(t, filepath.Join(project, "node_modules", "dep", "index.js"), "")

	root := insights.Root{Dir: t.TempDir()}
	server.InsightsRoot = &root
	server.WorkingDirFor = func(context.Context, string) (string, error) { return project, nil }

	var body struct {
		Items []insights.ProjectFile `json:"items"`
	}

	res := do(handler, "GET", "/api/v1/sessions/s1/files", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, file := range body.Items {
		seen[file.Path] = true
	}
	if !seen["main.go"] || !seen["web/src/api.ts"] {
		t.Fatalf("project files missing: %+v", body.Items)
	}
	if seen["node_modules/dep/index.js"] {
		t.Fatalf("dependency files must not be offered: %+v", body.Items)
	}

	// Typing filters, which is what makes the picker usable in a real project.
	res = do(handler, "GET", "/api/v1/sessions/s1/files?q=api", token, "")
	body.Items = nil
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].Path != "web/src/api.ts" {
		t.Fatalf("query did not filter: %+v", body.Items)
	}
}

// A session the Manager cannot place has no files, which is an empty list and
// not a failure: the composer must stay usable.
func TestFilesEndpointWithoutWorkingDirIsEmpty(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	root := insights.Root{Dir: t.TempDir()}
	server.InsightsRoot = &root
	server.WorkingDirFor = func(context.Context, string) (string, error) { return "", nil }

	res := do(handler, "GET", "/api/v1/sessions/s1/files", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	// Explicitly `[]`, never `null`: the picker maps over this.
	if got := res.Body.String(); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("body = %s, want an empty items array", got)
	}
}

func TestInsightsReturnsTodosAndMemories(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	// No jcode in this test, so the directory is supplied directly rather than
	// resolved by attaching to a session.
	server.WorkingDirFor = func(context.Context, string) (string, error) {
		return "/work/project", nil
	}

	writeFixture(t, filepath.Join(dir, "todos", "s1.json"),
		`[{"id":"1","content":"Ship it","status":"in_progress","priority":"high"}]`)
	writeFixture(t, filepath.Join(dir, "todos", "s1-plan.json"),
		`{"user_intention":"Add a panel","understands_user_intent":"clear"}`)
	writeFixture(t, filepath.Join(dir, "memory", "projects", "p.json"),
		`{"memories":{"m1":{"id":"m1","category":"fact","content":"Built in /work/project","active":true}}}`)

	res := do(handler, "GET", "/api/v1/sessions/s1/insights", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body sessionInsights
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Todos.Total != 1 || body.Todos.Items[0].Content != "Ship it" {
		t.Fatalf("todos = %+v", body.Todos)
	}
	if body.Todos.Plan == nil || body.Todos.Plan.UserIntention != "Add a panel" {
		t.Fatalf("plan = %+v", body.Todos.Plan)
	}
	if body.Memory.Total != 1 {
		t.Fatalf("memory = %+v", body.Memory)
	}
	// No watcher, so there is no token usage to report. The panel must still
	// return the rest rather than failing as a whole.
	if body.Context != nil {
		t.Fatalf("context = %+v, want nil without an open session", body.Context)
	}
}

// A session with nothing recorded is the common case, and it must read as empty
// sections rather than a 404 that hides the panel entirely.
func TestInsightsForUnknownSessionIsEmptyNotAnError(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	root := insights.Root{Dir: t.TempDir()}
	server.InsightsRoot = &root
	server.WorkingDirFor = func(context.Context, string) (string, error) { return "", nil }

	res := do(handler, "GET", "/api/v1/sessions/nothing_here/insights", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body sessionInsights
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Todos.Items) != 0 || len(body.Memory.Items) != 0 {
		t.Fatalf("expected empty sections, got %+v", body)
	}
}

// A session id becomes a filename on the way to the todos directory, so a
// traversal attempt must not read anything outside it.
func TestInsightsRejectsTraversalInSessionID(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	server.WorkingDirFor = func(context.Context, string) (string, error) { return "", nil }
	writeFixture(t, filepath.Join(dir, "secret.json"), `[{"id":"1","content":"leak","status":"x","priority":"y"}]`)

	res := do(handler, "GET", "/api/v1/sessions/..%2Fsecret/insights", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}
	var body sessionInsights
	_ = json.Unmarshal(res.Body.Bytes(), &body)
	if len(body.Todos.Items) != 0 {
		t.Fatalf("traversal read %+v", body.Todos.Items)
	}
}

// jcode may be missing or the provider unreachable. Neither is a Manager error,
// and neither may be rendered as "zero allowance used".
func TestUsageReportsUnavailableRatherThanFailing(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	// A binary that does not exist stands in for jcode being absent.
	server.Usage = insights.NewUsageFetcher("definitely-not-a-real-binary-xyz")

	res := do(handler, "GET", "/api/v1/usage", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Providers []insights.ProviderUsage `json:"providers"`
		Error     string                   `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error == "" {
		t.Fatal("expected the response to say limits are unavailable")
	}
	if len(body.Providers) != 0 {
		t.Fatalf("providers = %+v, want none", body.Providers)
	}
}

func TestSkillFileServesOnlyDiscoveredSkills(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "hello")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	_ = os.WriteFile(skillPath, []byte("---\nname: hello\ndescription: says hi\n---\nbody text"), 0o644)
	secret := filepath.Join(root, "secret.txt")
	_ = os.WriteFile(secret, []byte("SECRET"), 0o600)
	srv.InsightsRoot = &insights.Root{Dir: root, Home: t.TempDir()}

	res := do(handler, "GET", "/api/v1/skills/file?path="+url.QueryEscape(skillPath), token, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "body text") {
		t.Fatalf("discovered skill not served: %d %s", res.Code, res.Body.String())
	}
	res = do(handler, "GET", "/api/v1/skills/file?path="+url.QueryEscape(secret), token, "")
	if res.Code != http.StatusNotFound || strings.Contains(res.Body.String(), "SECRET") {
		t.Fatalf("an arbitrary file was served: %d %s", res.Code, res.Body.String())
	}
}

func TestLibrarySkillsGroupedAndPaginated(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := t.TempDir()
	for i := 0; i < 25; i++ {
		dir := filepath.Join(root, "skills", fmt.Sprintf("s%02d", i))
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(fmt.Sprintf("---\nname: s%02d\ndescription: d\n---\n", i)), 0o644)
	}
	srv.InsightsRoot = &insights.Root{Dir: root, Home: t.TempDir()}

	var first struct {
		Groups []struct {
			Folder string
			Total  int
			Items  []struct{ Name string }
		}
		Total int
	}
	res := do(handler, "GET", "/api/v1/library/skills", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &first)
	if len(first.Groups) != 1 || first.Groups[0].Total != 25 || len(first.Groups[0].Items) != 20 {
		t.Fatalf("first page wrong: %+v", first)
	}
	var more struct {
		Groups []struct{ Items []struct{ Name string } }
	}
	res = do(handler, "GET", "/api/v1/library/skills?group="+url.QueryEscape(first.Groups[0].Folder)+"&offset=20", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &more)
	if len(more.Groups) != 1 || len(more.Groups[0].Items) != 5 || more.Groups[0].Items[0].Name != "s20" {
		t.Fatalf("second page wrong: %+v", more)
	}
}

// S3: the published window replaces the observed peak only when the session
// has never held more than it; an unknown model keeps the observed peak.
func TestApplyPublishedWindow(t *testing.T) {
	table := map[string]costs.Price{"claude-opus-5": {MaxInput: 1_000_000}, "tiny": {MaxInput: 100}}
	c := &sessionContext{Model: "claude-opus-5[1m]", WindowTokens: 800_000, WindowSource: "observed"}
	applyPublishedWindow(c, table)
	if c.WindowTokens != 1_000_000 || c.WindowSource != "published" {
		t.Fatalf("published not applied: %+v", c)
	}
	c = &sessionContext{Model: "tiny", WindowTokens: 5000, WindowSource: "observed"}
	applyPublishedWindow(c, table)
	if c.WindowSource != "observed" || c.WindowTokens != 5000 {
		t.Fatalf("a table smaller than the evidence must not win: %+v", c)
	}
	c = &sessionContext{Model: "unknown", WindowTokens: 10, WindowSource: "observed"}
	applyPublishedWindow(c, table)
	if c.WindowSource != "observed" {
		t.Fatalf("unknown model changed: %+v", c)
	}
}
