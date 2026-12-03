package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

/**
 * The native app must not carry the company's identity credentials.
 *
 * The desktop bundle ships this same server binary, and a `.app` or `.dmg` is
 * a file: anyone who receives one can unpack it and read every string inside.
 * So the pool, the client id, the client secret and the allowed domains must
 * reach the server from the environment of whoever launches it, never from
 * something compiled in.
 *
 * That property is easy to state and easy to lose. One `const defaultIssuer`
 * added for convenience during a debugging session would undo it silently, and
 * nothing else in the test suite would notice: the app would keep working, the
 * server would keep working, and the secret would simply be in the bundle from
 * then on.
 *
 * This test builds the binary and looks inside it, which is the only check
 * that actually answers the question. Reading the source for suspicious
 * constants would pass against a value assembled at runtime from parts.
 */
func TestNoIdentityCredentialsAreCompiledIn(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the server binary")
	}

	binary := filepath.Join(t.TempDir(), "server-under-test")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Env = os.Environ()
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the server: %v\n%s", err, output)
	}

	contents, err := os.ReadFile(binary)
	if err != nil {
		t.Fatalf("reading the built binary: %v", err)
	}
	haystack := string(contents)

	/**
	 * Values that must never appear in a shipped binary.
	 *
	 * Two kinds. The first is anything naming the company's real pool: finding
	 * one means a specific deployment's identity has been baked in. The second
	 * is the shape of a provider hostname at all, which catches a default for
	 * some *other* pool that a reader of this list would not have thought to
	 * add.
	 */
	forbidden := []struct {
		needle string
		why    string
	}{
		{"eWIgQtxjb", "the internal Cognito user pool id"},
		{"3a212i7op7253lr0dcp0jrr08t", "the console app's Cognito client id"},
		{"internal-dashboard-prod", "the internal Cognito hosted-UI domain"},
		{"amazoncognito.com", "a Cognito hosted-UI domain"},
		{"equal.in", "the company's email domain"},
	}

	for _, item := range forbidden {
		if strings.Contains(haystack, item.needle) {
			t.Errorf(
				"the server binary contains %q (%s).\n"+
					"Identity settings must come from the environment, because the desktop app "+
					"ships this binary and a bundle can be unpacked by anyone who has it.\n"+
					"See cmd/server/sso.go.",
				item.needle, item.why)
		}
	}
}
