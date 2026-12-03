package sessions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

// startMockBridgeCountingDetaches is startMockBridgeCounting plus a detach
// counter, for proving that discarding a duplicate watcher does not detach a
// session another watcher still owns.
func startMockBridgeCountingDetaches(t *testing.T, connections, detaches *atomic.Int64) string {
	t.Helper()
	return startMockBridgeWith(t, connections, detaches)
}

// startMockBridgeCounting is a bridge that counts accepted connections.
//
// Connections are the unit that matters: jcode creates one unwanted session per
// connection, so counting sockets counts the damage directly. It answers
// attach_session with whatever id was requested, which is what the real bridge
// does for a session that exists.
func startMockBridgeCounting(t *testing.T, connections *atomic.Int64) string {
	t.Helper()
	return startMockBridgeWith(t, connections, nil)
}

func startMockBridgeWith(t *testing.T, connections, detaches *atomic.Int64) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "pb")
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
			connections.Add(1)
			go func(conn net.Conn) {
				defer conn.Close()
				scanner := bufio.NewScanner(conn)
				for scanner.Scan() {
					var req map[string]any
					if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
						continue
					}
					var reply map[string]any
					switch req["req"] {
					case "hello":
						reply = map[string]any{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}
					case "attach_session":
						reply = map[string]any{"ev": "attached", "session": map[string]any{
							"session_id": req["session_id"], "status": "idle",
						}}
					case "get_history":
						// Labelled with the requested id, as the real bridge does,
						// so a watcher can prove the reply is its own.
						reply = map[string]any{
							"ev": "history", "session_id": req["session_id"],
							"messages": []map[string]any{{"role": "user", "content": "hi"}},
						}
					case "detach_session":
						if detaches != nil {
							detaches.Add(1)
						}
						reply = map[string]any{"ev": "ok"}
					case "ping":
						reply = map[string]any{"ev": "pong"}
					case "get_runtime_info":
						// Answered so the watcher does not spend its 2s budget
						// waiting; a real bridge replies here too.
						reply = map[string]any{
							"ev": "runtime_info", "session_id": req["session_id"],
							"provider": "mock", "model": "mock-1",
						}
					default:
						continue
					}
					if id, ok := req["id"]; ok {
						reply["reply_to"] = id
					}
					reply["v"] = 1
					encoded, _ := json.Marshal(reply)
					if _, err := conn.Write(append(encoded, '\n')); err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return path
}

// Connection pooling exists for one reason: jcode creates a session the user
// never asked for on the first attach_session of every new connection. Measured
// on this machine, 262 such sessions appeared in a single day out of 1,264 files
// total, because the Manager dialled per watcher and closed on stop.
//
// These tests count connections, which is the thing that maps one-to-one onto
// unwanted sessions. Zero-stray behaviour against live jcode is verified by
// backend/cmd/straycheck.

func TestWatchersReuseOneConnectionAcrossOpens(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Open and close the same session repeatedly, as a user clicking between
	// sessions does.
	for range 5 {
		watcher := newPooledWatcher("s1", socket, bus, quietLogger(), pool)
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("start: %v", err)
		}
		watcher.Stop()
	}

	// One connection for all five opens. Before pooling this was five, and each
	// one cost a session file.
	if got := connections.Load(); got != 1 {
		t.Errorf("dialled %d connections for 5 opens, want 1", got)
	}
	if pool.idleCount() != 1 {
		t.Errorf("idle = %d, want the connection parked for reuse", pool.idleCount())
	}
}

/**
 * A stopped watcher must not keep hold of its connection.
 *
 * The pool hands the same connection to the next watcher, which attaches its
 * own session over it, and `attach_session` replaces the attachment rather than
 * adding to one. So a stopped watcher that still holds the pointer has a live
 * handle to a connection now answering for a different session, and every
 * session-scoped request it makes returns that session's data under its own id.
 *
 * This is the bug a user reported as a URL opening somebody else's
 * conversation: a watcher for one session kept its pointer, the connection was
 * reused for another, and the Manager served the second session's 43-message
 * transcript to anyone opening the first, whose own file held 12,642.
 */
func TestStoppedWatcherReleasesItsConnection(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	watcher := newPooledWatcher("s1", socket, bus, quietLogger(), pool)
	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Connected, so it legitimately holds a client here.
	if _, err := watcher.harnessClient(); err != nil {
		t.Fatalf("a started watcher should hold a connection: %v", err)
	}

	watcher.Stop()

	// Stopped: asking for history must report "not connected" rather than
	// reaching down a connection somebody else now owns.
	if _, err := watcher.harnessClient(); err == nil {
		t.Fatal("a stopped watcher still holds its connection, so it can read another session's data")
	}
	if _, err := watcher.History(ctx); err == nil {
		t.Fatal("History on a stopped watcher must fail rather than answer from a reused connection")
	}
}

/**
 * A duplicate watcher that loses the race must not detach the shared session.
 *
 * Two concurrent opens of one session both attach, on separate connections. The
 * loser is discarded, and if it detaches on the way out it revokes the winner's
 * attachment too, because `detach_session` is session-scoped rather than
 * connection-scoped. The winner is then attached to nothing and answers for
 * whatever its connection is next pointed at.
 *
 * Measured against the live bridge: two opens 193ms apart, the loser's
 * connection reused for another session sixteen seconds later, and from then on
 * the first session served the second's transcript permanently. That is the
 * "URL opens a random session" report.
 *
 * Discarding must also not park the connection, since it is still attached to a
 * session the winner owns.
 */
func TestDuplicateOpenDoesNotDetachTheSharedSession(t *testing.T) {
	var connections, detaches atomic.Int64
	socket := startMockBridgeCountingDetaches(t, &connections, &detaches)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// The winner: attached and registered, as Service.open would leave it.
	winner := newPooledWatcher("s1", socket, bus, quietLogger(), pool)
	if err := winner.Start(ctx); err != nil {
		t.Fatalf("winner start: %v", err)
	}
	t.Cleanup(winner.Stop)

	// The loser: attached to the same session, then discarded because the
	// winner got to the map first.
	loser := newPooledWatcher("s1", socket, bus, quietLogger(), pool)
	if err := loser.Start(ctx); err != nil {
		t.Fatalf("loser start: %v", err)
	}
	loser.Discard()

	if got := detaches.Load(); got != 0 {
		t.Errorf("the discarded duplicate sent %d detach(es), revoking the winner's attachment", got)
	}
	// Its connection must not be reusable: it is still attached to s1.
	if pool.idleCount() != 0 {
		t.Errorf("idle = %d, want the still-attached connection closed rather than parked", pool.idleCount())
	}
	// The winner must still be able to work.
	if _, err := winner.History(ctx); err != nil {
		t.Errorf("the winner lost its attachment: %v", err)
	}
}

/**
 * The same guarantee, through Service.open rather than by calling Discard.
 *
 * The test above proves Discard behaves, but it hand-picks the call, so it
 * passes even if `open` goes back to using Stop. This one drives concurrent
 * opens of one session through the real entry point, which is where the choice
 * actually lives, and is what a user's two near-simultaneous requests do.
 */
func TestConcurrentOpensOfOneSessionLeaveItAttached(t *testing.T) {
	var connections, detaches atomic.Int64
	socket := startMockBridgeCountingDetaches(t, &connections, &detaches)

	svc := newTestService(t, socket)
	// `open` confirms the session exists before attaching, and consults the
	// listing cache first. Seeding it is the same state a session list leaves
	// behind, and avoids depending on what this mock bridge lists.
	svc.mu.Lock()
	svc.cache = []harness.SessionInfo{{SessionID: "s1", Status: "idle", WorkingDir: "/x"}}
	svc.cachedAt = time.Now()
	svc.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Two opens at once, as two requests for the same URL produce.
	var wg sync.WaitGroup
	results := make([]*Watcher, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			results[slot], errs[slot] = svc.Open(ctx, "s1")
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	// One watcher wins and both callers get it, so neither request is serving a
	// session the other detached.
	if results[0] != results[1] {
		t.Error("the two opens returned different watchers for one session")
	}
	if got := detaches.Load(); got != 0 {
		t.Errorf("a duplicate open sent %d detach(es), revoking the surviving watcher's attachment", got)
	}

	// The survivor must still answer, which is the user-visible part.
	if _, err := results[0].History(ctx); err != nil {
		t.Errorf("the session lost its attachment after a duplicate open: %v", err)
	}
}

func TestWatchersReuseAConnectionAcrossDifferentSessions(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Sequential opens of different sessions must share one connection: the
	// bridge allows a connection to re-attach elsewhere once detached.
	for _, id := range []string{"s1", "s2", "s3", "s4"} {
		watcher := newPooledWatcher(id, socket, bus, quietLogger(), pool)
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("start %s: %v", id, err)
		}
		watcher.Stop()
	}

	if got := connections.Load(); got != 1 {
		t.Errorf("dialled %d connections for 4 sessions, want 1", got)
	}
}

// Simultaneous watchers genuinely need one connection each, because the bridge
// attaches a single session per connection. Pooling must not silently break that.
func TestSimultaneousWatchersGetTheirOwnConnections(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var open []*Watcher
	for _, id := range []string{"s1", "s2", "s3"} {
		watcher := newPooledWatcher(id, socket, bus, quietLogger(), pool)
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("start %s: %v", id, err)
		}
		open = append(open, watcher)
	}
	if got := connections.Load(); got != 3 {
		t.Errorf("dialled %d connections for 3 concurrent watchers, want 3", got)
	}

	for _, watcher := range open {
		watcher.Stop()
	}
	// All three come back, so the next three opens are free.
	if pool.idleCount() != 3 {
		t.Errorf("idle = %d after stopping 3 watchers, want 3", pool.idleCount())
	}

	for _, id := range []string{"s4", "s5", "s6"} {
		watcher := newPooledWatcher(id, socket, bus, quietLogger(), pool)
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("restart %s: %v", id, err)
		}
		watcher.Stop()
	}
	if got := connections.Load(); got != 3 {
		t.Errorf("dialled %d connections total, want the original 3 reused", got)
	}
}

// A watcher without a pool must still work: that is what the Manager does before
// a pool exists, and what the other watcher tests rely on.
func TestWatcherWithoutAPoolStillDialsForItself(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for range 2 {
		watcher := NewWatcher("s1", socket, bus, quietLogger())
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("start: %v", err)
		}
		watcher.Stop()
	}
	if got := connections.Load(); got != 2 {
		t.Errorf("dialled %d, want 2 without a pool", got)
	}
}

func TestPoolDoesNotHoardConnections(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeCounting(t, &connections)
	bus := events.NewBus()
	pool := newConnPool(socket, quietLogger())
	t.Cleanup(pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// More concurrent watchers than the pool will keep. An idle connection is a
	// live socket and a goroutine inside jcode, so the surplus is released.
	var open []*Watcher
	for i := range maxIdleConnections + 3 {
		watcher := newPooledWatcher(string(rune('a'+i)), socket, bus, quietLogger(), pool)
		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		open = append(open, watcher)
	}
	for _, watcher := range open {
		watcher.Stop()
	}
	if pool.idleCount() > maxIdleConnections {
		t.Errorf("idle = %d, want at most %d", pool.idleCount(), maxIdleConnections)
	}
}

// Retrying a session that another jcode client holds.
//
// A refused attach closes the connection, so the pool loses it and the next
// attempt dials, and jcode charges a session for that dial's first attach.
// Measured against live jcode: five refused opens created four unwanted
// sessions. The refusal is remembered so a retry costs nothing.
func TestRefusedSessionIsNotRetriedAgainstTheHarness(t *testing.T) {
	var connections atomic.Int64
	socket := startMockBridgeRefusing(t, &connections)
	bus := events.NewBus()

	service := &Service{
		socket:       socket,
		bus:          bus,
		log:          quietLogger(),
		watchers:     map[string]*Watcher{},
		creators:     map[string]*harness.Client{},
		commandGuard: map[string]time.Time{},
		pool:         newConnPool(socket, quietLogger()),
		refused:      newRefusals(),
	}
	t.Cleanup(service.pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var lastErr error
	for range 5 {
		_, lastErr = service.Open(ctx, "held-by-a-window")
		if lastErr == nil {
			t.Fatal("expected the attach to be refused")
		}
	}

	// The user still gets the real reason on every attempt, not silence.
	if MapHarnessError(lastErr) != CodeSessionInUse {
		t.Errorf("last error = %v, want it to still report SESSION_IN_USE", lastErr)
	}
	// Two connections for five attempts: the control connection used to confirm
	// the session exists, and one attach that was refused. Without the memory
	// each retry dials again, and jcode charges a session for every dial's first
	// attach.
	if got := connections.Load(); got > 2 {
		t.Errorf("dialled %d connections for 5 refused opens, want at most 2", got)
	}
}

// A transient failure must not be remembered: suppressing a timeout would leave
// the Manager reporting a stale error after the blip had passed.
func TestOnlyRefusalsAreRemembered(t *testing.T) {
	refused := newRefusals()

	refused.remember("s1", &harness.Error{
		Code:    harness.ErrInternal,
		Message: "Session 's1' is already live but could not be shared safely with this connection.",
	})
	if refused.recent("s1") == nil {
		t.Error("a refusal should be remembered")
	}
	// Opening it successfully clears the memory, so a closed jcode window makes
	// the session reachable again immediately.
	refused.forget("s1")
	if refused.recent("s1") != nil {
		t.Error("a successful open should clear the memory")
	}
	if refused.recent("never-seen") != nil {
		t.Error("an unknown session should not be treated as refused")
	}
}

// The memory expires, so closing the jcode window makes the session openable
// again without restarting the Manager.
func TestRefusalMemoryExpires(t *testing.T) {
	refused := newRefusals()
	refused.mu.Lock()
	refused.seen["s1"] = refusal{
		at:  time.Now().Add(-refusalMemory - time.Second),
		err: errors.New("already live"),
	}
	refused.mu.Unlock()

	if refused.recent("s1") != nil {
		t.Error("a stale refusal should be forgotten, not held forever")
	}
}

// startMockBridgeRefusing answers attach the way the real bridge does for a
// session another client holds: an error frame, then the connection closes.
func startMockBridgeRefusing(t *testing.T, connections *atomic.Int64) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "rb")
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
			connections.Add(1)
			go func(conn net.Conn) {
				defer conn.Close()
				scanner := bufio.NewScanner(conn)
				for scanner.Scan() {
					var req map[string]any
					if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
						continue
					}
					switch req["req"] {
					case "hello":
						reply := map[string]any{
							"ev": "hello_ok", "version": 1, "server": "mock/1.0", "v": 1,
						}
						if id, ok := req["id"]; ok {
							reply["reply_to"] = id
						}
						encoded, _ := json.Marshal(reply)
						if _, err := conn.Write(append(encoded, '\n')); err != nil {
							return
						}
					case "list_sessions":
						// The Manager confirms a session exists before attaching,
						// because attach invents one for an unknown id.
						reply := map[string]any{
							"v": 1, "ev": "sessions",
							"sessions": []map[string]any{
								{"session_id": "held-by-a-window", "status": "idle"},
							},
						}
						if id, ok := req["id"]; ok {
							reply["reply_to"] = id
						}
						encoded, _ := json.Marshal(reply)
						if _, err := conn.Write(append(encoded, '\n')); err != nil {
							return
						}
					case "attach_session":
						// The refusal arrives as an event, and then the bridge
						// hangs up: that is why the request itself sees EOF.
						encoded, _ := json.Marshal(map[string]any{
							"v": 1, "ev": "error", "code": "internal",
							"message": "Session '" + req["session_id"].(string) +
								"' is already live but could not be shared safely with this connection.",
						})
						_, _ = conn.Write(append(encoded, '\n'))
						return
					}
				}
			}(conn)
		}
	}()
	return path
}

// attach_session does not fail for an unknown id: jcode creates a session and
// returns that instead. The Watcher refuses the mismatched reply, so the Manager
// never drives the wrong session, but by then the new session exists on disk. A
// stale link therefore created one unwanted session per click, measured at five
// opens and five sessions. The Manager now asks whether the session exists first.
func TestOpeningASessionThatDoesNotExistNeverAttaches(t *testing.T) {
	var connections atomic.Int64
	var attaches atomic.Int64
	socket := startMockBridgeCountingAttaches(t, &connections, &attaches)

	service := &Service{
		socket:       socket,
		bus:          events.NewBus(),
		log:          quietLogger(),
		watchers:     map[string]*Watcher{},
		creators:     map[string]*harness.Client{},
		commandGuard: map[string]time.Time{},
		pool:         newConnPool(socket, quietLogger()),
		refused:      newRefusals(),
	}
	t.Cleanup(service.pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	for range 5 {
		_, err := service.Open(ctx, "no-such-session")
		if err == nil {
			t.Fatal("opening a session that does not exist must fail")
		}
		if MapHarnessError(err) != CodeSessionNotFound {
			t.Fatalf("error = %v, want SESSION_NOT_FOUND", err)
		}
	}

	// The point: not one attach was sent, so jcode had no opportunity to invent
	// a session.
	if got := attaches.Load(); got != 0 {
		t.Errorf("sent %d attach_session requests for a session that does not exist, want 0", got)
	}
}

// A session that does exist must still open, so the existence check cannot be a
// blanket refusal.
func TestOpeningAKnownSessionStillAttaches(t *testing.T) {
	var connections atomic.Int64
	var attaches atomic.Int64
	socket := startMockBridgeCountingAttaches(t, &connections, &attaches)

	service := &Service{
		socket:       socket,
		bus:          events.NewBus(),
		log:          quietLogger(),
		watchers:     map[string]*Watcher{},
		creators:     map[string]*harness.Client{},
		commandGuard: map[string]time.Time{},
		pool:         newConnPool(socket, quietLogger()),
		refused:      newRefusals(),
	}
	t.Cleanup(service.pool.closeAll)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	watcher, err := service.Open(ctx, "known-session")
	if err != nil {
		t.Fatalf("a session jcode knows about must open: %v", err)
	}
	service.Close("known-session")
	if watcher.sessionID != "known-session" {
		t.Errorf("opened %s", watcher.sessionID)
	}
	if attaches.Load() == 0 {
		t.Error("expected a real attach for a session that exists")
	}
}

// startMockBridgeCountingAttaches knows one session and counts attach requests.
func startMockBridgeCountingAttaches(t *testing.T, connections, attaches *atomic.Int64) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "ab")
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
			connections.Add(1)
			go func(conn net.Conn) {
				defer conn.Close()
				scanner := bufio.NewScanner(conn)
				for scanner.Scan() {
					var req map[string]any
					if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
						continue
					}
					var reply map[string]any
					switch req["req"] {
					case "hello":
						reply = map[string]any{"ev": "hello_ok", "version": 1, "server": "mock/1.0"}
					case "list_sessions":
						reply = map[string]any{"ev": "sessions", "sessions": []map[string]any{
							{"session_id": "known-session", "status": "idle"},
						}}
					case "attach_session":
						attaches.Add(1)
						// Mirror jcode: an unknown id yields a different session
						// rather than an error.
						id := req["session_id"]
						if id != "known-session" {
							id = "invented-by-jcode"
						}
						reply = map[string]any{"ev": "attached", "session": map[string]any{
							"session_id": id, "status": "idle",
						}}
					case "detach_session":
						reply = map[string]any{"ev": "ok"}
					case "ping":
						reply = map[string]any{"ev": "pong"}
					case "get_runtime_info":
						reply = map[string]any{
							"ev": "runtime_info", "session_id": req["session_id"],
							"provider": "mock", "model": "mock-1",
						}
					default:
						continue
					}
					if id, ok := req["id"]; ok {
						reply["reply_to"] = id
					}
					reply["v"] = 1
					encoded, _ := json.Marshal(reply)
					if _, err := conn.Write(append(encoded, '\n')); err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return path
}

/**
 * The bridge exits when idle, and the pool has to start another.
 *
 * jcode's api-bridge shuts itself down after five minutes with no clients — it
 * logs "Server idle for 5 minutes with no clients. Shutting down." — and the
 * Manager only ever started one, at boot. Every dial afterwards found a socket
 * file whose owner had gone, which surfaces as `handshake: EOF` and reaches a
 * person as "jcode could not complete the request". Restarting the Manager
 * fixed it until the next five idle minutes, which is exactly why it looked
 * intermittent rather than broken.
 *
 * The mock here dies the same way: it stops listening, leaving the socket file
 * behind, which is the state the real one leaves.
 */
func TestPoolRestartsABridgeThatExitedWhileIdle(t *testing.T) {
	dir, err := os.MkdirTemp("", "revive")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")

	var listener net.Listener
	serve := func() {
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Errorf("listen: %v", err)
			return
		}
		listener = l
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					scanner := bufio.NewScanner(conn)
					for scanner.Scan() {
						var req map[string]any
						if json.Unmarshal(scanner.Bytes(), &req) != nil {
							continue
						}
						if req["req"] == "hello" {
							_ = json.NewEncoder(conn).Encode(map[string]any{
								"ev": "hello_ok", "reply_to": req["id"],
								"version": 1, "server": "mock/1.0",
							})
						}
					}
				}(conn)
			}
		}()
	}

	serve()
	pool := newConnPool(path, quietLogger())

	var revived int
	pool.revive = func(context.Context) error {
		revived++
		serve()
		return nil
	}

	// A first connection works, as it does today.
	client, _, err := pool.get(t.Context(), nil)
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	_ = client.Close()

	// The bridge goes away the way the real one does: it stops accepting and
	// leaves its socket file on disk.
	_ = listener.Close()

	// Without the fix this is the failure the user saw.
	client, _, err = pool.get(t.Context(), nil)
	if err != nil {
		t.Fatalf("a dial after the bridge exited should have started another: %v", err)
	}
	_ = client.Close()

	if revived != 1 {
		t.Errorf("revive called %d times, want exactly 1", revived)
	}
}

/**
 * A bridge that cannot be started reports both failures.
 *
 * The dial error is what the caller actually hit; the revive error says why
 * recovery did not happen. Reporting only one of them sends whoever is reading
 * the log to the wrong place.
 */
func TestPoolReportsWhyItCouldNotStartABridge(t *testing.T) {
	dir, err := os.MkdirTemp("", "revive-fail")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	pool := newConnPool(filepath.Join(dir, "nothing.sock"), quietLogger())
	pool.revive = func(context.Context) error { return errors.New("jcode is not installed") }

	_, _, err = pool.get(t.Context(), nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "jcode is not installed") {
		t.Errorf("error = %v, want it to say why the bridge could not be started", err)
	}
}
