package sandbox

/**
 * What the sandbox argument list must contain.
 *
 * These are unit tests of the shape, not of the kernel: bubblewrap is not
 * present on every machine this is built on, and a test that silently skips is
 * a test that proves nothing. The real confinement was verified by running it
 * on the deployment host, and that evidence is in ADR 012.
 *
 * What can be checked anywhere is that the allow-list says what it means to
 * say, because the failure mode is a bind that was meant to be read-only being
 * writable, or a directory quietly appearing in the list.
 */

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func args(t *testing.T, workspace string, extra ...string) []string {
	t.Helper()
	return bwrapArgs(workspace, "/usr/bin/jcode", []string{"/usr/bin/jcode", "api-bridge"}, extra...)
}

// index returns where a flag/value pair appears, or -1.
func pairAt(list []string, flag, value string) int {
	for i := 0; i+1 < len(list); i++ {
		if list[i] == flag && list[i+1] == value {
			return i
		}
	}
	return -1
}

func TestTheWorkspaceIsWritableAndIsTheWorkingDirectory(t *testing.T) {
	got := args(t, "/srv/work/alice")

	if pairAt(got, "--bind", "/srv/work/alice") < 0 {
		t.Errorf("the workspace is not bound writable: %v", got)
	}
	if pairAt(got, "--chdir", "/srv/work/alice") < 0 {
		t.Errorf("the sandbox does not start in the workspace: %v", got)
	}
}

/**
 * The home directory is replaced, not merely unbound.
 *
 * A tmpfs over $HOME is what makes `ls /home/ubuntu` show nothing rather than
 * fail: the directory exists, so tools that resolve $HOME work, and it is
 * empty except for what is bound back on top.
 */
func TestTheHomeDirectoryIsEmptied(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory on this machine")
	}
	got := args(t, filepath.Join(home, "work"))

	if pairAt(got, "--tmpfs", home) < 0 {
		t.Fatalf("the home directory is not masked: %v", got)
	}
	/**
	 * The runtime's own directory comes back, and writable.
	 *
	 * Read-only was tried first: `jcode auth status` worked, and every new
	 * session then failed with "session has not started yet", because the
	 * runtime records the session it is creating under here. The credential
	 * exposure that follows is stated plainly in ADR 012 rather than hidden
	 * behind a read-only flag that does not work.
	 */
	maskAt := pairAt(got, "--tmpfs", home)
	jcodeAt := pairAt(got, "--bind-try", filepath.Join(home, ".jcode"))
	if jcodeAt < 0 {
		t.Fatalf("the runtime's own directory is not bound writable, so sessions "+
			"cannot be created: %v", got)
	}
	if jcodeAt < maskAt {
		t.Errorf("~/.jcode is bound before the tmpfs that masks the home directory, "+
			"so the mask would hide it: %v", got)
	}
}

// The system is read-only. A writable /usr would let an agent edit a binary
// that later runs outside the sandbox.
func TestTheSystemIsReadOnly(t *testing.T) {
	got := args(t, "/srv/work/alice")

	for _, dir := range []string{"/usr", "/etc"} {
		if pairAt(got, "--ro-bind", dir) < 0 && pairAt(got, "--ro-bind-try", dir) < 0 {
			t.Errorf("%s is not bound read-only: %v", dir, got)
		}
		if pairAt(got, "--bind", dir) >= 0 {
			t.Errorf("%s is bound WRITABLE: %v", dir, got)
		}
	}
}

/**
 * Nothing outside the allow-list is named.
 *
 * The test that matters most, and the one most likely to rot: somebody adds a
 * bind for a workflow and does not notice it reaches the whole home directory.
 */
func TestTheSensitivePlacesAreNotBound(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory on this machine")
	}
	got := strings.Join(args(t, filepath.Join(home, "work")), " ")

	for _, secret := range []string{
		filepath.Join(home, ".ssh"),
		filepath.Join(home, ".aws"),
		// Not ~/.config wholesale: ~/.config/jcode is bound deliberately, and
		// asserting on the parent would either fail on that or pass while the
		// whole directory was exposed. The Manager's own database lives here.
		filepath.Join(home, ".config", "jcode-manager"),
		"/root",
	} {
		if strings.Contains(got, secret+" ") {
			t.Errorf("%s appears in the sandbox: %s", secret, got)
		}
	}
}

// /tmp is private, so two sessions cannot pass files through it.
func TestTmpIsPrivate(t *testing.T) {
	got := args(t, "/srv/work/alice")
	if pairAt(got, "--tmpfs", "/tmp") < 0 {
		t.Errorf("/tmp is shared between sessions: %v", got)
	}
}

/**
 * An extra bind is honoured, and is what makes the bridge reachable.
 *
 * Its socket lives under /tmp, which is private here. Without the bind the
 * socket is created inside the namespace: the bridge starts, reports healthy,
 * and nothing outside can dial it.
 */
func TestAnExtraBindCrossesTheBoundary(t *testing.T) {
	dir := t.TempDir()
	got := args(t, "/srv/work/alice", dir)
	if pairAt(got, "--bind", dir) < 0 {
		t.Errorf("the extra bind is missing, so the socket would be trapped inside: %v", got)
	}
}

// The command being wrapped is still the command that runs, arguments intact.
func TestTheWrappedCommandSurvives(t *testing.T) {
	got := args(t, "/srv/work/alice")

	end := -1
	for i, a := range got {
		if a == "--" {
			end = i
			break
		}
	}
	if end < 0 {
		t.Fatalf("no -- separator, so bwrap could read the binary as its own flag: %v", got)
	}
	rest := got[end+1:]
	if len(rest) != 2 || rest[0] != "/usr/bin/jcode" || rest[1] != "api-bridge" {
		t.Errorf("the command was not passed through intact: %v", rest)
	}
}

/**
 * Turning it off is possible, and is off only when asked.
 *
 * The default has to be on: a sandbox that must be enabled is a sandbox that
 * is off everywhere nobody remembered.
 */
func TestSandboxingIsOnUnlessTurnedOff(t *testing.T) {
	t.Setenv("JCM_SANDBOX", "")
	if !Enabled() {
		t.Error("sandboxing is off by default")
	}
	for _, off := range []string{"off", "0", "false", "no", "OFF"} {
		t.Setenv("JCM_SANDBOX", off)
		if Enabled() {
			t.Errorf("JCM_SANDBOX=%s did not turn it off", off)
		}
	}
	t.Setenv("JCM_SANDBOX", "on")
	if !Enabled() {
		t.Error("JCM_SANDBOX=on turned it off")
	}
}

/**
 * Wrapping never makes a command unrunnable.
 *
 * If bubblewrap is missing the caller gets its command back unchanged. That is
 * a deliberate trade: the alternative is an agent that cannot start at all on
 * a host without it, and the Manager reports the unsandboxed state loudly at
 * startup instead.
 */
func TestWrappingIsANoOpWhenUnavailable(t *testing.T) {
	t.Setenv("JCM_SANDBOX", "off")
	original := exec.Command("/bin/echo", "hello")
	got := Wrap(t.Context(), original, t.TempDir())
	if got != original {
		t.Error("the command was wrapped even though sandboxing is off")
	}
}

// An empty working directory is not wrapped: binding nothing would produce a
// sandbox with no workspace, which fails in a way nobody could read.
func TestNoWorkingDirectoryMeansNoWrap(t *testing.T) {
	t.Setenv("JCM_SANDBOX", "on")
	original := exec.Command("/bin/echo", "hello")
	if got := Wrap(t.Context(), original, "   "); got != original {
		t.Error("an empty working directory was wrapped anyway")
	}
}

/**
 * The note about the sandbox.
 *
 * Documentation for the model, not the restriction, and these tests are mostly
 * about it never claiming to be more than that.
 */

// Silent when there is no sandbox. Telling an agent it is confined when it is
// not would make it decline work it could do, and would hide the very state
// the startup warning exists to surface.
func TestNoNoteWhenThereIsNoSandbox(t *testing.T) {
	t.Setenv("JCM_SANDBOX", "off")
	if note := Orientation("/srv/work/alice"); note != "" {
		t.Errorf("claimed a sandbox that is turned off: %q", note)
	}
	if got := WithOrientation("do the thing", "/srv/work/alice"); got != "do the thing" {
		t.Errorf("the prompt was altered with no sandbox: %q", got)
	}
}

/**
 * It names the directory and explains the error, because those are the two
 * things that change behaviour.
 *
 * Skipped where bubblewrap is absent: Orientation is deliberately silent
 * there, and this is asserting the text, not the confinement.
 */
func TestTheNoteSaysWhereYouAreAndWhatTheErrorMeans(t *testing.T) {
	// The wording, not the confinement, so this runs everywhere rather than
	// skipping on a machine without bubblewrap.
	note := orientationText("/srv/work/alice")
	if !strings.Contains(note, "/srv/work/alice") {
		t.Errorf("the note does not say where the agent is: %q", note)
	}
	if !strings.Contains(note, "No such file or directory") {
		t.Errorf("the note does not explain the error the agent will hit: %q", note)
	}
	// Phrased as fact, not as a rule to be weighed against a user's request.
	for _, forbidden := range []string{"you must not", "do not access", "you are forbidden"} {
		if strings.Contains(strings.ToLower(note), forbidden) {
			t.Errorf("the note reads as a rule rather than a fact (%q): %q", forbidden, note)
		}
	}
}

/**
 * The user's request keeps the last word.
 *
 * A model weights the end of a prompt most heavily, and that position belongs
 * to what was actually asked. The note is background, so it goes first.
 */
func TestTheUsersRequestComesLast(t *testing.T) {
	/**
	 * Through WithOrientation, not by building the string here.
	 *
	 * An earlier version of this test assembled the expected text itself,
	 * which meant it passed happily when WithOrientation was changed to append
	 * instead of prefix: it was testing its own arithmetic. JCM_SANDBOX is
	 * forced on and the availability check is bypassed with the same seam the
	 * text test uses, so this runs on a machine without bubblewrap.
	 */
	t.Setenv("JCM_SANDBOX", "on")
	got := withOrientationText("fix the failing test", "/srv/work/alice")
	if !strings.HasSuffix(got, "fix the failing test") {
		t.Errorf("the user's words are not last: %q", got)
	}
	if strings.HasPrefix(got, "fix the failing test") {
		t.Errorf("the note was appended rather than prefixed: %q", got)
	}
}

// An empty prompt is left alone: a session created without a first turn has
// nothing to annotate, and a note by itself would be a turn the user did not ask for.
func TestAnEmptyPromptIsNotGivenANote(t *testing.T) {
	t.Setenv("JCM_SANDBOX", "on")
	if got := WithOrientation("   ", "/srv/work/alice"); got != "   " {
		t.Errorf("an empty prompt was given a note: %q", got)
	}
}
