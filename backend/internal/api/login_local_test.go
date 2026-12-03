package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// "Sign in to Claude" did nothing a person could see: jcode, started without a terminal, thinks it is in a script or
// a server, prints the link and exits WITHOUT opening the browser. The button must start it on a terminal. The fake
// jcode here records whether its input is a terminal, and what it was asked to do.
func TestLocalProviderLoginRunsJcodeOnATerminal(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "mark")
	script := "#!/bin/sh\nif [ -t 0 ] && [ -t 1 ]; then echo \"tty $*\" > '" + mark + "'; else echo \"no-tty $*\" > '" + mark + "'; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "jcode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	server, handler := newTestServer(t)
	server.LocalTrust = true
	token := adminToken(t, server)

	res := do(handler, "POST", "/api/v1/jcode/providers/claude/login/local", token, "")
	if res.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", res.Code, res.Body.String())
	}
	var got string
	for i := 0; i < 100 && got == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		if b, err := os.ReadFile(mark); err == nil {
			got = strings.TrimSpace(string(b))
		}
	}
	if !strings.HasPrefix(got, "tty ") {
		t.Fatalf("jcode must be started on a terminal, it saw: %q", got)
	}
	if !strings.Contains(got, "login claude") {
		t.Fatalf("wrong command: %q", got)
	}
}
