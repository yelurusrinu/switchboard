package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `#` to remember goes through jcode's own CLI: the Manager hands it one
// high-trust preference and the session's folder, and never edits the store.
func TestRememberImportsThroughTheJcodeCLI(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	entryFile := filepath.Join(dir, "entry.json")
	stub := filepath.Join(dir, "jcode")
	// Records its arguments and the import file, then answers like jcode.
	script := "#!/bin/sh\necho \"$@\" > " + argsFile + "\nfor a in \"$@\"; do case \"$a\" in *.json) cp \"$a\" " + entryFile + ";; esac; done\necho 'Imported 1 memories (0 skipped)'\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.JcodeBinary = stub
	project := filepath.Join(dir, "alpha")
	srv.WorkingDirFor = func(context.Context, string) (string, error) { return project, nil }

	res := do(handler, "POST", "/api/v1/sessions/s1/memories", token, `{"content":"  always use pnpm  "}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("remember: %d %s", res.Code, res.Body.String())
	}
	args, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(args), "memory import --scope project") || !strings.Contains(string(args), "-C "+project) {
		t.Fatalf("wrong jcode call: %s", args)
	}
	var entries []map[string]any
	data, _ := os.ReadFile(entryFile)
	_ = json.Unmarshal(data, &entries)
	if len(entries) != 1 || entries[0]["content"] != "always use pnpm" || entries[0]["trust"] != "high" || entries[0]["category"] != "preference" {
		t.Fatalf("wrong entry: %s", data)
	}

	// Global scope needs no folder and passes none.
	res = do(handler, "POST", "/api/v1/sessions/s1/memories", token, `{"content":"prefer short answers","scope":"global"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("global: %d %s", res.Code, res.Body.String())
	}
	args, _ = os.ReadFile(argsFile)
	if !strings.Contains(string(args), "--scope global") || strings.Contains(string(args), " -C ") {
		t.Fatalf("wrong global call: %s", args)
	}

	// Empty is refused before jcode is asked.
	if res := do(handler, "POST", "/api/v1/sessions/s1/memories", token, `{"content":"   "}`); res.Code != http.StatusBadRequest {
		t.Fatalf("empty: %d", res.Code)
	}
}

func TestRememberReportsAJcodeFailure(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	stub := filepath.Join(t.TempDir(), "jcode")
	_ = os.WriteFile(stub, []byte("#!/bin/sh\necho 'cannot import project memories without a project directory' >&2\nexit 1\n"), 0o755)
	srv.JcodeBinary = stub
	srv.WorkingDirFor = func(context.Context, string) (string, error) { return "/tmp/x", nil }
	res := do(handler, "POST", "/api/v1/sessions/s1/memories", token, `{"content":"x"}`)
	if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), "project directory") {
		t.Fatalf("failure not surfaced: %d %s", res.Code, res.Body.String())
	}
	_ = http.StatusOK
}
