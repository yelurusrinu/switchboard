package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Forking over the real route and wire protocol: the bridge is asked for
// fork_session, the copy is named after the original, owned by the caller,
// and grouped with the original.
func TestForkSessionNamesOwnsAndGroupsTheCopy(t *testing.T) {
	const original, copyID = "session_fox_1_abc", "session_owl_2_def"
	var forkedFrom string
	socket := startTaskMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"streaming", "session_fork"}}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{
				{"session_id": original, "status": "idle", "working_dir": "/work/alpha", "title": "Alpha"},
			}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": original, "status": "idle", "working_dir": "/work/alpha", "title": "Alpha",
			}}}
		case "get_runtime_info":
			return []map[string]any{{"ev": "runtime_info", "session_id": original, "provider": "Claude", "model": "m"}}
		case "fork_session":
			forkedFrom, _ = req["session_id"].(string)
			return []map[string]any{{"ev": "session_forked", "session": map[string]any{
				"session_id": copyID, "status": "idle", "working_dir": "/work/alpha",
			}}}
		}
		return []map[string]any{{"ev": "ok"}}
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

	name := "Payment retries"
	_, _ = srv.Store.UpdateSessionMetadata(ctx, "local", original, store.MetadataPatch{DisplayName: &name})
	group, err := srv.Store.CreateGroup(ctx, "local", "Billing", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = srv.Store.AssignSession(ctx, "local", original, group.ID, nil)

	res := do(handler, "POST", "/api/v1/sessions/"+original+"/fork", token, "")
	if res.Code != http.StatusCreated {
		t.Fatalf("fork: %d %s", res.Code, res.Body.String())
	}
	var out struct{ SessionID, Name string }
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if forkedFrom != original || out.SessionID != copyID || out.Name != "Payment retries (fork)" {
		t.Fatalf("fork reply: %+v (bridge asked for %q)", out, forkedFrom)
	}
	md, _ := srv.Store.SessionMetadata(ctx, "local", copyID)
	if md == nil || md.DisplayName != "Payment retries (fork)" {
		t.Fatalf("copy not named: %+v", md)
	}
	groups, _ := srv.Store.SessionGroups(ctx, "local")
	if groups[copyID] != group.ID {
		t.Fatalf("copy not grouped with the original: %v", groups)
	}
}
