package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/coder/websocket"
)

func developerToken(t *testing.T, srv *Server, name string) string {
	t.Helper()
	_, token, err := srv.Store.CreateUser(t.Context(), name, store.RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// openTerminal creates a shell over the API and returns its id.
func openTerminal(t *testing.T, handler http.Handler, token, dir string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"workingDir": dir})
	res := do(handler, "POST", "/api/v1/terminal/sessions", token, string(body))
	var reply struct {
		Session struct {
			SessionID string `json:"sessionId"`
		} `json:"session"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &reply)
	return res.Code, reply.Session.SessionID
}

/**
 * A terminal starts only inside the caller's own workspace.
 *
 * Another account's workspace, the parent of them all, and a system directory
 * are refused with the same message, so the endpoint cannot be used to learn
 * what exists on the disk.
 */
func TestTerminalOnlyOpensInsideYourWorkspace(t *testing.T) {
	srv, handler := newTestServer(t)
	alice := developerToken(t, srv, "alice")
	bob := developerToken(t, srv, "bob")
	aliceWS := browseIn(t, srv, alice)
	bobWS, err := workspaceFor(userForToken(t, srv, bob))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.ShutdownTerminals)

	for _, dir := range []string{bobWS, filepath.Dir(aliceWS), "/etc", "../"} {
		code, _ := openTerminal(t, handler, alice, dir)
		if code != http.StatusBadRequest {
			t.Errorf("opening a terminal in %s answered %d, want 400", dir, code)
		}
	}

	code, id := openTerminal(t, handler, alice, "")
	if code != http.StatusCreated || id == "" {
		t.Fatalf("opening in the workspace failed: %d", code)
	}
}

/**
 * Nobody else can see or attach to your terminal.
 *
 * The sidebar list, the session route, and the socket all answer as if it did
 * not exist, which is the same rule as every other session.
 */
func TestTerminalIsPrivateToItsOwner(t *testing.T) {
	srv, handler := newTestServer(t)
	alice := developerToken(t, srv, "alice")
	bob := developerToken(t, srv, "bob")
	browseIn(t, srv, alice)
	t.Cleanup(srv.ShutdownTerminals)

	code, id := openTerminal(t, handler, alice, "")
	if code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}

	if res := do(handler, "GET", "/api/v1/sessions/"+id, bob, ""); res.Code != http.StatusNotFound {
		t.Errorf("bob could read alice's terminal: %d", res.Code)
	}
	if res := do(handler, "DELETE", "/api/v1/terminal/sessions/"+id, bob, ""); res.Code != http.StatusNotFound {
		t.Errorf("bob could close alice's terminal: %d", res.Code)
	}
	if res := do(handler, "GET", "/api/v1/sessions/"+id, alice, ""); res.Code != http.StatusOK {
		t.Errorf("alice could not read her own terminal: %d", res.Code)
	}

	// The socket, over a real HTTP server, since it is an upgrade.
	server := httptest.NewServer(handler)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/terminal/" + id
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	origin := http.Header{"Origin": []string{"http://127.0.0.1:7777"}}
	if _, res, err := websocket.Dial(ctx, wsURL+"?token="+bob, &websocket.DialOptions{HTTPHeader: origin}); err == nil {
		t.Fatal("bob attached to alice's terminal")
	} else if res != nil && res.StatusCode != http.StatusNotFound {
		t.Errorf("bob's attach answered %d, want 404", res.StatusCode)
	}
	if _, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: origin}); err == nil {
		t.Fatal("an unauthenticated socket attached to a terminal")
	}

	// And alice's own socket works: type a command, see its output.
	conn, _, err := websocket.Dial(ctx, wsURL+"?token="+alice, &websocket.DialOptions{HTTPHeader: origin})
	if err != nil {
		t.Fatalf("alice could not attach: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("echo terminal-$((40+2))\n")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "terminal-42") {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no output from the shell; saw %q (%v)", seen.String(), err)
		}
		seen.Write(data)
	}
}

func TestTerminalListShowsOnlyYourOwn(t *testing.T) {
	srv, handler := newTestServer(t)
	alice := developerToken(t, srv, "alice")
	bob := developerToken(t, srv, "bob")
	browseIn(t, srv, alice)
	t.Cleanup(srv.ShutdownTerminals)

	_, id := openTerminal(t, handler, alice, "")
	contains := func(token string) bool {
		// The list merges jcode sessions too; with no Sessions service in this
		// harness it may fail, so ask the terminal summaries the list uses.
		user := userForToken(t, srv, token)
		visible, unrestricted, err := srv.Store.VisibleSessionIDs(t.Context(), user, "local")
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range srv.terminalSummaries() {
			if item.SessionID == id && (unrestricted || visible[id]) {
				return true
			}
		}
		return false
	}
	if !contains(alice) {
		t.Error("alice's terminal is not in her list")
	}
	if contains(bob) {
		t.Error("alice's terminal is in bob's list")
	}
}

func TestTerminalStatusReportsConfinement(t *testing.T) {
	srv, handler := newTestServer(t)
	res := do(handler, "GET", "/api/v1/terminal/status", adminToken(t, srv), "")
	if res.Code != http.StatusOK {
		t.Fatalf("status: %d", res.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &body)
	if _, ok := body["confinement"]; !ok {
		t.Fatalf("no confinement in %s", res.Body.String())
	}
}

// A terminal is a session like any other (ROADMAP T5): renamed through the
// same endpoint, kept as the Manager's name since a shell has no title of its
// own, and a shell that exits on its own says so, while one closed from the
// app does not.
func TestTerminalRenameAndExitNotice(t *testing.T) {
	srv, handler := newTestServer(t)
	alice := developerToken(t, srv, "alice")
	browseIn(t, srv, alice)
	t.Cleanup(srv.ShutdownTerminals)
	sub := srv.Bus.Subscribe(16)
	sub.SubscribeAll()
	defer sub.Close()

	_, id := openTerminal(t, handler, alice, "")
	if res := do(handler, "POST", "/api/v1/sessions/"+id+"/rename", alice, `{"title":"  build shell "}`); res.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", res.Code, res.Body.String())
	}
	md, err := srv.Store.SessionMetadata(t.Context(), "local", id)
	if err != nil || md.DisplayName != "build shell" {
		t.Fatalf("saved name = %+v, %v", md, err)
	}
	if res := do(handler, "POST", "/api/v1/sessions/"+id+"/rename", alice, `{"title":"  "}`); res.Code != http.StatusBadRequest {
		t.Errorf("empty name: %d", res.Code)
	}

	// The shell exits by itself: an exit notice with its code.
	session, _ := srv.terminal().Get(id)
	_ = session.Write([]byte("exit 3\n"))
	select {
	case e := <-sub.Events():
		for e.Type != "terminal.exited" {
			e = <-sub.Events()
		}
		if e.SessionID != id || !strings.Contains(string(e.Payload), `"exitCode":3`) {
			t.Fatalf("event = %s %s", e.SessionID, e.Payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no terminal.exited event")
	}

	// Closed from the app: nothing to announce.
	_, other := openTerminal(t, handler, alice, "")
	do(handler, "DELETE", "/api/v1/terminal/sessions/"+other, alice, "")
	select {
	case e := <-sub.Events():
		if e.Type == "terminal.exited" {
			t.Fatalf("closing from the app announced an exit: %s", e.Payload)
		}
	case <-time.After(1500 * time.Millisecond):
	}
}
