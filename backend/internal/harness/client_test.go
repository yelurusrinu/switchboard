package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mockBridge is a fake harness API server. The PRD requires the Manager to be
// testable without a live jcode, and these tests are what make that true: the
// full handshake, correlation, and event path run against a socket this file
// controls.
type mockBridge struct {
	t        *testing.T
	listener net.Listener
	path     string

	// handle answers a request frame. Returning nil sends no reply, which is how
	// send_message behaves upstream.
	handle func(req map[string]any) []map[string]any
}

func newMockBridge(t *testing.T, handle func(map[string]any) []map[string]any) *mockBridge {
	t.Helper()

	// A Unix socket path has a hard length limit, so a short temp dir is used
	// rather than the default long one.
	dir, err := os.MkdirTemp("", "hb")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "s.sock")

	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen on %s: %v", path, err)
	}

	bridge := &mockBridge{t: t, listener: listener, path: path, handle: handle}
	go bridge.serve()

	t.Cleanup(func() {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
	})
	return bridge
}

func (b *mockBridge) serve() {
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return
		}
		go b.handleConn(conn)
	}
}

func (b *mockBridge) handleConn(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req map[string]any
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}

		for _, reply := range b.handle(req) {
			// Correlation is the server echoing the client's id as reply_to. A
			// frame the handler marks as an event carries no reply_to.
			if _, isEvent := reply["__event"]; isEvent {
				delete(reply, "__event")
			} else if id, ok := req["id"]; ok {
				reply["reply_to"] = id
			}
			reply["v"] = 1
			encoded, err := json.Marshal(reply)
			if err != nil {
				continue
			}
			if _, err := conn.Write(append(encoded, '\n')); err != nil {
				return
			}
		}
	}
}

// helloOnly answers the handshake and nothing else.
func helloOnly(req map[string]any) []map[string]any {
	if req["req"] == "hello" {
		return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"sessions", "streaming"}}}
	}
	return nil
}

func TestDialCompletesHandshakeAndReportsCapabilities(t *testing.T) {
	bridge := newMockBridge(t, helloOnly)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if client.Server != "mock/1.0" || client.Version != 1 {
		t.Errorf("server=%q version=%d", client.Server, client.Version)
	}
	if !client.Supports("streaming") {
		t.Error("expected the streaming capability")
	}
	// Capability checks must be honest about absence: the real bridge omits
	// "permissions", and a client that assumes it waits forever.
	if client.Supports("permissions") {
		t.Error("must not report a capability the server did not advertise")
	}
}

/**
 * A transcript that belongs to another session must be refused.
 *
 * History is scoped by the connection's attachment, and `attach_session`
 * replaces that attachment rather than adding to one, so a reused connection
 * can answer for whichever session attached last. That is how one session came
 * to render another's conversation: the reply arrived under the requested id
 * and was displayed unchecked.
 *
 * The frame states which session it is really for, so this is verifiable rather
 * than a matter of trust. Showing someone else's transcript is worse than
 * showing an error.
 */
func TestGetHistoryRefusesAnotherSessionsTranscript(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "get_history":
			// The bridge answers for a session the caller did not ask about.
			return []map[string]any{{
				"ev":         "history",
				"session_id": "session_other_2",
				"messages":   []map[string]any{{"role": "user", "content": "someone else's words"}},
			}}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	msgs, err := client.GetHistory(ctx, "session_mine_1")
	if !errors.Is(err, ErrSessionMismatch) {
		t.Fatalf("error = %v, want ErrSessionMismatch", err)
	}
	if msgs != nil {
		t.Errorf("returned %d messages from another session", len(msgs))
	}
}

// An older bridge omits session_id. Refusing there would break history on every
// such build for a mismatch that cannot be proven, so absence is allowed.
func TestGetHistoryAcceptsAFrameWithNoSessionID(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "get_history":
			return []map[string]any{{
				"ev":       "history",
				"messages": []map[string]any{{"role": "user", "content": "hello"}},
			}}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	msgs, err := client.GetHistory(ctx, "session_mine_1")
	if err != nil {
		t.Fatalf("an unlabelled frame must still be accepted: %v", err)
	}
	if len(msgs) != 1 {
		t.Errorf("messages = %d, want 1", len(msgs))
	}
}

func TestRequestsAreCorrelatedByReplyTo(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "list_sessions":
			return []map[string]any{{"ev": "sessions", "sessions": []map[string]any{
				{"session_id": "a", "status": "idle", "working_dir": "/x"},
				{"session_id": "b", "status": "running"},
			}}}
		case "ping":
			return []map[string]any{{"ev": "pong"}}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	sessions, err := client.ListSessions(ctx, false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(sessions) != 2 || sessions[0].SessionID != "a" || sessions[1].Status != "running" {
		t.Errorf("unexpected sessions: %+v", sessions)
	}
	if err := client.Ping(ctx); err != nil {
		t.Errorf("ping: %v", err)
	}
}

func TestAttachSessionWithTakeoverSendsTakeoverFlag(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			if req["allow_session_takeover"] != true {
				return []map[string]any{{"ev": "error", "code": "invalid_request", "message": "missing takeover flag"}}
			}
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": "s1", "status": "idle"}}}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	info, err := client.AttachSessionWithTakeover(ctx, "s1", true)
	if err != nil {
		t.Fatalf("force attach: %v", err)
	}
	if info == nil || info.SessionID != "s1" {
		t.Fatalf("attached session = %+v", info)
	}
}

func TestErrorFrameBecomesTypedError(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		return []map[string]any{{"ev": "error", "code": "unknown_session", "message": "no such session"}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	_, err = client.GetHistory(ctx, "nope")
	if err == nil {
		t.Fatal("expected an error")
	}
	harnessErr, ok := err.(*Error)
	if !ok {
		t.Fatalf("expected *harness.Error, got %T", err)
	}
	if harnessErr.Code != ErrUnknownSession {
		t.Errorf("code = %q", harnessErr.Code)
	}
}

// Stream events, which carry no reply_to, must reach Events() and never be
// mistaken for a reply.
func TestStreamEventsAreDelivered(t *testing.T) {
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "send_message":
			return []map[string]any{
				{"ev": "message_accepted", "session_id": "a", "__event": true},
				{"ev": "text_delta", "session_id": "a", "text": "Hel", "__event": true},
				{"ev": "text_delta", "session_id": "a", "text": "lo", "__event": true},
				{"ev": "token_usage", "session_id": "a", "input": 5, "output": 2, "__event": true},
				{"ev": "turn_done", "session_id": "a", "__event": true},
			}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := client.SendMessage("a", "hi", false); err != nil {
		t.Fatalf("send: %v", err)
	}

	var text string
	var usage int64
	deadline := time.After(3 * time.Second)
	order := []string{}

	for {
		select {
		case frame, ok := <-client.Events():
			if !ok {
				t.Fatal("event channel closed early")
			}
			order = append(order, frame.Ev)
			switch frame.Ev {
			case EvTextDelta:
				text += frame.Text
			case EvTokenUsage:
				usage = frame.OutputTokens()
			case EvTurnDone:
				if text != "Hello" {
					t.Errorf("text = %q, want %q", text, "Hello")
				}
				if usage != 2 {
					t.Errorf("usage output = %d, want 2", usage)
				}
				want := []string{"message_accepted", "text_delta", "text_delta", "token_usage", "turn_done"}
				if len(order) != len(want) {
					t.Fatalf("event order = %v, want %v", order, want)
				}
				for i := range want {
					if order[i] != want[i] {
						t.Fatalf("event order = %v, want %v", order, want)
					}
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out; saw %v", order)
		}
	}
}

func TestRequestTimesOutWhenServerNeverReplies(t *testing.T) {
	bridge := newMockBridge(t, helloOnly)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, RequestTimeout: 150 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if _, err := client.ListSessions(ctx, false); err == nil {
		t.Fatal("expected a timeout")
	}
}

func TestDialFailsCleanlyWhenSocketIsMissing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// A missing bridge is a normal, reportable state, not a panic.
	if _, err := Dial(ctx, DialOptions{SocketPath: filepath.Join(t.TempDir(), "absent.sock")}); err == nil {
		t.Fatal("expected an error dialing a missing socket")
	}
}

func TestSocketPathHonoursEnvironmentOverride(t *testing.T) {
	t.Setenv("JCODE_API_SOCKET", "/custom/path.sock")
	if got := APISocketPath(); got != "/custom/path.sock" {
		t.Errorf("APISocketPath() = %q", got)
	}

	t.Setenv("JCODE_API_SOCKET", "")
	t.Setenv("JCODE_RUNTIME_DIR", "/runtime")
	if got := APISocketPath(); got != "/runtime/jcode-api.sock" {
		t.Errorf("APISocketPath() = %q, want /runtime/jcode-api.sock", got)
	}
}

// A real session on this machine holds a 24 MB transcript, and get_history
// returns it as one frame. The reader used to be a bufio.Scanner with a 16 MB
// cap, which does not merely truncate: it fails the whole connection, so the
// session showed "No messages yet" and every later request on that connection
// failed too. Frames must not have a size ceiling chosen in advance.
func TestOversizedFrameIsDeliveredRatherThanKillingTheConnection(t *testing.T) {
	// Comfortably past the old 16 MB limit.
	huge := make([]byte, 20*1024*1024)
	for i := range huge {
		huge[i] = 'a'
	}
	content := string(huge)

	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "get_history":
			return []map[string]any{{
				"ev":       "history",
				"messages": []map[string]any{{"role": "assistant", "content": content}},
			}}
		case "ping":
			return []map[string]any{{"ev": "pong"}}
		}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	messages, err := client.GetHistory(ctx, "s1")
	if err != nil {
		t.Fatalf("get_history on a large transcript: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if len(messages[0].Content) != len(content) {
		t.Fatalf("content = %d bytes, want %d", len(messages[0].Content), len(content))
	}

	// The connection must still be usable: the original failure poisoned it for
	// every later request, which is what made the session unopenable rather than
	// merely slow.
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("connection unusable after a large frame: %v", err)
	}
}

/*
 * search_text and read_file.
 *
 * The request names and their failure modes come from probing the running
 * bridge rather than from documentation, and both surprised: the search
 * parameter is "query" (sending "pattern" yields "query must not be empty",
 * naming neither cause nor fix), and the read request is "read_file" while
 * read_text, list_dir, list_files and stat_file do not exist at all. The
 * bridge advertises a "session_files" capability, which is the capability's
 * name and not a request.
 */

// wantReq is the request the mock will answer. Anything else gets the real
// bridge's "unknown request" error, so a client that sends a name the bridge
// does not implement fails here exactly as it would in production. Without
// this the mock answered anything and read_text looked as good as read_file.
func searchBridge(t *testing.T, wantReq string, reply map[string]any) *Client {
	t.Helper()
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		if req["req"] != wantReq {
			return []map[string]any{{
				"ev": "error", "message": "unknown request: " + req["req"].(string),
			}}
		}
		return []map[string]any{reply}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func TestSearchTextReturnsMatches(t *testing.T) {
	client := searchBridge(t, "search_text", map[string]any{
		"ev": "text_matches",
		"matches": []map[string]any{
			{"path": "web/src/app.ts", "line": 11, "column": 3, "preview": "  orderReasoning,"},
		},
	})

	matches, err := client.SearchText(context.Background(), "s1", "orderReasoning", "", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	got := matches[0]
	if got.Path != "web/src/app.ts" || got.Line != 11 || got.Column != 3 {
		t.Errorf("match = %+v", got)
	}
	if got.Preview != "  orderReasoning," {
		t.Errorf("preview = %q", got.Preview)
	}
}

// "query", not "pattern". The bridge answers a "pattern" with "query must not
// be empty", which describes neither the cause nor the fix.
func TestSearchTextSendsTheQueryParameter(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "text_matches", "matches": []map[string]any{}}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.SearchText(ctx, "s1", "needle", "", 7); err != nil {
		t.Fatalf("search: %v", err)
	}

	req := <-seen
	if req["req"] != "search_text" {
		t.Errorf("req = %v, want search_text", req["req"])
	}
	if req["query"] != "needle" {
		t.Errorf("query = %v, want needle", req["query"])
	}
	if _, ok := req["pattern"]; ok {
		t.Error("sent `pattern`, which the bridge rejects as an empty query")
	}
	if req["limit"] != float64(7) {
		t.Errorf("limit = %v, want 7", req["limit"])
	}
}

// A limit of zero means "the bridge decides" rather than "return nothing".
func TestSearchTextOmitsAnUnsetLimit(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "text_matches", "matches": []map[string]any{}}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.SearchText(ctx, "s1", "needle", "", 0); err != nil {
		t.Fatalf("search: %v", err)
	}
	if _, ok := (<-seen)["limit"]; ok {
		t.Error("an unset limit was sent, which asks the bridge for zero results")
	}
}

// Empty, not nil: an empty result is a normal answer and must encode as [].
func TestSearchTextReturnsEmptyRatherThanNil(t *testing.T) {
	client := searchBridge(t, "search_text", map[string]any{"ev": "text_matches"})

	matches, err := client.SearchText(context.Background(), "s1", "nothing", "", 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if matches == nil {
		t.Fatal("nil matches encode as JSON null rather than []")
	}
	if len(matches) != 0 {
		t.Errorf("got %d matches, want 0", len(matches))
	}
}

// The real message when the session was never attached. It names the session
// and reads as though the session is missing, so it is surfaced verbatim.
func TestSearchTextSurfacesTheNotAttachedError(t *testing.T) {
	client := searchBridge(t, "search_text", map[string]any{
		"ev":      "error",
		"message": "not attached to session `s1`; call attach_session",
	})

	if _, err := client.SearchText(context.Background(), "s1", "needle", "", 5); err == nil {
		t.Fatal("want an error when the session is not attached")
	} else if !strings.Contains(err.Error(), "attach_session") {
		t.Errorf("error lost the bridge's own wording: %v", err)
	}
}

func TestReadFileReturnsContent(t *testing.T) {
	client := searchBridge(t, "read_file", map[string]any{
		"ev": "file_content", "path": "README.md",
		"content": "# Work Manager\n", "size": 15, "truncated": false,
	})

	file, err := client.ReadFile(context.Background(), "s1", "README.md", 0)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if file.Path != "README.md" || file.Content != "# Work Manager\n" || file.Size != 15 {
		t.Errorf("file = %+v", file)
	}
	if file.Truncated {
		t.Error("truncated should be false")
	}
}

// Truncation must survive: a viewer that silently shows part of a large file
// as though it were the whole file is worse than one that says so.
func TestReadFileReportsTruncation(t *testing.T) {
	client := searchBridge(t, "read_file", map[string]any{
		"ev": "file_content", "path": "big.log",
		"content": "first bytes", "size": 9999999, "truncated": true,
	})

	file, err := client.ReadFile(context.Background(), "s1", "big.log", 0)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !file.Truncated {
		t.Error("truncation was dropped")
	}
}

// Traversal is refused by the bridge itself, so the rule lives in one place
// rather than in two that can disagree. Confirmed against the running bridge.
func TestReadFileSurfacesTheTraversalRefusal(t *testing.T) {
	client := searchBridge(t, "read_file", map[string]any{
		"ev": "error", "message": "path may not contain `..`",
	})

	if _, err := client.ReadFile(context.Background(), "s1", "../../etc/passwd", 0); err == nil {
		t.Fatal("want an error for a traversal attempt")
	} else if !strings.Contains(err.Error(), "..") {
		t.Errorf("error lost the reason: %v", err)
	}
}

func TestReadFileSurfacesAMissingFile(t *testing.T) {
	client := searchBridge(t, "read_file", map[string]any{
		"ev": "error", "message": "No such file or directory (os error 2)",
	})

	if _, err := client.ReadFile(context.Background(), "s1", "nope.md", 0); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

/*
 * The two optional parameters.
 *
 * Both are in the protocol mapping and both are real, verified against the
 * running bridge: `path` scoped a query that exists only under backend/ from
 * 20 matches to 0 when pointed at web/src, and `max_bytes` returned exactly
 * that many bytes with truncated set. An earlier comment here claimed `path`
 * was not accepted at all, which was a probe of mine correlating replies
 * wrongly rather than anything the bridge did.
 */

func TestSearchTextScopesToASubdirectory(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "text_matches", "matches": []map[string]any{}}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.SearchText(ctx, "s1", "needle", "backend", 5); err != nil {
		t.Fatalf("search: %v", err)
	}
	if req := <-seen; req["path"] != "backend" {
		t.Errorf("path = %v, want backend", req["path"])
	}
}

// Empty means the whole working directory, so the key must be absent rather
// than sent as "": a bridge given an empty path could scope to nothing.
func TestSearchTextOmitsAnEmptySubdirectory(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "text_matches", "matches": []map[string]any{}}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.SearchText(ctx, "s1", "needle", "", 5); err != nil {
		t.Fatalf("search: %v", err)
	}
	if _, ok := (<-seen)["path"]; ok {
		t.Error("an empty subdirectory was sent as a path")
	}
}

func TestReadFileSendsMaxBytes(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "file_content", "path": "big.log", "content": "x"}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.ReadFile(ctx, "s1", "big.log", 4096); err != nil {
		t.Fatalf("read: %v", err)
	}
	if req := <-seen; req["max_bytes"] != float64(4096) {
		t.Errorf("max_bytes = %v, want 4096", req["max_bytes"])
	}
}

// Zero leaves the cap to the bridge. Sent as 0 it would ask for no bytes.
func TestReadFileOmitsAnUnsetMaxBytes(t *testing.T) {
	seen := make(chan map[string]any, 4)
	bridge := newMockBridge(t, func(req map[string]any) []map[string]any {
		if req["req"] == "hello" {
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		}
		seen <- req
		return []map[string]any{{"ev": "file_content", "path": "a.txt", "content": "x"}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, DialOptions{SocketPath: bridge.path, ClientName: "test"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	if _, err := client.ReadFile(ctx, "s1", "a.txt", 0); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, ok := (<-seen)["max_bytes"]; ok {
		t.Error("an unset cap was sent, which asks the bridge for zero bytes")
	}
}
