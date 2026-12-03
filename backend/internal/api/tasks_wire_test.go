package api

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The closed-task note, end to end over the real HTTP route and the real
 * jcode wire protocol: a person closes and completes tasks through the API,
 * the next POST /message reaches the (mock) jcode bridge with the note in
 * front of the prompt, and the message after that arrives without it.
 */
func TestClosedTaskNoteReachesTheAgentOverTheWire(t *testing.T) {
	const sessionID = "session_fox_1_abc"

	var mu sync.Mutex
	var sent []string
	socket := startTaskMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"streaming"}}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{
				{"session_id": sessionID, "status": "idle", "working_dir": "/work/alpha", "title": "Alpha"},
			}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work/alpha", "title": "Alpha",
			}}}
		case "get_runtime_info":
			return []map[string]any{{"ev": "runtime_info", "session_id": sessionID, "provider": "Claude", "model": "m"}}
		case "send_message":
			mu.Lock()
			sent = append(sent, req["content"].(string))
			mu.Unlock()
			return []map[string]any{
				{"ev": "message_accepted", "session_id": sessionID, "__event": true},
				{"ev": "turn_done", "session_id": sessionID, "__event": true},
			}
		}
		return []map[string]any{{"ev": "ok"}}
	})

	srv, handler := newTestServer(t)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	sup := harness.NewSupervisor(harness.SupervisorOptions{SocketPath: socket, Logger: logger})
	svc := sessions.NewService(sup, srv.Bus, logger)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("start service: %v", err)
	}
	t.Cleanup(svc.Shutdown)
	srv.Sessions = svc
	handler = srv.Routes(nil)
	token := adminToken(t, srv)

	// The agent's plan: three items, as the todo sync would record them.
	if err := srv.Store.SyncTasks(ctx, sessionID, "alpha", store.TaskSourcePlan, []store.SourceTask{
		{Key: "1", Title: "Write the migration", State: "pending"},
		{Key: "2", Title: "Drop the legacy table", State: "pending"},
		{Key: "3", Title: "Update the docs", State: "pending"},
	}, true); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []struct{ ID, Title string }
	}
	res := do(handler, "GET", "/api/v1/tasks?session="+sessionID, token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body.String())
	}
	_ = json.Unmarshal(res.Body.Bytes(), &list)
	ids := map[string]string{}
	for _, it := range list.Items {
		ids[it.Title] = it.ID
	}
	if len(ids) != 3 {
		t.Fatalf("expected 3 open tasks, got %+v", list)
	}

	// The person closes one and completes another, through the API.
	for title, status := range map[string]string{"Drop the legacy table": "closed", "Update the docs": "done"} {
		res = do(handler, "PATCH", "/api/v1/tasks/"+ids[title], token, `{"status":"`+status+`"}`)
		if res.Code != http.StatusOK {
			t.Fatalf("patch %s: %d %s", title, res.Code, res.Body.String())
		}
	}

	send := func(content string) string {
		t.Helper()
		mu.Lock()
		before := len(sent)
		mu.Unlock()
		res := do(handler, "POST", "/api/v1/sessions/"+sessionID+"/message", token, `{"content":"`+content+`"}`)
		if res.Code != http.StatusAccepted {
			t.Fatalf("send: %d %s", res.Code, res.Body.String())
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			if len(sent) > before {
				got := sent[len(sent)-1]
				mu.Unlock()
				return got
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the bridge never received the message")
		return ""
	}

	first := send("carry on")
	for _, want := range []string{
		"[Work Manager]",
		"Drop the legacy table: closed (no longer needed)",
		"Update the docs: completed",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("first message missing %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "Write the migration") {
		t.Errorf("an open task was announced as settled:\n%s", first)
	}
	if !strings.HasSuffix(first, "carry on") {
		t.Errorf("the user's prompt must come last, unchanged:\n%s", first)
	}

	// Announced once: the next message is exactly what the person typed.
	if second := send("next step"); second != "next step" {
		t.Errorf("note repeated on the second message: %q", second)
	}

	// Reopening and closing again is a new decision, announced again.
	_ = do(handler, "PATCH", "/api/v1/tasks/"+ids["Drop the legacy table"], token, `{"status":"open"}`)
	_ = do(handler, "PATCH", "/api/v1/tasks/"+ids["Drop the legacy table"], token, `{"status":"closed"}`)
	if third := send("and now"); !strings.Contains(third, "Drop the legacy table: closed") || strings.Contains(third, "Update the docs") {
		t.Errorf("re-close not announced exactly once: %q", third)
	}

	// A task the person added themselves is theirs, not the agent's: never announced.
	res = do(handler, "POST", "/api/v1/tasks", token, `{"sessionId":"`+sessionID+`","title":"Call the vendor"}`)
	var mine struct{ ID string }
	_ = json.Unmarshal(res.Body.Bytes(), &mine)
	_ = do(handler, "PATCH", "/api/v1/tasks/"+mine.ID, token, `{"status":"done"}`)
	if fourth := send("last"); fourth != "last" {
		t.Errorf("a manual task was announced to the agent: %q", fourth)
	}
}

func startTaskMockBridge(t *testing.T, handle func(map[string]any) []map[string]any) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "tb")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				scanner := bufio.NewScanner(conn)
				scanner.Buffer(make([]byte, 1<<20), 1<<20)
				for scanner.Scan() {
					var req map[string]any
					if json.Unmarshal(scanner.Bytes(), &req) != nil {
						continue
					}
					for _, reply := range handle(req) {
						if _, isEvent := reply["__event"]; isEvent {
							delete(reply, "__event")
						} else if id, ok := req["id"]; ok {
							reply["reply_to"] = id
						}
						reply["v"] = 1
						encoded, _ := json.Marshal(reply)
						if _, err := conn.Write(append(encoded, '\n')); err != nil {
							return
						}
					}
				}
			}(conn)
		}
	}()
	return path
}

/**
 * An archived session's tasks stay hidden however many sessions there are.
 *
 * The task list used the paged session list to learn which sessions are
 * archived, and that list stops at MaxPageSize. On a machine with 1,300
 * sessions an archived one past the cap looked live, and its tasks stayed in
 * the list after the user had archived it.
 */
func TestArchivedTasksHiddenPastThePageCap(t *testing.T) {
	const filed = "session_snail_1_zzz"
	many := make([]map[string]any, 0, sessions.MaxPageSize+100)
	for i := 0; i < sessions.MaxPageSize+100; i++ {
		many = append(many, map[string]any{"session_id": "session_n_" + strings.Repeat("a", i%7) + string(rune('a'+i%26)) + "_" + time.Duration(i).String(), "status": "idle", "working_dir": "/w", "title": "x"})
	}
	many = append(many, map[string]any{"session_id": filed, "status": "idle", "working_dir": "/w/jcode-app", "title": "Filed", "archived": true})
	socket := startTaskMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"streaming"}}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": many}}
		}
		return []map[string]any{{"ev": "ok"}}
	})

	srv, _ := newTestServer(t)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	sup := harness.NewSupervisor(harness.SupervisorOptions{SocketPath: socket, Logger: logger})
	svc := sessions.NewService(sup, srv.Bus, logger)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("start service: %v", err)
	}
	t.Cleanup(svc.Shutdown)
	srv.Sessions = svc
	handler := srv.Routes(nil)
	token := adminToken(t, srv)

	_ = srv.Store.SyncTasks(ctx, filed, "jcode-app", store.TaskSourcePlan, []store.SourceTask{{Key: "1", Title: "Old work", State: "pending"}}, false)
	if list := listTasks(t, handler, token, "?status=all"); len(list.Items) != 0 {
		t.Fatalf("archived session past the page cap still listed: %+v", list.Items)
	}
}
