package api

import (
	"path/filepath"
	"testing"
)

// The desktop app's root is the whole machine. On Windows that is "\" and every real path starts with a drive letter, which
// a plain prefix test refused, so no folder could be chosen. Tested with that shape directly.
func TestWholeMachineRootContainsDrivePaths(t *testing.T) {
	sep := string(filepath.Separator)
	for _, p := range []string{sep + "tmp", `C:\Users\me`, "/Users/me"} {
		if !pathWithin(sep, p) {
			t.Errorf("%q should be inside the whole-machine root", p)
		}
	}
	if pathWithin("/a/b", "/a/bc") {
		t.Error("a sibling with a shared prefix is not inside")
	}
}
