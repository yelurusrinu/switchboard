package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// Parse accepts this app's exports and refuses anything else.
func TestParseImportEndpoint(t *testing.T) {
	srv, handler := newTestServer(t)
	token := adminToken(t, srv)
	md, _ := os.ReadFile("../importer/testdata/export.md")
	body, _ := json.Marshal(map[string]string{"content": string(md)})
	res := do(handler, "POST", "/api/v1/import/parse", token, string(body))
	var out struct {
		Title, Format, Context string
		Messages, Tools        int
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || out.Title != "Health check" || out.Messages != 2 || out.Tools != 1 || !strings.Contains(out.Context, "=== User ===") {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	res = do(handler, "POST", "/api/v1/import/parse", token, `{"content":"just some notes"}`)
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "not a transcript exported") {
		t.Fatalf("junk accepted: %d %s", res.Code, res.Body.String())
	}
}

// Creating with imported context saves it with no_reply (no turn) and waits
// for jcode's ok before anything else is sent.
func TestCreateWithImportedContextSeedsWithoutATurn(t *testing.T) {
	const newID = "session_owl_9_new"
	var mu sync.Mutex
	var order []string
	socket := startTaskMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"streaming"}}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{}}}
		case "create_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": newID, "status": "idle"}}}
		case "send_message":
			mu.Lock()
			if req["no_reply"] == true {
				order = append(order, "context:"+req["content"].(string)[:30])
				mu.Unlock()
				return []map[string]any{{"ev": "ok"}}
			}
			order = append(order, "prompt")
			mu.Unlock()
			return []map[string]any{{"ev": "message_accepted", "session_id": newID, "__event": true}}
		}
		return []map[string]any{{"ev": "error", "code": "not_found", "message": "no"}}
	})
	srv, _ := newTestServer(t)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	svc := sessions.NewService(harness.NewSupervisor(harness.SupervisorOptions{SocketPath: socket, Logger: logger}), srv.Bus, logger)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Shutdown)
	srv.Sessions = svc
	handler := srv.Routes(nil)
	token := adminToken(t, srv)

	root, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("JCM_SUPERADMIN_ROOT", root)
	t.Setenv("JCM_WORKSPACE_ROOT", root)
	dir := filepath.Join(root, "proj")
	_ = os.MkdirAll(dir, 0o755)

	payload, _ := json.Marshal(map[string]string{
		"workingDir": dir,
		"context":    "[Work Manager] Imported conversation: \"x\"\n=== User ===\nhi",
		"prompt":     "carry on",
	})
	res := do(handler, "POST", "/api/v1/sessions", token, string(payload))
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(order)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || !strings.HasPrefix(order[0], "context:[Work Manager] Imported") || order[1] != "prompt" {
		t.Fatalf("context must be saved first, without a turn, then the prompt: %v", order)
	}
}
