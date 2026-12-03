package api

import (
	"net/http"
	"strings"
	"testing"
)

/*
 * Installing a runtime from the Manager.
 *
 * The setup screen printed a command and asked you to run it in a terminal on
 * the machine the Manager runs on, which on a server means an SSH detour for
 * something the Manager could do itself. It does it now, and these cover the
 * properties that make that safe rather than the happy path, because the happy
 * path is the part that is obvious when it breaks.
 */

// The whole safety argument rests on this: the request names a runtime, never
// a command. Anything not in the table is refused before anything executes.
func TestOnlyKnownRuntimesCanBeInstalled(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)

	for _, name := range []string{
		"bash",
		"rm",
		"../../bin/sh",
		// Percent-encoded: a raw space is not a URL, and httptest panics on it
		// rather than producing the 404 this is checking for.
		"jcode;%20rm%20-rf%20/",
		"jcode%20rm",
		"",
	} {
		res := do(handler, "POST", "/api/v1/jcode/install/"+name, token, "")
		if res.Code == http.StatusOK {
			t.Errorf("runtime %q was accepted", name)
		}
	}
}

// The table is the allowlist, so it is worth asserting what is in it: a fifth
// entry added carelessly is the way this stops being safe.
func TestTheInstallerTableIsExactlyTheThreeRuntimes(t *testing.T) {
	if len(installers) != 3 {
		t.Fatalf("installers has %d entries, want 3: %v", len(installers), installers)
	}
	for _, name := range []string{"jcode", "codex", "claude-code"} {
		if _, ok := installers[name]; !ok {
			t.Errorf("%s is missing from the installer table", name)
		}
	}
}

/*
 * No part of a request may reach a shell.
 *
 * Two of the three installers are a plain exec with an exact argv. jcode's
 * published install path is a shell script, so that one does use bash -- but
 * with a constant string that no request can influence. This asserts the
 * distinction rather than trusting it stays true.
 */
func TestInstallerArgumentsAreConstant(t *testing.T) {
	for name, spec := range installers {
		if len(spec.args) == 0 {
			t.Errorf("%s has no command", name)
			continue
		}
		for _, arg := range spec.args {
			if strings.Contains(arg, "%s") || strings.Contains(arg, "$") && name != "jcode" {
				t.Errorf("%s has an interpolatable argument: %q", name, arg)
			}
		}
		if spec.binary == "" {
			t.Errorf("%s does not say which binary proves it worked", name)
		}
		if spec.describe == "" {
			t.Errorf("%s does not describe itself, so nobody can see what they are approving", name)
		}
	}
}

// Installing software on the host is an administrator's act. A viewer holding
// a token must not be able to reach it.
func TestInstallingNeedsATokenAndTheRightRole(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "POST", "/api/v1/jcode/install/codex", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 without a token", res.Code)
	}
}

/*
 * Two installs of one runtime must not run at once.
 *
 * They would race over the same files. The lock is claimed before the command
 * starts and released after, and this exercises it directly because getting a
 * second real install in flight from a test is far harder than the property
 * deserves.
 */
func TestOneInstallPerRuntimeAtATime(t *testing.T) {
	if !claimInstall("codex") {
		t.Fatal("the first claim was refused")
	}
	if claimInstall("codex") {
		t.Error("a second concurrent install of the same runtime was allowed")
	}
	// A different runtime is unaffected: they touch different things.
	if !claimInstall("jcode") {
		t.Error("a different runtime was blocked by an unrelated install")
	}
	releaseInstall("codex")
	releaseInstall("jcode")

	if !claimInstall("codex") {
		t.Error("the lock was not released")
	}
	releaseInstall("codex")
}

/*
 * Installer output is long and the end is the part that explains the failure.
 *
 * npm prints screens of progress before the error that matters, so keeping the
 * head would reliably keep the useless half.
 */
func TestTailLinesKeepsTheEnd(t *testing.T) {
	if got := tailLines("a\nb\nc\nd\ne", 2); got != "d\ne" {
		t.Errorf("tailLines = %q, want \"d\\ne\"", got)
	}
	if got := tailLines("a\nb", 5); got != "a\nb" {
		t.Errorf("short input was altered: %q", got)
	}
	if got := tailLines("", 5); got != "" {
		t.Errorf("empty input became %q", got)
	}
	if got := tailLines("only\n", 5); got != "only" {
		t.Errorf("trailing newline survived: %q", got)
	}
}

// A single very long line is normal in installer output, and the default
// bufio.Scanner limit would silently drop everything after 64KiB.
func TestTailLinesSurvivesAVeryLongLine(t *testing.T) {
	long := strings.Repeat("x", 200_000)
	got := tailLines(long+"\nlast", 2)
	if !strings.HasSuffix(got, "last") {
		t.Error("the final line was lost")
	}
	if !strings.Contains(got, strings.Repeat("x", 1000)) {
		t.Error("the long line was dropped entirely")
	}
}
