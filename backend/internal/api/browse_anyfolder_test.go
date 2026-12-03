package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The desktop app (local trust) may pick ANY folder on the Mac; nobody else may.
 *
 * Local trust is one person on their own machine, who can open any folder in Finder. Confining where they could
 * start an agent to ~/workspaces/<id> made them copy their projects there. The same API on a shared server, for
 * an account with a token, for a paired phone and for a hand-over started on their behalf keeps its confinement.
 */

// localServer is a local-trust server with the workspace parent pointed at a temporary tree.
func localServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JCM_WORKSPACE_ROOT", parent)
	t.Setenv("JCM_SUPERADMIN_ROOT", "")
	return srv, srv.Routes(nil), parent
}

func listing(t *testing.T, h http.Handler, query string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/browse"+query, nil))
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestDesktopCanBrowseAnyFolderOnTheMachine(t *testing.T) {
	_, h, _ := localServer(t)
	elsewhere, _ := filepath.EvalSymlinks(t.TempDir()) // nowhere near the workspace parent
	if err := os.MkdirAll(filepath.Join(elsewhere, "my-project", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(elsewhere, "my-project", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	code, body := listing(t, h, "?path="+url.QueryEscape(elsewhere))
	if code != http.StatusOK {
		t.Fatalf("a folder outside the workspace was refused for the desktop user: %d %v", code, body)
	}
	if body["path"] != elsewhere {
		t.Fatalf("path = %v, want %s", body["path"], elsewhere)
	}
	// Into the project: it is marked as a repository, so the picker can say so.
	code, body = listing(t, h, "?path="+url.QueryEscape(filepath.Join(elsewhere, "my-project")))
	if code != http.StatusOK {
		t.Fatalf("inside the project: %d", code)
	}
	// Up is offered all the way (the machine's root is the top).
	if body["parent"] != elsewhere {
		t.Fatalf("parent = %v, want %s", body["parent"], elsewhere)
	}
	// And a system folder lists too: this is the machine, not a sandbox.
	if code, _ := listing(t, h, "?path=/usr"); code != http.StatusOK {
		t.Fatalf("/usr = %d", code)
	}
	// Hidden entries still stay out of the listing: ~/.ssh and ~/.jcode are not offered as places to work.
	items, _ := body["items"].([]any)
	for _, it := range items {
		if name, _ := it.(map[string]any)["name"].(string); strings.HasPrefix(name, ".") {
			t.Fatalf("a hidden entry was listed: %s", name)
		}
	}
}

func TestDesktopBrowseStartsAtHomeNotAtTheMachineRoot(t *testing.T) {
	_, h, _ := localServer(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	home, _ = filepath.EvalSymlinks(home)
	code, body := listing(t, h, "")
	if code != http.StatusOK || body["path"] != home {
		t.Fatalf("no path should start at the home folder: %d path=%v want %s", code, body["path"], home)
	}
	// The root is still the whole machine, so "up" from home goes on up.
	if body["root"] != "/" {
		t.Fatalf("root = %v, want /", body["root"])
	}
	if body["parent"] != filepath.Dir(home) {
		t.Fatalf("parent = %v, want %s", body["parent"], filepath.Dir(home))
	}
}

func TestDesktopCanStartASessionInAnyFolder(t *testing.T) {
	srv, h, _ := localServer(t)
	_ = srv
	elsewhere, _ := filepath.EvalSymlinks(t.TempDir())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/sessions", strings.NewReader(`{"workingDir":"`+elsewhere+`"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	// The test has no agent runtime, so a refusal about the PATH is what this must not say.
	if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "not available") {
		t.Fatalf("a session in a folder outside the workspace was refused for the desktop user: %s", rec.Body)
	}
}

// A paired phone is served as the person at the Mac, and must not get the whole disk with it.
func TestAPairedPhoneStaysInItsWorkspace(t *testing.T) {
	srv, _, parent := localServer(t)
	elsewhere, _ := filepath.EvalSymlinks(t.TempDir())
	app := srv.Routes(nil)
	phone := srv.DeviceHandler(app)

	p := srv.pairState()
	p.codes["c1"] = timeFuture()
	pair := httptest.NewRecorder()
	phone.ServeHTTP(pair, httptest.NewRequest("POST", "/api/v1/devices/pair", strings.NewReader(`{"code":"c1","name":"Phone"}`)))
	token := between(pair.Body.String(), `"token":"`, `"`)
	if token == "" {
		t.Fatalf("pairing failed: %s", pair.Body)
	}
	get := func(path string) (int, map[string]any) {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		phone.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	if code, _ := get("/api/v1/browse?path=" + url.QueryEscape(elsewhere)); code == http.StatusOK {
		t.Fatalf("a phone browsed a folder outside its workspace")
	}
	if code, _ := get("/api/v1/browse?path=/etc"); code == http.StatusOK {
		t.Fatalf("a phone browsed /etc")
	}
	code, body := get("/api/v1/browse")
	if code != http.StatusOK {
		t.Fatalf("a phone cannot browse its own workspace: %d", code)
	}
	root, _ := body["root"].(string)
	if filepath.Dir(root) != parent {
		t.Fatalf("the phone's root = %q, want a directory under %q", root, parent)
	}
	// The Mac itself, in the same server, still gets the machine.
	if code, _ := listing(t, app, "?path="+url.QueryEscape(elsewhere)); code != http.StatusOK {
		t.Fatalf("the desktop lost its reach because a phone is paired: %d", code)
	}
}

// Accounts with a token (a shared server) are unchanged: their own workspace, and nothing else.
func TestAccountsWithTokensAreStillConfined(t *testing.T) {
	srv, handler := newTestServer(t) // not local trust
	token := adminToken(t, srv)
	root := browseIn(t, srv, token)
	elsewhere, _ := filepath.EvalSymlinks(t.TempDir())
	for _, path := range []string{elsewhere, "/etc", "/", filepath.Dir(root)} {
		if res, _ := browse(t, handler, token, path); res.StatusCode == http.StatusOK {
			t.Errorf("an account browsed %q outside its workspace", path)
		}
	}
	u := userForToken(t, srv, token)
	if got, _ := workspaceFor(u); filepath.Dir(got) != filepath.Dir(root) {
		t.Fatalf("workspace = %q", got)
	}
}

// A hand-over that starts a NEW agent runs it in your own workspace, never in "/" now that browsing may cover it.
func TestHandoverAgentStartsInTheWorkspaceNotTheMachineRoot(t *testing.T) {
	_, _, parent := localServer(t)
	got, err := personalWorkspace(localUser())
	if err != nil {
		t.Fatal(err)
	}
	if got == "/" || filepath.Dir(got) != parent {
		t.Fatalf("personal workspace = %q, want a directory under %q", got, parent)
	}
	if root, _ := workspaceFor(localUser()); root != "/" {
		t.Fatalf("the desktop's browse root = %q, want /", root)
	}
}

func TestPathWithin(t *testing.T) {
	for _, c := range []struct {
		root, path string
		in         bool
	}{
		{"/", "/", true},
		{"/", "/Users/x", true},
		{"/", "/etc", true},
		{"/a/b", "/a/b", true},
		{"/a/b", "/a/b/c", true},
		{"/a/b", "/a/bc", false}, // a sibling that merely starts with the same letters
		{"/a/b", "/a", false},
		{"/a/b", "/", false},
		{"/a/b/", "/a/b/c", true},
	} {
		if got := pathWithin(c.root, c.path); got != c.in {
			t.Errorf("pathWithin(%q, %q) = %v, want %v", c.root, c.path, got, c.in)
		}
	}
}

func TestStartingFolder(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}
	if got := startingFolder(localUser(), "/"); got != home {
		t.Fatalf("desktop at / starts at %q, want %q", got, home)
	}
	phone := localUser()
	phone.ViaPhone = true
	if got := startingFolder(phone, "/x/y"); got != "/x/y" {
		t.Fatalf("a phone's start = %q", got)
	}
	other := &store.User{ID: "usr_1", Name: "A", Role: store.RoleDeveloper}
	if got := startingFolder(other, "/ws/a"); got != "/ws/a" {
		t.Fatalf("an account's start = %q", got)
	}
}

// THE path that matters: a hand-over with no agent named starts a new one. With browsing now covering the whole
// machine for the desktop user, "the workspace" must not quietly become "/", or every hand-over from the pet would
// start an agent at the root of the disk.
func TestHandoverStartsItsAgentInTheDispatchHomeNotAtTheRootOfTheDisk(t *testing.T) {
	srv, h, rig := newHandoverRig(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JCM_WORKSPACE_ROOT", parent)
	t.Setenv("JCM_SUPERADMIN_ROOT", "")
	srv.LocalTrust = true

	res := do(h, "POST", "/api/v1/tools/inbox_handover", "", `{"args":{"id":"github-77","instruction":"Review this PR."}}`)
	if res.Code != http.StatusOK || len(rig.started) != 1 {
		t.Fatalf("%d started=%v %s", res.Code, rig.started, res.Body)
	}
	dir := strings.SplitN(rig.started[0], "|", 2)[0]
	if dir == "/" || dir == "" {
		t.Fatalf("the new agent was started in %q, the root of the disk", dir)
	}
	// The one default-agent folder of the Dispatch home, shared by every default agent. Not the workspace parent any more.
	want := filepath.Join(os.Getenv("DISPATCH_HOME"), "workspaces", "default-agent")
	if dir != want {
		t.Fatalf("the new agent was started in %q, want %q", dir, want)
	}
	if strings.HasPrefix(dir, parent) {
		t.Fatalf("the new agent was started in the old workspace %q", dir)
	}
}

// A new folder with no parent goes where the picker is showing (your home), not into the machine root. On Windows that
// root is C:\, which is where it was being made.
func TestDesktopNewFolderWithNoParentIsMadeInHome(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_, h, _ := localServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/folders", strings.NewReader(`{"name":"made-here"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if st, err := os.Stat(filepath.Join(home, "made-here")); err != nil || !st.IsDir() {
		t.Fatalf("the folder should be in the home folder: %v", err)
	}
}
