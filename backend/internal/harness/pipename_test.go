package harness

import (
	"runtime"
	"testing"
)

// The vectors are jcode's own (crates/jcode-transport/src/windows.rs, "pipe_name_matches_the_typescript_sdk"):
// a different name means the Manager dials a pipe the bridge never created.
func TestPipeNameMatchesJcode(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the pipe name is only derived on Windows")
	}
	for path, want := range map[string]string{
		`C:\a\b\jcode.sock`: `\\.\pipe\jcode-52dfdb00b2f35a71`,
	} {
		if got := TransportEndpoint(path); got != want {
			t.Errorf("%s: got %s want %s", path, got, want)
		}
	}
}
