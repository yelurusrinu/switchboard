package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Browsing for a folder, and cloning into one.
 *
 * The rooting is the whole of the security here, so that is what these test.
 * The Manager runs as a unix user with access to that user's entire home:
 * ~/.jcode/auth.json holds provider credentials, ~/.ssh holds keys, and the
 * Manager's own database sits under ~/.config. An unrooted browse endpoint is
 * a file explorer for all of it.
 */

/**
 * browseIn points the workspace parent at a temporary tree, and returns the
 * workspace the given account will actually be given.
 *
 * The parent is not what anyone browses: each account gets its own directory
 * beneath it, which is the point of the per-user rooting. Tests need the inner
 * path, or they populate a directory nobody can see.
 */
func browseIn(t *testing.T, srv *Server, token string) string {
	t.Helper()
	parent := t.TempDir()
	// Resolved, because macOS /var is a symlink to /private/var and the
	// handler compares resolved paths: an unresolved root would make every
	// assertion here pass or fail for the wrong reason.
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JCM_WORKSPACE_ROOT", resolved)

	user := userForToken(t, srv, token)
	workspace, err := workspaceFor(user)
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

// userForToken finds the account a test token belongs to.
func userForToken(t *testing.T, srv *Server, token string) *store.User {
	t.Helper()
	user, err := srv.Store.UserByToken(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func browse(t *testing.T, handler http.Handler, token, path string) (*http.Response, map[string]any) {
	t.Helper()
	target := "/api/v1/browse"
	if path != "" {
		target += "?path=" + url.QueryEscape(path)
	}
	res := do(handler, "GET", target, token, "")
	var body map[string]any
	if res.Body.Len() > 0 {
		_ = json.Unmarshal(res.Body.Bytes(), &body)
	}
	return res.Result(), body
}

func TestBrowseListsDirectories(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	for _, dir := range []string{"alpha", "beta", filepath.Join("alpha", "nested")} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A file, which must not be listed: a file cannot be a working directory.
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// And a dot directory, which is configuration rather than work. ~/.ssh and
	// ~/.jcode are both this shape.
	if err := os.MkdirAll(filepath.Join(root, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, body := browse(t, handler, token, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}

	names := entryNames(body)
	if len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Fatalf("entries = %v, want the two directories in order", names)
	}
	// At the root there is nowhere up to go.
	if body["parent"] != "" {
		t.Errorf("parent at the root = %v, want empty", body["parent"])
	}
}

/**
 * A git working tree is marked, because that is almost always the target.
 */
func TestBrowseMarksRepositories(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	if err := os.MkdirAll(filepath.Join(root, "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, body := browse(t, handler, token, "")
	repos := map[string]bool{}
	for _, item := range body["items"].([]any) {
		entry := item.(map[string]any)
		repos[entry["name"].(string)] = entry["isRepo"].(bool)
	}
	if !repos["repo"] {
		t.Error("a directory with .git should be marked as a repository")
	}
	if repos["plain"] {
		t.Error("a directory without .git must not be marked as a repository")
	}
}

/**
 * Nothing outside the root, however it is asked for.
 *
 * Each of these is a way out of a rooted tree that a prefix check on the
 * requested string would miss.
 */
func TestBrowseRefusesToLeaveTheRoot(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A symlink inside the root pointing out of it: the interesting case, and
	// the reason the check runs on the resolved path rather than the requested
	// one.
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"..",
		filepath.Join(root, ".."),
		filepath.Join(root, "..", ".."),
		outside,
		"/etc",
		filepath.Join(root, "escape"),
		filepath.Join(root, "..", filepath.Base(outside)),
	} {
		res, _ := browse(t, handler, token, path)
		if res.StatusCode == http.StatusOK {
			t.Errorf("browsing %q was allowed; it is outside the root", path)
		}
	}
}

/**
 * Going up stops at the root.
 *
 * The parent is what the UI offers as an "up" control, so a parent outside the
 * root would be a door out of the tree one click at a time.
 */
func TestBrowseParentStaysInsideTheRoot(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	if err := os.MkdirAll(filepath.Join(root, "alpha", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, body := browse(t, handler, token, filepath.Join(root, "alpha", "nested"))
	if body["parent"] != filepath.Join(root, "alpha") {
		t.Errorf("parent = %v, want the directory above", body["parent"])
	}

	_, atRoot := browse(t, handler, token, root)
	if atRoot["parent"] != "" {
		t.Errorf("parent at the root = %v; up must stop here", atRoot["parent"])
	}
}

/**
 * An operator cannot browse.
 *
 * The endpoint discloses what is on the machine and its sibling puts files on
 * it, which is a developer's privilege.
 */
func TestBrowseIsRefusedForReadOnlyAccounts(t *testing.T) {
	srv, handler := newTestServer(t)

	_, opToken, err := srv.Store.CreateUser(t.Context(), "an-operator", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	browseIn(t, srv, opToken)
	res, _ := browse(t, handler, opToken, "")
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("browse as an operator = %d, want 403", res.StatusCode)
	}
}

/**
 * Clone refuses everything that is not plainly a remote.
 *
 * `git clone` accepts local paths and `ext::` transports that execute a
 * command, so an unchecked URL here is remote code execution with extra steps.
 */
func TestCloneRefusesDangerousURLs(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	browseIn(t, srv, token)

	/**
	 * Refused *here*, before git is asked.
	 *
	 * Asserting the status alone proved nothing: modern git blocks `ext::`
	 * itself, so removing this check entirely still produced a 400 and the
	 * test still passed. Discovered by mutating the check away and watching
	 * nothing fail. What distinguishes the two is the message — ours names the
	 * rule, git's says "transport 'ext' not allowed" — so that is what is
	 * asserted.
	 *
	 * Relying on git's own refusal would be relying on a default that can be
	 * changed by a config file this process does not control.
	 */
	for _, body := range []string{
		`{"url":"ext::sh -c touch% /tmp/pwned"}`,
		`{"url":"/etc/passwd"}`,
		`{"url":"file:///etc"}`,
		`{"url":"../../../etc"}`,
	} {
		res := do(handler, "POST", "/api/v1/clone", token, body)
		if res.Code != http.StatusBadRequest {
			t.Errorf("clone %s = %d, want 400", body, res.Code)
			continue
		}
		if !strings.Contains(res.Body.String(), "https:// and ssh") {
			t.Errorf("clone %s was refused by git rather than by us: %s", body, res.Body.String())
		}
	}

	// An empty URL and a leading dash are refused by their own rules, with
	// their own messages.
	for _, body := range []string{
		`{"url":""}`,
		`{"url":"--upload-pack=touch /tmp/pwned"}`,
	} {
		if res := do(handler, "POST", "/api/v1/clone", token, body); res.Code != http.StatusBadRequest {
			t.Errorf("clone %s = %d, want 400", body, res.Code)
		}
	}
}

/**
 * A destination name is a name, not a path.
 *
 * "../x" would otherwise place the clone outside the root, which is the one
 * thing the rooting exists to prevent.
 */
func TestCloneRefusesPathsAsNames(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	browseIn(t, srv, token)

	for _, name := range []string{"../escape", "/absolute", "..", ".", "a/b"} {
		body, _ := json.Marshal(map[string]string{
			"url":  "https://example.com/repo.git",
			"name": name,
		})
		res := do(handler, "POST", "/api/v1/clone", token, string(body))
		if res.Code != http.StatusBadRequest {
			t.Errorf("clone into %q = %d, want 400", name, res.Code)
		}
	}
}

func TestCloneRefusesAnExistingFolder(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	if err := os.MkdirAll(filepath.Join(root, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	res := do(handler, "POST", "/api/v1/clone", token,
		`{"url":"https://example.com/repo.git","name":"taken"}`)
	if res.Code != http.StatusConflict {
		t.Errorf("cloning onto an existing folder = %d, want 409", res.Code)
	}
}

/**
 * The default directory name is derived the way git derives it.
 */
func TestRepoNameFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/org/repo.git": "repo",
		"https://github.com/org/repo":     "repo",
		"git@github.com:org/repo.git":     "repo",
		"ssh://git@host/org/repo.git":     "repo",
		"https://github.com/org/repo/":    "repo",
	}
	for in, want := range cases {
		if got := repoNameFromURL(in); got != want {
			t.Errorf("repoNameFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func entryNames(body map[string]any) []string {
	items, _ := body["items"].([]any)
	names := make([]string, 0, len(items))
	for _, item := range items {
		entry, _ := item.(map[string]any)
		if name, ok := entry["name"].(string); ok {
			names = append(names, name)
		}
	}
	return names
}

/**
 * Two accounts do not share a workspace.
 *
 * This is the question that started it: why could support@equal.in browse
 * everything? Because the root was the service user's home directory, which is
 * one shared tree holding everybody's work, plus ~/.ssh and a pile of customer
 * spreadsheets. Each account now gets its own directory under that parent.
 */
func TestEachAccountGetsItsOwnWorkspace(t *testing.T) {
	srv, handler := newTestServer(t)

	_, aliceToken, err := srv.Store.CreateUser(t.Context(), "alice", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	_, bobToken, err := srv.Store.CreateUser(t.Context(), "bob", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}

	aliceRoot := browseIn(t, srv, aliceToken)
	bobRoot, err := workspaceFor(userForToken(t, srv, bobToken))
	if err != nil {
		t.Fatal(err)
	}
	if aliceRoot == bobRoot {
		t.Fatalf("both accounts were given the same workspace: %s", aliceRoot)
	}

	if err := os.MkdirAll(filepath.Join(aliceRoot, "alice-work"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Alice sees her own folder.
	_, body := browse(t, handler, aliceToken, "")
	if !strings.Contains(mustJSON(t, body), "alice-work") {
		t.Errorf("alice cannot see her own directory: %v", body)
	}

	// Bob's listing is his own and does not contain it.
	_, bobBody := browse(t, handler, bobToken, "")
	if strings.Contains(mustJSON(t, bobBody), "alice-work") {
		t.Errorf("bob can see alice's work: %v", bobBody)
	}

	// And he cannot reach it by naming it outright.
	res, _ := browse(t, handler, bobToken, filepath.Join(aliceRoot, "alice-work"))
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("bob reached alice's directory by path: %d", res.StatusCode)
	}
}

/**
 * Creating a session is rooted too.
 *
 * The hole this closes: browse refused /etc while the create endpoint accepted
 * it and started an agent there. Confirmed against the deployed server before
 * the fix, which is why this test exists rather than a comment.
 */
func TestCreatingASessionStaysInsideTheWorkspace(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	for _, dir := range []string{"/etc", "/", os.TempDir()} {
		res := do(handler, "POST", "/api/v1/sessions", token,
			`{"workingDir":"`+dir+`"}`)
		if res.Code != http.StatusBadRequest {
			t.Errorf("a session in %s = %d, want 400", dir, res.Code)
		}
	}

	// A directory inside the workspace is not refused on these grounds. The
	// harness is absent in tests, so anything but a 400 about the path means
	// the check let it through.
	inside := filepath.Join(root, "project")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	res := do(handler, "POST", "/api/v1/sessions", token, `{"workingDir":"`+inside+`"}`)
	if res.Code == http.StatusBadRequest && strings.Contains(res.Body.String(), "not available") {
		t.Errorf("a directory inside the workspace was refused: %s", res.Body.String())
	}
}

// mustJSON re-encodes a decoded body for substring assertions.
func mustJSON(t *testing.T, body map[string]any) string {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

/**
 * Creating a folder, and not creating one anywhere else.
 *
 * The picker had browse and clone, which answer "work on something that
 * exists" and "fetch something from a remote". A fresh account's workspace is
 * empty, so there was nothing to browse and cloning was the only way to begin.
 */
func TestMakingAFolder(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	res := do(handler, "POST", "/api/v1/folders", token, `{"name":"scratch"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", res.Code, res.Body.String())
	}
	if info, err := os.Stat(filepath.Join(root, "scratch")); err != nil || !info.IsDir() {
		t.Fatalf("the folder is not on disk: %v", err)
	}

	// It shows up in the listing, so the picker can walk straight into it.
	_, body := browse(t, handler, token, "")
	if !strings.Contains(mustJSON(t, body), "scratch") {
		t.Errorf("the new folder is not listed: %v", body)
	}

	// Inside another folder, not only at the root.
	nested := do(handler, "POST", "/api/v1/folders", token,
		`{"parent":"`+filepath.Join(root, "scratch")+`","name":"inner"}`)
	if nested.Code != http.StatusOK {
		t.Errorf("nested create = %d: %s", nested.Code, nested.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "scratch", "inner")); err != nil {
		t.Errorf("the nested folder is not on disk: %v", err)
	}
}

/**
 * A name is a name, not a path.
 *
 * `../escape` would put the directory outside the workspace, and `a/b` would
 * create a tree where a folder was asked for. Refused rather than interpreted.
 */
func TestAFolderNameCannotEscape(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)

	for _, body := range []string{
		`{"name":"../escape"}`,
		`{"name":"a/b"}`,
		`{"name":".."}`,
		`{"name":"."}`,
		`{"name":"   "}`,
		`{"parent":"/etc","name":"x"}`,
		`{"parent":"` + filepath.Dir(root) + `","name":"sibling"}`,
	} {
		res := do(handler, "POST", "/api/v1/folders", token, body)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, res.Code)
		}
	}

	// And nothing was created outside the workspace by any of them.
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "sibling")); err == nil {
		t.Error("a folder was created outside the workspace")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape")); err == nil {
		t.Error("a folder escaped through ..")
	}
}

// Creating the same folder twice is a conflict, not a silent success: the
// second caller would otherwise think they had made an empty directory.
func TestAFolderCannotBeCreatedTwice(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	browseIn(t, srv, token)

	do(handler, "POST", "/api/v1/folders", token, `{"name":"once"}`)
	res := do(handler, "POST", "/api/v1/folders", token, `{"name":"once"}`)
	if res.Code != http.StatusConflict {
		t.Errorf("second create = %d, want 409: %s", res.Code, res.Body.String())
	}
}

/**
 * Project suggestions do not name other people's directories.
 *
 * A project is a directory the Manager has seen a session run in, recorded
 * once per path in a global table. Read whole, a brand-new developer's folder
 * suggestions included another account's checkout by its full path — seen on
 * the deployed server, which is what prompted this.
 */
func TestProjectSuggestionsStayInsideYourWorkspace(t *testing.T) {
	srv, handler := newTestServer(t)
	ctx := t.Context()

	_, aliceToken, err := srv.Store.CreateUser(ctx, "alice", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	_, bobToken, err := srv.Store.CreateUser(ctx, "bob", store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	aliceRoot := browseIn(t, srv, aliceToken)

	// A project inside Alice's workspace, and one outside anybody's.
	if _, err := srv.Store.UpsertProject(ctx, store.Project{
		ServerID: "local", Name: "alice-work", Path: filepath.Join(aliceRoot, "alice-work"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Store.UpsertProject(ctx, store.Project{
		ServerID: "local", Name: "elsewhere", Path: "/srv/somewhere-else",
	}); err != nil {
		t.Fatal(err)
	}

	alice := do(handler, "GET", "/api/v1/projects", aliceToken, "")
	if !strings.Contains(alice.Body.String(), "alice-work") {
		t.Errorf("alice cannot see her own project: %s", alice.Body.String())
	}
	if strings.Contains(alice.Body.String(), "somewhere-else") {
		t.Errorf("a project outside every workspace was offered: %s", alice.Body.String())
	}

	bob := do(handler, "GET", "/api/v1/projects", bobToken, "")
	if strings.Contains(bob.Body.String(), "alice-work") {
		t.Errorf("bob was offered alice's directory: %s", bob.Body.String())
	}

	// The super administrator still sees everything, so a stranded directory
	// can be found by whoever has to clean it up.
	_, superToken, err := srv.Store.CreateUser(ctx, "root", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	admin := do(handler, "GET", "/api/v1/projects", superToken, "")
	if !strings.Contains(admin.Body.String(), "somewhere-else") {
		t.Errorf("the super administrator cannot see everything: %s", admin.Body.String())
	}
}

/**
 * A symlinked path still counts as inside.
 *
 * Missed by the test above and caught by running it: on macOS /tmp is a link
 * to /private/tmp, so a workspace reported as /tmp/ws/alice held a project
 * recorded as /private/tmp/ws/alice/x. A plain string prefix said no, and the
 * owner's own directory disappeared from her suggestions — a privacy fix that
 * hid the wrong thing.
 */
func TestWithinRootFollowsSymlinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	inside := filepath.Join(real, "project")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	// Named through the link, recorded through the real path, and the reverse.
	if !withinRoot(link, inside) {
		t.Error("a project under the real path was rejected by a symlinked root")
	}
	if !withinRoot(real, filepath.Join(link, "project")) {
		t.Error("a project recorded through a symlink was rejected by the real root")
	}

	// And a sibling whose name merely starts the same way is still outside.
	if withinRoot(real, real+"-other/project") {
		t.Error("a sibling directory matched on a prefix")
	}
	// A path that no longer exists is still judged, not skipped.
	if withinRoot(real, "/somewhere/else") {
		t.Error("an unrelated path was treated as inside")
	}
}

// The in-app file selector: files are listed only when asked for, dot entries
// never, folders first; a chosen file is readable only inside the workspace.
func TestBrowseFilesAndReadFile(t *testing.T) {
	srv, handler := newTestServer(t)
	token := developerToken(t, srv, "fsel")
	ws := browseIn(t, srv, token)
	_ = os.MkdirAll(filepath.Join(ws, "proj"), 0o755)
	_ = os.WriteFile(filepath.Join(ws, "notes.md"), []byte("# hi"), 0o644)
	_ = os.WriteFile(filepath.Join(ws, ".secret"), []byte("x"), 0o644)
	_ = os.MkdirAll(filepath.Join(ws, ".hidden"), 0o755)
	_ = os.WriteFile(filepath.Join(ws, ".hidden", "a.md"), []byte("x"), 0o644)

	var out struct {
		Items []struct {
			Name string
			Dir  bool
			Size int64
		}
	}
	res := do(handler, "GET", "/api/v1/browse?path="+url.QueryEscape(ws), token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].Name != "proj" {
		t.Fatalf("without files=1 only folders: %+v", out.Items)
	}
	res = do(handler, "GET", "/api/v1/browse?files=1&path="+url.QueryEscape(ws), token, "")
	out.Items = nil
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if len(out.Items) != 2 || !out.Items[0].Dir || out.Items[1].Name != "notes.md" || out.Items[1].Size != 4 {
		t.Fatalf("with files=1: %+v", out.Items)
	}

	res = do(handler, "GET", "/api/v1/browse/file?path="+url.QueryEscape(filepath.Join(ws, "notes.md")), token, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"content":"# hi"`) {
		t.Fatalf("read: %d %s", res.Code, res.Body.String())
	}
	for _, bad := range []string{filepath.Join(ws, ".hidden", "a.md"), filepath.Join(ws, ".secret"), "/etc/hosts", filepath.Join(ws, "proj")} {
		res = do(handler, "GET", "/api/v1/browse/file?path="+url.QueryEscape(bad), token, "")
		if res.Code == http.StatusOK {
			t.Errorf("read %s should be refused", bad)
		}
	}
}
