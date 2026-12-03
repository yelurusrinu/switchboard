package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Editing a queued prompt, driven through the real HTTP handler.
 *
 * The watcher tests prove the queue logic and the browser check proves the UI,
 * but neither exercises the route end to end: the browser check cannot, because
 * a live jcode now *accepts* a mid-turn send rather than refusing it, so no
 * Manager-side queue entry is ever created there. A mock bridge that refuses on
 * demand is the only way to reach this handler with something real to edit.
 *
 * Without this, "PATCH rewrites the entry in place" was verified one layer below
 * the thing the browser actually calls, and the JSON body, the status code and
 * the snapshot the UI reads back were all unverified over HTTP.
 */

// startRefusingBridge is a mock jcode that refuses every send with the
// "already processing" error, which is what makes the Manager hold a prompt.
func startRefusingBridge(t *testing.T, sessionID string, sends chan<- string) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "api-queue-bridge")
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

	handle := func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []any{
				map[string]any{"session_id": sessionID, "status": "running"},
			}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "running",
			}}}
		case "send_message":
			content, _ := req["content"].(string)
			select {
			case sends <- content:
			default:
			}
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		}
		return nil
	}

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
					if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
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

func TestEditQueuedMessageOverHTTP(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)
	socket := startRefusingBridge(t, sessionID, sends)

	server, handler := newTestServer(t)
	sup := harness.NewSupervisor(harness.SupervisorOptions{
		SocketPath: socket,
		Logger:     server.Log,
	})
	svc := sessions.NewService(sup, events.NewBus(), server.Log)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("start service: %v", err)
	}
	t.Cleanup(svc.Shutdown)
	server.Sessions = svc

	watcher, err := svc.Open(ctx, sessionID)
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	// Otherwise the drain loop resends a held prompt the moment the mock falls
	// quiet, and the entry under test disappears mid-request.
	watcher.DisableAutoFlush()

	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}

	// Two prompts, one at a time: the watcher matches a refusal against the
	// single prompt it has in flight, so overlapping sends queue only one.
	// Two of them because the property that matters is that a correction does
	// not move a prompt behind one queued after it.
	for i, content := range []string{"teh frist prompt", "the second prompt"} {
		res := do(handler, "POST", "/api/v1/sessions/"+sessionID+"/message", token,
			`{"content":`+quote(content)+`}`)
		if res.Code != http.StatusAccepted {
			t.Fatalf("send %d = %d, body %s", i, res.Code, res.Body.String())
		}
		<-sends
		waitForQueueDepth(t, watcher, i+1)
	}

	queued := watcher.Snapshot().Queued
	if len(queued) != 2 {
		t.Fatalf("queue depth = %d, want 2", len(queued))
	}

	res := do(handler, "PATCH", "/api/v1/sessions/"+sessionID+"/queue/"+queued[0].ID, token,
		`{"content":"the first prompt, corrected"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("PATCH = %d, body %s", res.Code, res.Body.String())
	}

	after := watcher.Snapshot().Queued
	if len(after) != 2 {
		t.Fatalf("queue depth after edit = %d, want 2: an edit must not add or remove", len(after))
	}
	if after[0].Content != "the first prompt, corrected" {
		t.Errorf("first prompt = %q, want the corrected text", after[0].Content)
	}
	if after[0].ID != queued[0].ID {
		t.Errorf("first prompt id = %q, want %q: the entry must keep its identity", after[0].ID, queued[0].ID)
	}
	// The ordering guarantee, which is the whole reason this is a PATCH rather
	// than a delete followed by a fresh send.
	if after[1].Content != "the second prompt" {
		t.Errorf("second prompt = %q, want it untouched and still second", after[1].Content)
	}

	// Nothing new may have gone to the agent: this text is still being held.
	select {
	case content := <-sends:
		t.Errorf("editing sent %q to the agent", content)
	case <-time.After(300 * time.Millisecond):
	}

	// An empty prompt is refused rather than silently deleting the entry, and
	// the refusal leaves the queue exactly as it was.
	res = do(handler, "PATCH", "/api/v1/sessions/"+sessionID+"/queue/"+queued[0].ID, token,
		`{"content":"   "}`)
	if res.Code != http.StatusBadRequest {
		t.Errorf("PATCH with blank content = %d, want 400, body %s", res.Code, res.Body.String())
	}
	if got := watcher.Snapshot().Queued; len(got) != 2 || got[0].Content != "the first prompt, corrected" {
		t.Errorf("a refused edit changed the queue: %+v", got)
	}

	// An id the watcher does not hold is a 404, so a stale panel cannot report
	// success for an edit that went nowhere.
	res = do(handler, "PATCH", "/api/v1/sessions/"+sessionID+"/queue/not-a-real-id", token,
		`{"content":"anything"}`)
	if res.Code != http.StatusNotFound {
		t.Errorf("PATCH on an unknown id = %d, want 404, body %s", res.Code, res.Body.String())
	}
}

// A viewer may read a session but must not rewrite what it is about to run.
func TestEditQueuedMessageNeedsSendPermission(t *testing.T) {
	server, handler := newTestServer(t)
	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	res := do(handler, "PATCH", "/api/v1/sessions/s1/queue/m1", viewerToken, `{"content":"x"}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer edit = %d, want 403", res.Code)
	}
}

func waitForQueueDepth(t *testing.T, watcher *sessions.Watcher, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(watcher.Snapshot().Queued) >= want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("queue never reached depth %d", want)
}

func quote(s string) string {
	encoded, _ := json.Marshal(s)
	return string(encoded)
}
