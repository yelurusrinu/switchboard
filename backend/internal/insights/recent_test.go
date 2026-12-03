package insights

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecentFromTranscriptTail(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "sessions"), 0o755)
	big := strings.Repeat("x", 500000)
	file := `{"id":"s","messages":[` +
		`{"id":"0","role":"user","content":"` + big + `","timestamp":"2026-10-01T10:00:00Z"},` +
		`{"id":"1","role":"user","content":[{"type":"text","text":"Fix the flaky webhook test"}],"timestamp":"2026-10-01T10:01:00Z"},` +
		`{"id":"2","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"bash","input":{"command":"go test ./internal/payments/...","intent":"Run payment tests"}}],"timestamp":"2026-10-01T10:02:00Z"},` +
		`{"id":"3","role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"FAIL"}],"timestamp":"2026-10-01T10:02:05Z"},` +
		`{"id":"4","role":"assistant","content":[{"type":"tool_use","id":"t2","name":"read","input":{"file_path":"/repo/internal/payments/webhook_test.go"}}],"timestamp":"2026-10-01T10:03:00Z"},` +
		`{"id":"5","role":"assistant","content":[{"type":"text","text":"Found it: the test races the retry timer."}],"timestamp":"2026-10-01T10:04:00Z"}` +
		`]}`
	_ = os.WriteFile(filepath.Join(dir, "sessions", "session_a_1.json"), []byte(file), 0o644)
	r := Root{Dir: dir}.Recent("session_a_1", 5)
	if r == nil || len(r.Steps) != 2 {
		t.Fatalf("recent %+v", r)
	}
	if r.Steps[0].Tool != "bash" || r.Steps[0].What != "Run payment tests" || !r.Steps[0].Failed {
		t.Errorf("step 0 %+v", r.Steps[0])
	}
	if r.Steps[1].What != "webhook_test.go" || r.Steps[1].Failed {
		t.Errorf("step 1 %+v", r.Steps[1])
	}
	if r.LastText != "Found it: the test races the retry timer." || r.Asked != "Fix the flaky webhook test" || r.LastAt.Format("15:04") != "10:04" {
		t.Errorf("text/asked/at %+v", r)
	}
	if (Root{Dir: dir}).Recent("../x", 5) != nil {
		t.Error("unsafe id")
	}
}
