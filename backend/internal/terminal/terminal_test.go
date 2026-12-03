package terminal

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func pairAt(list []string, flag, a, b string) bool {
	for i := 0; i+2 < len(list); i++ {
		if list[i] == flag && list[i+1] == a && list[i+2] == b {
			return true
		}
	}
	return false
}

// The namespace a shell gets on the server: workspace writable, homes empty,
// and none of the credential directories an agent is given.
func TestBwrapArgsConfineToWorkspace(t *testing.T) {
	got := bwrapArgs("/srv/work/alice", "/srv/work/alice/repo", []string{"/bin/bash", "-l"})
	joined := strings.Join(got, " ")

	if !pairAt(got, "--bind", "/srv/work/alice", "/srv/work/alice") {
		t.Errorf("workspace not bound writable: %v", got)
	}
	for _, empty := range []string{"/home", "/root"} {
		if !strings.Contains(joined, "--tmpfs "+empty) {
			t.Errorf("%s is not replaced with an empty tmpfs", empty)
		}
	}
	for _, secret := range []string{".jcode", ".claude", ".codex", ".ssh"} {
		if strings.Contains(joined, secret) {
			t.Errorf("shell namespace exposes %s: %v", secret, got)
		}
	}
	if !strings.Contains(joined, "--unshare-pid") {
		t.Error("shell shares the Manager's PID namespace")
	}
	if got[len(got)-2] != "/bin/bash" || got[len(got)-1] != "-l" {
		t.Errorf("shell is not the command run: %v", got[len(got)-3:])
	}
}

func TestWithin(t *testing.T) {
	cases := map[string]bool{
		"/w":        true,
		"/w/a/b":    true,
		"/w-other":  false,
		"/":         false,
		"/w/../etc": false,
	}
	for path, want := range cases {
		if got := within("/w", filepath.Clean(path)); got != want {
			t.Errorf("within(/w, %s) = %v, want %v", path, got, want)
		}
	}
}

func TestCommandRefusesAFolderOutsideTheWorkspace(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "ws")
	other := filepath.Join(root, "other")
	_ = os.MkdirAll(ws, 0o755)
	_ = os.MkdirAll(other, 0o755)
	if _, _, _, err := Command(ws, other); err == nil {
		t.Fatal("a folder outside the workspace was accepted")
	}
	// A symlink inside the workspace pointing out of it is the same thing.
	link := filepath.Join(ws, "escape")
	_ = os.Symlink(other, link)
	if _, _, _, err := Command(ws, link); err == nil {
		t.Fatal("a symlink out of the workspace was accepted")
	}
}

func TestTheEnvironmentIsBuiltNotInherited(t *testing.T) {
	t.Setenv("JCM_SECRET_FOR_TEST", "hunter2")
	env := strings.Join(environment("/w", "/bin/bash"), "\n")
	if strings.Contains(env, "hunter2") {
		t.Fatal("the Manager's environment leaked into the shell")
	}
	if !strings.Contains(env, "HOME=/w") {
		t.Fatal("HOME is not the workspace")
	}
}

func TestSeatbeltProfileEscapesThePath(t *testing.T) {
	p := seatbeltProfile(`/Users/a"b`)
	if strings.Contains(p, `"/Users/a"b"`) {
		t.Fatal("a quote in the path ends the profile string")
	}
	if !strings.Contains(p, `(subpath "/Users/a\"b")`) {
		t.Fatalf("path not escaped: %s", p)
	}
}

func TestPolicyRefusesUnconfinedShellsOnAMultiUserServer(t *testing.T) {
	// Probe for real first, so the cached answer is restored afterwards rather
	// than left as the fake one for tests that run later.
	saved := Probe()
	probed = Confinement{Reason: "test: no sandbox"}
	defer func() { probed = saved }()

	if (Policy{SingleUser: false}).Status().Available {
		t.Fatal("a multi-user server offered a terminal with no sandbox")
	}
	if !(Policy{SingleUser: true}).Status().Available {
		t.Fatal("the desktop app refused an unconfined terminal it is allowed")
	}
}

/**
 * The real boundary, on whatever this test runs on.
 *
 * A shell is opened in a workspace, asked to read a file that sits beside the
 * workspace, and must fail; the same shell must still read and write inside.
 * Skips only when this machine has no sandbox at all, and says so.
 */
func TestConfinedShellCannotReadOutsideItsWorkspace(t *testing.T) {
	if c := Probe(); !c.Available {
		t.Skipf("no sandbox on this machine: %s", c.Reason)
	}
	// Under the home directory, where real workspaces live, so the deny rules
	// that matter (home directories) are the ones exercised.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	base, err := os.MkdirTemp(filepath.Join(home), ".jcm-term-test-")
	if err != nil {
		t.Skipf("cannot create a test folder in home: %v", err)
	}
	defer os.RemoveAll(base)
	ws := filepath.Join(base, "ws")
	_ = os.MkdirAll(ws, 0o755)
	secret := filepath.Join(base, "secret.txt")
	_ = os.WriteFile(secret, []byte("TOP-SECRET-VALUE"), 0o600)
	_ = os.WriteFile(filepath.Join(ws, "inside.txt"), []byte("INSIDE-VALUE"), 0o644)

	cmd, confined, _, err := Command(ws, ws)
	if err != nil || !confined {
		t.Fatalf("could not build a confined shell: %v (confined=%v)", err, confined)
	}
	// Run one script instead of an interactive session.
	cmd.Args = append(cmd.Args[:len(cmd.Args)-1],
		"-c", "cat "+secret+" 2>&1; echo ---; cat inside.txt; echo ok > written.txt; ls "+home+" 2>&1 | head -3")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("confined shell did not finish")
	}
	got := out.String()
	if strings.Contains(got, "TOP-SECRET-VALUE") {
		t.Fatalf("the shell read a file outside its workspace:\n%s", got)
	}
	if !strings.Contains(got, "INSIDE-VALUE") {
		t.Fatalf("the shell could not read its own workspace:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "written.txt")); strings.TrimSpace(string(b)) != "ok" {
		t.Fatalf("the shell could not write in its workspace:\n%s", got)
	}
	t.Logf("%s sandbox output:\n%s", runtime.GOOS, got)
}

// The session plumbing: output reaches a viewer, input reaches the shell,
// and a late viewer gets the scrollback.
func TestSessionEchoesAndReplays(t *testing.T) {
	ws := t.TempDir()
	cmd := exec.Command("/bin/sh")
	cmd.Dir = ws
	cmd.Env = []string{"PS1=$ ", "PATH=/usr/bin:/bin"}
	s, err := start("t1", ws, "u", cmd, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	_, live, detach := s.Attach()
	defer detach()
	if err := s.Write([]byte("echo hello-from-pty\n")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	deadline := time.After(5 * time.Second)
	for !strings.Contains(seen.String(), "hello-from-pty\r\n") {
		select {
		case chunk := <-live:
			seen.Write(chunk)
		case <-deadline:
			t.Fatalf("no echo; saw %q", seen.String())
		}
	}
	replay, _, detach2 := s.Attach()
	detach2()
	if !strings.Contains(string(replay), "hello-from-pty") {
		t.Fatalf("scrollback missing output: %q", replay)
	}
}

// Closing a shell that is running something must be quick, not a timeout.
func TestCloseIsPromptEvenWithAChildRunning(t *testing.T) {
	ws := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", "sleep 60")
	cmd.Dir = ws
	s, err := start("t2", ws, "u", cmd, false, "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	began := time.Now()
	s.Close()
	if took := time.Since(began); took > 500*time.Millisecond {
		t.Fatalf("close took %v", took)
	}
}
