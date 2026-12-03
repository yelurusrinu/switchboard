package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A test that reaches the real jcode (here on purpose) must leave its session
// under the suite's own JCODE_HOME and none in the person's real ~/.jcode.
func TestTestsKeepJcodeSessionsOutOfTheRealHome(t *testing.T) {
	if os.Getenv("JCM_REAL_JCODE_PROBE") == "" {
		t.Skip("set JCM_REAL_JCODE_PROBE=1 to run a real jcode call")
	}
	if !strings.Contains(os.Getenv("JCODE_HOME"), "dispatch-api-test-") {
		t.Fatalf("JCODE_HOME is %q: the suite is not isolated", os.Getenv("JCODE_HOME"))
	}
	realHome, _ := os.UserHomeDir()
	real := filepath.Join(realHome, ".jcode", "sessions")
	before, _ := os.ReadDir(real)
	t.Setenv("JCM_TEST_REAL_JCODE", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	// Whether the model answers does not matter here (a fresh home has no login, so it may
	// not): the question is only where jcode writes.
	_, _ = runAssistantWithJcode(ctx, "", "Reply with the single word ok.")
	after, _ := os.ReadDir(real)
	if len(after) != len(before) {
		t.Errorf("the real ~/.jcode/sessions changed: %d -> %d", len(before), len(after))
	}
	// Honest limit: a fresh JCODE_HOME has no login, so the call usually fails before it writes
	// a session. What this proves is that a test's call cannot write into the real folder; that
	// jcode writes under JCODE_HOME when it does get as far as a session was seen by hand
	// (a run with the variable set made a session file only in that folder).
	mine, _ := filepath.Glob(filepath.Join(os.Getenv("JCODE_HOME"), "sessions", "session_*.json"))
	t.Logf("sessions under the suite's JCODE_HOME: %d; real folder %d -> %d", len(mine), len(before), len(after))
}
