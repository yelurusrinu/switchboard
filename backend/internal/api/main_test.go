package api

import (
	"os"
	"testing"
)

// TestMain keeps every test out of the person's real ~/.dispatch and ~/.jcode. The pet's folder, the Dispatch home
// and the personal workspace all resolve from the environment, and tests that touched them for real would copy files
// into (or read from) the home of whoever runs the suite.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dispatch-api-test-")
	if err != nil {
		panic(err)
	}
	if os.Getenv("DISPATCH_HOME") == "" {
		os.Setenv("DISPATCH_HOME", dir+"/dispatch-home")
	}
	// jcode keeps its sessions under JCODE_HOME (found by experiment: a run with it set wrote
	// there and left ~/.jcode/sessions untouched). A test that reaches the real jcode, on
	// purpose or by mistake, now leaves its sessions in this throwaway folder.
	if os.Getenv("JCODE_HOME") == "" {
		os.Setenv("JCODE_HOME", dir+"/jcode-home")
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
