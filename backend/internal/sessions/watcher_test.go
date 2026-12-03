package sessions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

// startMockBridge runs a fake harness API server for watcher tests.
func startMockBridge(t *testing.T, handle func(map[string]any) []map[string]any) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "wb")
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

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// The critical safety property: the harness answers attach_session for an
// unknown id with whatever session that connection already has, so a Watcher
// that trusts the reply would stream and send to the wrong session. It must
// refuse instead.
func TestWatcherRejectsAttachToADifferentSession(t *testing.T) {
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			// Mirror the real bridge: report a different session, not an error.
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": "someone-elses-session", "status": "idle",
			}}}
		}
		return nil
	})

	bus := events.NewBus()
	watcher := NewWatcher("the-session-i-asked-for", socket, bus, quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := watcher.Start(ctx)
	if err == nil {
		t.Fatal("Start must fail when the harness attaches a different session")
	}
	if !errors.Is(err, ErrSessionMismatch) {
		t.Fatalf("error = %v, want ErrSessionMismatch", err)
	}
	if got := MapHarnessError(err); got == CodeSessionNotFound {
		// Mapping goes through the API layer's errors.Is check, not the harness
		// code, so this only documents that it is not a harness error.
		t.Log("mismatch is surfaced as a Manager-level error, not a harness code")
	}
}

func TestWatcherAttachesAndTranslatesEvents(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0", "capabilities": []string{"streaming"}}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle", "working_dir": "/work", "title": "My session",
			}}}
		case "get_runtime_info":
			return []map[string]any{{"ev": "runtime_info", "session_id": sessionID, "provider": "Claude", "model": "claude-sonnet-5"}}
		case "send_message":
			return []map[string]any{
				{"ev": "message_accepted", "session_id": sessionID, "__event": true},
				{"ev": "text_delta", "session_id": sessionID, "text": "hi", "__event": true},
				// The model's thinking, which the transcript shows collapsed.
				{"ev": "reasoning_delta", "session_id": sessionID, "text": "weighing it up", "__event": true},
				{"ev": "reasoning_done", "session_id": sessionID, "duration_secs": 1.5, "__event": true},
				{"ev": "tool_start", "session_id": sessionID, "call_id": "c1", "name": "bash", "__event": true},
				{"ev": "tool_done", "session_id": sessionID, "call_id": "c1", "name": "bash", "output": "done", "__event": true},
				{"ev": "token_usage", "session_id": sessionID, "input": 100, "output": 20, "__event": true},
				{"ev": "turn_done", "session_id": sessionID, "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	snapshot := watcher.Snapshot()
	if snapshot.Title != "My session" || snapshot.WorkingDir != "/work" {
		t.Errorf("snapshot did not take attach data: %+v", snapshot)
	}
	if snapshot.Provider != "Claude" || snapshot.Model != "claude-sonnet-5" {
		t.Errorf("snapshot did not take runtime info: %+v", snapshot)
	}
	if snapshot.Freshness != FreshnessLive {
		t.Errorf("freshness = %q, want LIVE while connected", snapshot.Freshness)
	}

	if err := watcher.Send("go"); err != nil {
		t.Fatalf("send: %v", err)
	}

	seen := map[string]int{}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			seen[env.Type]++
			if env.Type == events.TypeTurnCompleted {
				for _, want := range []string{
					events.TypeTurnStarted,
					events.TypeTextDelta,
					/*
					 * The reasoning pair, which nothing asserted before.
					 *
					 * The watcher forwards both and the transcript model
					 * handles them, but no test ran the path, so a rename or a
					 * dropped case would have gone unnoticed until someone
					 * opened a session on a reasoning model and found the
					 * block missing.
					 */
					events.TypeReasoningDelta,
					events.TypeReasoningDone,
					events.TypeToolStarted,
					events.TypeToolCompleted,
					events.TypeUsageUpdated,
				} {
					if seen[want] == 0 {
						t.Errorf("never saw %s (saw %v)", want, seen)
					}
				}
				usage := watcher.Snapshot().Usage
				if usage.Input != 100 || usage.Output != 20 {
					t.Errorf("usage = %+v, want input 100 output 20", usage)
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out; saw %v", seen)
		}
	}
}

// A failed tool must raise attention, because a silent failure is exactly what
// the operator needs to notice.
func TestWatcherRaisesAttentionOnToolFailure(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}}}
		case "send_message":
			return []map[string]any{
				{"ev": "message_accepted", "session_id": sessionID, "__event": true},
				{"ev": "tool_start", "session_id": sessionID, "call_id": "c1", "name": "bash", "__event": true},
				{"ev": "tool_done", "session_id": sessionID, "call_id": "c1", "name": "bash", "output": "", "error": "exit 1", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("go"); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type == events.TypeToolFailed {
				// Attention persists until acknowledged.
				attention := watcher.Snapshot().Attention
				if len(attention) == 0 {
					t.Error("a tool failure must raise attention")
				}
				watcher.Acknowledge()
				if len(watcher.Snapshot().Attention) != 0 {
					t.Error("Acknowledge must clear attention")
				}
				return
			}
		case <-deadline:
			t.Fatal("never saw tool.failed")
		}
	}
}

// An error frame must surface a stable code and must not put the raw provider
// payload in the primary message.
func TestWatcherMapsErrorFramesToStableCodes(t *testing.T) {
	const sessionID = "s1"
	rawProviderError := `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}}}
		case "send_message":
			return []map[string]any{
				{"ev": "message_accepted", "session_id": sessionID, "__event": true},
				{"ev": "error", "session_id": sessionID, "code": "internal", "message": rawProviderError, "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("go"); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type != events.TypeSessionError {
				continue
			}
			var payload struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Detail  string `json:"detail"`
			}
			if err := json.Unmarshal(env.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Message == rawProviderError {
				t.Error("the raw provider payload must not be the primary message")
			}
			if payload.Detail != rawProviderError {
				t.Error("the raw payload should still be available as detail")
			}
			if watcher.State() != StateError {
				t.Errorf("state = %q, want ERROR", watcher.State())
			}
			return
		case <-deadline:
			t.Fatal("never saw session.error")
		}
	}
}

// rename_session is session-scoped: it must go over the watcher's attached
// connection. Routing it through the never-attached control connection returned
// unknown_session in production, and the reply is `ok`, not `session_renamed`.
func TestWatcherRenameUsesTheAttachedConnection(t *testing.T) {
	const sessionID = "s1"
	renamed := make(chan string, 1)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}}}
		case "rename_session":
			title, _ := req["title"].(string)
			renamed <- title
			// The live bridge replies ok, despite what the SDK types suggest.
			return []map[string]any{{"ev": "ok"}}
		}
		return nil
	})

	bus := events.NewBus()
	watcher := NewWatcher(sessionID, socket, bus, quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Rename(ctx, "a new title"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	select {
	case title := <-renamed:
		if title != "a new title" {
			t.Errorf("title sent = %q", title)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("rename_session was never sent")
	}
}

func TestWatcherStartFailsWhenBridgeIsAbsent(t *testing.T) {
	bus := events.NewBus()
	watcher := NewWatcher("s1", filepath.Join(t.TempDir(), "absent.sock"), bus, quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := watcher.Start(ctx); err == nil {
		t.Fatal("expected failure when the bridge socket is absent")
	}
	if got := MapHarnessError(errors.New("dial harness socket: no such file")); got != CodeServerNotFound {
		t.Errorf("dial failure mapped to %q", got)
	}
}

var _ = harness.APIVersionMajor

// A turn the user started in a terminal window must show as running here.
//
// This is the bug as reported: a session generating in a jcode terminal read
// "idle" in the web UI. The watcher was receiving that turn's text deltas and
// tool frames the whole time, but only ever set RUNNING from `message_accepted`,
// which the bridge sends to the connection that submitted the message. This
// Manager did not submit it, so it never saw one.
//
// The mock therefore emits streaming frames from attach_session, with no
// acceptance anywhere, which is exactly the shape of a turn driven elsewhere.
func TestWatcherReportsRunningForATurnStartedElsewhere(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{
				{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}},
				// No message_accepted: this Manager did not start the turn.
				{"ev": "text_delta", "session_id": sessionID, "text": "thinking", "__event": true},
				{"ev": "tool_start", "session_id": sessionID, "call_id": "c1", "name": "bash", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	deadline := time.After(5 * time.Second)
	for {
		if watcher.State() == StateRunning {
			return
		}
		select {
		case <-subscriber.Events():
		case <-deadline:
			t.Fatalf("state = %q, want RUNNING: streaming output is proof the agent is working",
				watcher.State())
		}
	}
}

// Streaming must not overwrite a state the user needs to see. An error is the
// case that matters: a late delta arriving after a failure would otherwise
// repaint the session as healthy.
func TestWatcherStreamingDoesNotMaskAnError(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{
				{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}},
				{"ev": "error", "session_id": sessionID, "code": "internal", "message": "provider refused", "__event": true},
				{"ev": "text_delta", "session_id": sessionID, "text": "trailing", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	// Wait for the trailing delta to have been processed, then assert the error
	// survived it.
	deadline := time.After(5 * time.Second)
	for seen := 0; seen < 2; {
		select {
		case <-subscriber.Events():
			seen++
		case <-deadline:
			t.Fatal("timed out waiting for the error and the trailing delta")
		}
	}
	if got := watcher.State(); got != StateError {
		t.Errorf("state = %q, want ERROR to survive a trailing delta", got)
	}
}

// A guessed running state must expire when nothing renews it.
//
// Reported: a session that had finished still showed as running. Attaching to a
// session that looked busy seeds RUNNING, and only a frame clears it, so a
// session that finished just before the Manager attached sends nothing and the
// guess froze. The reported session sat RUNNING with zero token usage and no
// event ever received, long after jcode had stopped writing to it.
func TestSeededRunningStateExpires(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			// Attaches and then says nothing ever again, which is what a session
			// that has already finished does.
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id": sessionID, "status": "idle",
			}}}
		}
		return nil
	})

	bus := events.NewBus()
	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	// Seeded as though jcode had written to it moments before we attached.
	watcher.seedRunningFrom(time.Now().UnixMilli())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	if got := watcher.Snapshot().State; got != StateRunning {
		t.Fatalf("state on open = %q, want RUNNING: the seed is what makes an in-flight turn visible", got)
	}

	// Age the guess past its window without any frame arriving.
	watcher.mu.Lock()
	watcher.inferredAt = time.Now().Add(-2 * RunningWindow)
	watcher.mu.Unlock()

	if got := watcher.Snapshot().State; got != StateIdle {
		t.Errorf("state = %q, want IDLE: a guess nothing renewed must not last forever", got)
	}
}

// Streaming output means the guess was right, and a session that is genuinely
// working must not lapse to idle underneath the user mid-turn.
func TestObservedRunningStateDoesNotExpire(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{
				{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}},
				{"ev": "text_delta", "session_id": sessionID, "text": "working", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(64)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.seedRunningFrom(time.Now().UnixMilli())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	// Wait for the delta to be handled.
	deadline := time.After(5 * time.Second)
	for {
		watcher.mu.RLock()
		cleared := watcher.inferredAt.IsZero()
		watcher.mu.RUnlock()
		if cleared {
			break
		}
		select {
		case <-subscriber.Events():
		case <-deadline:
			t.Fatal("the delta never cleared the guess")
		}
	}

	if got := watcher.Snapshot().State; got != StateRunning {
		t.Errorf("state = %q, want RUNNING: output was observed, not guessed", got)
	}
}

/**
 * A turn that streams and then goes silent must not stay RUNNING forever.
 *
 * Reported live: a session sat RUNNING for twelve hours with
 * `currentActivity: "streaming"`, while `list_sessions` said its last write was
 * twelve hours ago. Its last frame was a failed tool call, and `turn_done`
 * never came.
 *
 * That is not an exotic failure. The queue-flush code a few hundred lines above
 * already documents it as measured behaviour: a connection whose send was
 * refused stops receiving `turn_done` for that turn, so the queue drains on
 * observed quiet rather than waiting for a frame that never arrives. The state
 * machine had no equivalent, and `markStreaming` cleared the expiry outright,
 * so the only path back to IDLE was the frame that was missing.
 *
 * The fix must not reintroduce the opposite bug, which is why
 * `TestObservedRunningStateDoesNotExpire` above stays: a session that is
 * genuinely mid-turn keeps streaming, so its silence never reaches the window.
 */
func TestStreamingRunningLapsesWhenTheTurnNeverEnds(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{
				{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "idle"}},
				// Streams, then a tool fails, then nothing. No turn_done, which
				// is exactly the shape of the reported session.
				{"ev": "text_delta", "session_id": sessionID, "text": "working", "__event": true},
				{"ev": "tool_done", "session_id": sessionID, "call_id": "c1", "name": "bash",
					"error": "exit 1", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(64)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer watcher.Stop()

	// Wait until the stream has been seen and the watcher believes it running.
	deadline := time.After(5 * time.Second)
	for watcher.Snapshot().State != StateRunning {
		select {
		case <-subscriber.Events():
		case <-deadline:
			t.Fatal("the delta never moved the watcher to RUNNING")
		}
	}

	// Now the socket goes quiet, as it did on the reported session. Age the
	// last frame past the window rather than sleeping for it.
	watcher.mu.Lock()
	watcher.lastSeen = time.Now().Add(-2 * RunningWindow).UTC()
	watcher.mu.Unlock()

	snap := watcher.Snapshot()
	if snap.State != StateIdle {
		t.Errorf("state = %q, want IDLE: the turn went silent and never completed", snap.State)
	}
	// And it must say it is a deduction, because nothing was observed ending.
	if snap.StateSource != StateSourceInferred {
		t.Errorf("stateSource = %q, want INFERRED: silence is absence of evidence", snap.StateSource)
	}
	// The activity label is part of the same lie: "streaming" beside an idle
	// session is what made the UI look alive.
	if snap.CurrentActivity != "" {
		t.Errorf("currentActivity = %q, want empty once the turn has lapsed", snap.CurrentActivity)
	}
}

// The session page used to disagree with the sidebar: the list applied the
// transcript-inferred directory, but opening the session attached, and the
// attach reply's launch directory overwrote it. A session run in
// idg-integration-hub snapped back to "backend" on click.
func TestPinnedWorkingDirSurvivesAttach(t *testing.T) {
	const sessionID = "s1"
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id":  sessionID,
				"status":      "idle",
				"working_dir": "/launched/from/backend",
			}}}
		}
		return nil
	})

	watcher := NewWatcher(sessionID, socket, events.NewBus(), quietLogger())
	watcher.pinWorkingDir("/where/work/happened")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if got := watcher.Snapshot().WorkingDir; got != "/where/work/happened" {
		t.Errorf("WorkingDir = %q, want the inferred dir to outrank the launch dir", got)
	}
}

// Nothing is invented: a transcript that never moved leaves jcode in charge.
func TestUnpinnedWorkingDirComesFromTheHarness(t *testing.T) {
	const sessionID = "s1"
	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{
				"session_id":  sessionID,
				"status":      "idle",
				"working_dir": "/launched/from/backend",
			}}}
		}
		return nil
	})

	watcher := NewWatcher(sessionID, socket, events.NewBus(), quietLogger())
	watcher.pinWorkingDir("")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if got := watcher.Snapshot().WorkingDir; got != "/launched/from/backend" {
		t.Errorf("WorkingDir = %q, want the harness value", got)
	}
}

// A prompt sent while a turn is running is refused, and jcode drops it.
//
// Verified live: jcode answers such a send with `message_accepted` and then
// `error/internal "Already processing a message"`, and the text never reaches
// the transcript. So the refusal must neither be reported as a session error,
// which would blame the user for normal typing, nor be believed to be a queue,
// which would silently lose the message. The Manager holds it and re-sends.
func TestWatcherResendsAPromptRefusedMidTurn(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			// The first prompt is refused the way a busy jcode refuses one; the
			// resend after the turn ends is accepted.
			if content == "second prompt" && len(sends) == 1 {
				return []map[string]any{
					{"ev": "error", "session_id": sessionID, "code": "internal",
						"message": "Already processing a message", "__event": true},
				}
			}
			return []map[string]any{{"ev": "message_accepted", "session_id": sessionID, "__event": true}}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("second prompt"); err != nil {
		t.Fatal(err)
	}

	// The refusal must not look like a fault.
	deadline := time.After(5 * time.Second)
	sawQueued := false
	for !sawQueued {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			switch env.Type {
			case events.TypeSessionError:
				t.Fatal("a refused prompt must not be reported as a session error")
			case events.TypeMessageQueued:
				if watcher.State() == StateError {
					t.Error("state = ERROR, want the session left alone")
				}
				for _, reason := range watcher.Snapshot().Attention {
					if reason == AttentionError {
						t.Error("a refused prompt must not raise an error badge")
					}
				}
				sawQueued = true
			}
		case <-deadline:
			t.Fatal("never saw session.message_queued")
		}
	}

	// Drain the first send. The resend is driven by the session going quiet
	// rather than by turn_done, which never arrives on a refused connection, so
	// this waits past the quiet window instead of poking an event in.
	<-sends

	select {
	case content := <-sends:
		if content != "second prompt" {
			t.Errorf("resent %q, want the prompt jcode dropped", content)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the dropped prompt was never re-sent, so it is lost")
	}
}

// A queued prompt is not just held, it is visible: the Manager exposes it on
// the snapshot so the UI can list it, and a user can act on it before the
// turn that would otherwise flush it ends.
func TestQueuedPromptAppearsOnSnapshot(t *testing.T) {
	const sessionID = "s1"

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		case "cancel":
			return []map[string]any{{"ev": "ok", "session_id": sessionID}}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("queued prompt"); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type == events.TypeMessageQueued {
				goto queued
			}
		case <-deadline:
			t.Fatal("never saw session.message_queued")
		}
	}
queued:

	snap := watcher.Snapshot()
	if len(snap.Queued) != 1 {
		t.Fatalf("Snapshot().Queued has %d entries, want 1", len(snap.Queued))
	}
	if snap.Queued[0].Content != "queued prompt" {
		t.Errorf("queued content = %q, want %q", snap.Queued[0].Content, "queued prompt")
	}
	if snap.Queued[0].ID == "" {
		t.Error("queued message has no ID, so the UI could not target it for delete/force-push")
	}
}

// Deleting a queued prompt removes it without ever sending it, and the
// removal is announced so a client watching the queue does not have to poll.
func TestRemoveQueuedPromptDropsItWithoutSending(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("to be deleted"); err != nil {
		t.Fatal(err)
	}
	<-sends // the refused attempt

	var id string
	deadline := time.After(5 * time.Second)
	for id == "" {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type == events.TypeMessageQueued {
				snap := watcher.Snapshot()
				if len(snap.Queued) == 1 {
					id = snap.Queued[0].ID
				}
			}
		case <-deadline:
			t.Fatal("never saw session.message_queued")
		}
	}

	if err := watcher.RemoveQueued(id); err != nil {
		t.Fatalf("RemoveQueued: %v", err)
	}
	if got := len(watcher.Snapshot().Queued); got != 0 {
		t.Errorf("queue depth after remove = %d, want 0", got)
	}

	// Give any stray resend a moment to prove it does not happen.
	select {
	case content := <-sends:
		t.Errorf("deleted prompt was sent anyway: %q", content)
	case <-time.After(1 * time.Second):
	}
}

// Force-pushing a queued prompt interrupts the running turn, sends the
// prompt, and removes it from the queue: the three effects the button
// promises, verified as one unit so a partial failure (interrupted but
// never sent, say) cannot pass by accident.
func TestForcePushInterruptsSendsAndDequeues(t *testing.T) {
	const sessionID = "s1"
	var sawCancel bool
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "cancel":
			sawCancel = true
			return []map[string]any{{"ev": "ok", "session_id": sessionID}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			if !sawCancel {
				// Still busy until the interrupt lands, exactly like jcode.
				return []map[string]any{
					{"ev": "error", "session_id": sessionID, "code": "internal",
						"message": "Already processing a message", "__event": true},
				}
			}
			return []map[string]any{{"ev": "message_accepted", "session_id": sessionID, "__event": true}}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("force me"); err != nil {
		t.Fatal(err)
	}
	<-sends // the refused first attempt

	var id string
	deadline := time.After(5 * time.Second)
	for id == "" {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type == events.TypeMessageQueued {
				snap := watcher.Snapshot()
				if len(snap.Queued) == 1 {
					id = snap.Queued[0].ID
				}
			}
		case <-deadline:
			t.Fatal("never saw session.message_queued")
		}
	}

	if err := watcher.ForcePushQueued(ctx, id); err != nil {
		t.Fatalf("ForcePushQueued: %v", err)
	}
	if !sawCancel {
		t.Error("force-push did not interrupt the running turn")
	}

	select {
	case content := <-sends:
		if content != "force me" {
			t.Errorf("resent %q, want the forced prompt", content)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("force-push never sent the prompt")
	}

	if got := len(watcher.Snapshot().Queued); got != 0 {
		t.Errorf("queue depth after force-push = %d, want 0", got)
	}
}

// queueTwoRefusedPrompts drives the mock bridge until both prompts have been
// refused and held, returning their ids in queue order.
//
// One at a time, waiting for each to land in the queue before sending the next.
// The watcher tracks a single in-flight prompt, because jcode's refusal frame
// carries no content of its own and that field is how the refusal is matched
// back to the text that caused it. Two sends in quick succession overwrite it
// and only one prompt is ever queued, which is a property of the real client
// too: a person cannot type two prompts in the same millisecond.
//
// The wait is on the bus rather than a sleep: the queue entry is created when
// the refusal frame is processed, which is a different goroutine from the Send
// that provoked it, so reading the snapshot straight after Send is a race.
func queueTwoRefusedPrompts(
	t *testing.T,
	watcher *Watcher,
	subscriber *events.Subscriber,
	sends chan string,
	first, second string,
) []string {
	t.Helper()
	for i, content := range []string{first, second} {
		if err := watcher.Send(content); err != nil {
			t.Fatal(err)
		}
		<-sends // the refused attempt

		want := i + 1
		deadline := time.After(5 * time.Second)
		for len(watcher.Snapshot().Queued) < want {
			select {
			case _, ok := <-subscriber.Events():
				if !ok {
					t.Fatal("bus closed")
				}
			case <-deadline:
				t.Fatalf("prompt %d never reached the queue", want)
			}
		}
	}

	snap := watcher.Snapshot()
	return []string{snap.Queued[0].ID, snap.Queued[1].ID}
}

// Editing a queued prompt rewrites it where it stands.
//
// Position is the point. Correcting a prompt by deleting it and sending a
// replacement puts the new text at the *back* of the queue, so fixing a typo in
// the first of two held prompts would silently swap the order the agent runs
// them in. This asserts the content changed and the order did not.
func TestEditQueuedRewritesInPlaceAndKeepsOrder(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	ids := queueTwoRefusedPrompts(t, watcher, subscriber, sends, "frist prompt", "second prompt")

	if err := watcher.EditQueued(ids[0], "first prompt"); err != nil {
		t.Fatalf("EditQueued: %v", err)
	}

	snap := watcher.Snapshot()
	if len(snap.Queued) != 2 {
		t.Fatalf("queue depth after edit = %d, want 2: editing must not add or remove", len(snap.Queued))
	}
	if snap.Queued[0].Content != "first prompt" {
		t.Errorf("first queued content = %q, want the corrected text", snap.Queued[0].Content)
	}
	if snap.Queued[0].ID != ids[0] {
		t.Errorf("first queued id = %q, want %q: the entry must keep its identity", snap.Queued[0].ID, ids[0])
	}
	if snap.Queued[1].Content != "second prompt" {
		t.Errorf("second queued content = %q, want it untouched", snap.Queued[1].Content)
	}

	// Nothing may reach the agent: this edits text that is still being held.
	select {
	case content := <-sends:
		t.Errorf("editing sent %q to the agent; it should only rewrite the held prompt", content)
	case <-time.After(500 * time.Millisecond):
	}
}

// The edit is announced, so a second browser watching the same session sees the
// correction without waiting for a snapshot refetch. Neither of the existing
// queue events says this happened: the entry did not join or leave the queue.
func TestEditQueuedAnnouncesTheNewText(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.Send("typo"); err != nil {
		t.Fatal(err)
	}
	<-sends

	var id string
	deadline := time.After(5 * time.Second)
	for id == "" {
		select {
		case _, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if snap := watcher.Snapshot(); len(snap.Queued) == 1 {
				id = snap.Queued[0].ID
			}
		case <-deadline:
			t.Fatal("never saw the prompt queued")
		}
	}

	if err := watcher.EditQueued(id, "corrected"); err != nil {
		t.Fatalf("EditQueued: %v", err)
	}

	edited := time.After(5 * time.Second)
	for {
		select {
		case env, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if env.Type != events.TypeMessageEdited {
				continue
			}
			var payload map[string]any
			if err := json.Unmarshal(env.Payload, &payload); err != nil {
				t.Fatalf("edited event payload: %v", err)
			}
			if got, _ := payload["id"].(string); got != id {
				t.Errorf("edited event id = %q, want %q", got, id)
			}
			// The new text travels with the event: a client that only learned
			// "something changed" would have to refetch to find out what.
			if got, _ := payload["content"].(string); got != "corrected" {
				t.Errorf("edited event content = %q, want the new text", got)
			}
			return
		case <-edited:
			t.Fatal("never saw session.message_edited")
		}
	}
}

// An id this watcher does not hold is refused rather than silently ignored, so
// a stale panel cannot report success for an edit that went nowhere.
func TestEditQueuedRejectsUnknownIDAndEmptyText(t *testing.T) {
	const sessionID = "s1"
	sends := make(chan string, 8)

	socket := startMockBridge(t, func(req map[string]any) []map[string]any {
		switch req["req"] {
		case "hello":
			return []map[string]any{{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}}
		case "attach_session":
			return []map[string]any{{"ev": "attached", "session": map[string]any{"session_id": sessionID, "status": "running"}}}
		case "send_message":
			content, _ := req["content"].(string)
			sends <- content
			return []map[string]any{
				{"ev": "error", "session_id": sessionID, "code": "internal",
					"message": "Already processing a message", "__event": true},
			}
		}
		return nil
	})

	bus := events.NewBus()
	subscriber := bus.Subscribe(256)
	defer subscriber.Close()

	watcher := NewWatcher(sessionID, socket, bus, quietLogger())
	watcher.DisableAutoFlush()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := watcher.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer watcher.Stop()

	if err := watcher.EditQueued("nope", "text"); !errors.Is(err, ErrQueuedMessageNotFound) {
		t.Errorf("EditQueued on an unknown id = %v, want ErrQueuedMessageNotFound", err)
	}

	if err := watcher.Send("real prompt"); err != nil {
		t.Fatal(err)
	}
	<-sends

	var id string
	deadline := time.After(5 * time.Second)
	for id == "" {
		select {
		case _, ok := <-subscriber.Events():
			if !ok {
				t.Fatal("bus closed")
			}
			if snap := watcher.Snapshot(); len(snap.Queued) == 1 {
				id = snap.Queued[0].ID
			}
		case <-deadline:
			t.Fatal("never saw the prompt queued")
		}
	}

	// Whitespace only. Emptying is refused rather than treated as a delete:
	// losing a prompt because a text box was cleared is a surprise, and Delete
	// is right there as its own action.
	if err := watcher.EditQueued(id, "   \n "); !errors.Is(err, ErrEmptyPrompt) {
		t.Errorf("EditQueued with blank text = %v, want ErrEmptyPrompt", err)
	}
	if got := watcher.Snapshot().Queued[0].Content; got != "real prompt" {
		t.Errorf("content after a refused edit = %q, want it unchanged", got)
	}
}
