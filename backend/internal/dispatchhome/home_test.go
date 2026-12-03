package dispatchhome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tempHome(t *testing.T) Home {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := Home{Root: filepath.Join(root, ".dispatch")}
	if err := h.Ensure(); err != nil {
		t.Fatal(err)
	}
	return h
}

func realHome(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		return resolved
	}
	return home
}

func TestResolvePrefersTheEnvironmentAndNeverAcceptsTheRootOfTheDisk(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DISPATCH_HOME", dir)
	h, err := Resolve()
	if err != nil || h.Root != filepath.Clean(dir) {
		t.Fatalf("Resolve = %q %v, want %q", h.Root, err, dir)
	}
	for _, bad := range []string{"/", "relative/path", ".", "  /  "} {
		t.Setenv("DISPATCH_HOME", bad)
		if h, err := Resolve(); err == nil {
			t.Errorf("DISPATCH_HOME=%q was accepted as %q", bad, h.Root)
		}
	}
	t.Setenv("DISPATCH_HOME", "")
	h, err = Resolve()
	home, _ := os.UserHomeDir()
	if err != nil || h.Root != filepath.Join(home, ".dispatch") {
		t.Fatalf("default = %q %v", h.Root, err)
	}
}

func TestEnsureBuildsTheWholeLayoutPrivatelyAndNeverOverwrites(t *testing.T) {
	h := tempHome(t)
	for _, d := range []string{h.LocalTrust(), h.Pet(), h.PetFiles(), h.Artifacts(), h.Knowledge(), h.Memory(), h.Data(), h.Logs(), h.Cache(), h.Inbox()} {
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() {
			t.Fatalf("%s missing", d)
		}
		if st.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v, want 0700: it is one person's memory", d, st.Mode().Perm())
		}
	}
	for _, f := range []string{"README.md", "home.json"} {
		if _, err := os.Stat(filepath.Join(h.Root, f)); err != nil {
			t.Fatalf("%s missing", f)
		}
	}
	// A second Ensure leaves what is there alone, including a file the person edited.
	custom := "my own notes\n"
	if err := os.WriteFile(filepath.Join(h.Root, "README.md"), []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(h.Pet(), "files", "keep.txt")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.Ensure(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Root, "README.md")); string(b) != custom {
		t.Fatal("Ensure overwrote an edited README")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("Ensure removed a file")
	}
}

// THE bug: an agent started at "/" (or anywhere that is not work).
func TestAnAgentIsNeverStartedWhereItMustNotBe(t *testing.T) {
	home := realHome(t)
	for _, c := range []struct{ dir, why string }{
		{"/", "root"},
		{"", "no folder"},
		{"   ", "no folder"},
		{"/etc", "system"},
		{"/etc/ssh", "system"},
		{"/usr/local", "system"},
		{"/System/Library", "system"},
		{"/Applications", "system"},
		{"/Library/Preferences", "system"},
		{filepath.Dir(home), "all users"},
		{home, "whole home"},
		{filepath.Join(home, ".ssh"), "secrets"},
		{filepath.Join(home, ".jcode"), "secrets"},
		{filepath.Join(home, ".jcode", "assistant"), "secrets"},
		{filepath.Join(home, ".aws"), "secrets"},
		{filepath.Join(home, "Library", "Keychains"), "secrets"},
	} {
		if RefusedForAgent(c.dir) == "" {
			t.Errorf("an agent may start in %q (%s)", c.dir, c.why)
		}
	}
	// The temp folder is fine wherever it lives, even when that is under a settings folder (it is ~/.jcode/scratch
	// on this machine), but the rest of that settings folder is not.
	if why := RefusedForAgent(filepath.Join(os.TempDir(), "agent-scratch")); why != "" {
		t.Errorf("a folder in the temp directory %q was refused: %s", os.TempDir(), why)
	}
	// And the ordinary places are fine, including temp and a project inside the home.
	for _, ok := range []string{os.TempDir(), "/tmp", filepath.Join(home, "Data", "Projects", "x"), filepath.Join(home, "workspaces", "me"), filepath.Join(home, ".dispatch", "local-trust")} {
		if why := RefusedForAgent(ok); why != "" {
			t.Errorf("%q was refused: %s", ok, why)
		}
	}
}

func TestASymlinkIntoASystemFolderIsRefusedToo(t *testing.T) {
	link := filepath.Join(t.TempDir(), "innocent")
	if err := os.Symlink("/etc", link); err != nil {
		t.Skip("no symlinks")
	}
	if RefusedForAgent(link) == "" {
		t.Fatal("a symlink to /etc got past the guard")
	}
}

func TestDefaultAgentFolderUsesTheChosenFolderThenTheOneDefaultAgentFolder(t *testing.T) {
	h := tempHome(t)
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	chosen, _ := filepath.EvalSymlinks(t.TempDir())
	want := filepath.Join(h.Root, "workspaces", "default-agent")

	// 1. A good preference is used as it is, and nothing is created for the task.
	dir, why, err := h.DefaultAgentFolder(chosen, "ignored", now)
	if err != nil || why != "" || dir != chosen {
		t.Fatalf("chosen: %q %q %v", dir, why, err)
	}

	// 2. No preference: the one default-agent folder, whatever the task is called.
	dir, why, err = h.DefaultAgentFolder("", "HDFC ticket RITM7894491 / Ravi", now)
	if err != nil || why != "" {
		t.Fatalf("fallback: %v %q", err, why)
	}
	if dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("default-agent folder not a private directory: %v %v", st, err)
	}

	// 3. Another task: the same folder (one place for every default agent), not a new one.
	again, _, _ := h.DefaultAgentFolder("", "something else", now)
	if again != dir {
		t.Fatalf("a second default agent got another folder: %q vs %q", again, dir)
	}
	// And no more task folders are made under local-trust.
	if entries, _ := os.ReadDir(h.LocalTrust()); len(entries) != 0 {
		t.Fatalf("local-trust was added to: %v", entries)
	}

	// 4. A refused or missing preference falls back to it, says why, and is not an error.
	for _, bad := range []string{"/", "/etc", filepath.Join(chosen, "does-not-exist")} {
		got, why, err := h.DefaultAgentFolder(bad, "x", now)
		if err != nil || why == "" || got == bad || got != want {
			t.Errorf("preference %q: got %q why=%q err=%v", bad, got, why, err)
		}
	}
	// A preference that is a FILE is not a folder.
	file := filepath.Join(chosen, "f.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if got, why, _ := h.DefaultAgentFolder(file, "x", now); why == "" || got == file {
		t.Errorf("a file was accepted as the agent folder: %q", got)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"HDFC ticket RITM7894491, candidate RH654664 (Ravi)": "hdfc-ticket-ritm7894491-candidate-rh6546",
		"  ../../etc/passwd  ":                               "etc-passwd",
		"":                                                   "task",
		"!!!":                                                "task",
		strings.Repeat("a", 90):                              strings.Repeat("a", 40),
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsAny(Slug(in), "/\\.") {
			t.Errorf("Slug(%q) can escape a folder", in)
		}
	}
}

// The new-session box holds "/tmp" when no folder was chosen. On Windows that is not a folder, so it counts as none and
// the default agent folder is used instead of failing with "That directory does not exist".
func TestWindowsTmpPlaceholderIsNoFolder(t *testing.T) {
	for _, d := range []string{`\tmp`, `C:\tmp`, `c:\TMP`} {
		if refusedWindowsFolder(d) == "" {
			t.Errorf("%q should be treated as the placeholder", d)
		}
	}
	if refusedWindowsFolder(`C:\tmp\project`) != "" {
		t.Error("a folder under tmp is a real choice")
	}
}
