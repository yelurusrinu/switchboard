package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

// A pool of harness connections.
//
// jcode creates a session the user never asked for on the first attach_session
// of every new connection. Measured on this machine: one stray per connection,
// regardless of which session is attached, and further attaches on that same
// connection cost nothing. 262 such sessions accumulated in a single day, out of
// 1,264 files total, because the Manager dialled a fresh connection for every
// watcher and dropped it when the session was closed.
//
// So connections are recycled rather than closed. A watcher that stops detaches
// and hands its connection back; the next watcher attaches over it and pays no
// stray. Simultaneous watchers still need one connection each, because the
// bridge attaches a single session per connection, but that is a bounded number
// rather than one per open.
//
// Verified with backend/cmd/straycheck: six attaches across two sessions on one
// pooled connection created zero strays, where three fresh connections created
// three.
type connPool struct {
	socket string
	log    *slog.Logger

	/**
	 * revive restarts the bridge when dialling finds nothing listening.
	 *
	 * The bridge shuts itself down after five minutes with no clients — it
	 * says so in its own log — and the Manager only ever started one at
	 * boot. After that every dial hit a socket file whose owner had exited,
	 * which presents as "handshake: EOF" and reaches the user as "jcode could
	 * not complete the request". A restart of the Manager fixed it until the
	 * next five idle minutes, which is why it looked intermittent.
	 *
	 * Nil in tests that drive a fake bridge directly.
	 */
	revive func(context.Context) error

	mu   sync.Mutex
	idle []*harness.Client
}

// maxIdleConnections caps the pool.
//
// An idle connection is a live socket and a goroutine in jcode, so they are not
// free. This is well above the number of sessions anyone watches at once, which
// is what matters: the pool exists to stop churn, not to hold every connection
// the Manager has ever made.
const maxIdleConnections = 8

func newConnPool(socket string, log *slog.Logger) *connPool {
	return &connPool{socket: socket, log: log}
}

// get returns a connection, reusing an idle one when possible.
//
// onUnknownEvent belongs to the caller, so a reused connection reports unknown
// events to whoever now owns it rather than to a watcher that has stopped.
func (p *connPool) get(ctx context.Context, onUnknownEvent func(string, json.RawMessage)) (*harness.Client, bool, error) {
	for {
		p.mu.Lock()
		if len(p.idle) == 0 {
			p.mu.Unlock()
			break
		}
		client := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		p.mu.Unlock()

		// An idle connection may have died while it was parked. Ping proves it is
		// usable before a watcher depends on it, and a dead one is discarded
		// rather than handed out.
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := client.Ping(pingCtx)
		cancel()
		if err != nil {
			_ = client.Close()
			continue
		}
		client.SetUnknownEventHandler(onUnknownEvent)
		// Frames from the previous session must not reach the new owner.
		client.DrainEvents()
		return client, true, nil
	}

	client, err := harness.Dial(ctx, harness.DialOptions{
		SocketPath:     p.socket,
		ClientName:     "jcode-manager/0.1.0",
		OnUnknownEvent: onUnknownEvent,
	})
	if err == nil {
		return client, false, nil
	}

	/**
	 * Nothing answered. Start a bridge and try once more.
	 *
	 * This is the ordinary case rather than an exceptional one: jcode's bridge
	 * exits after five idle minutes, so any Manager left open overnight finds
	 * a dead socket on the next click. Retrying once here turns that into a
	 * pause, where before it was an error message for every request until
	 * someone restarted the Manager.
	 *
	 * Only once. If the bridge cannot be started the second failure is the
	 * real one and the caller should see it, rather than this looping while a
	 * person waits.
	 */
	if p.revive == nil {
		return nil, false, err
	}
	p.log.Info("no bridge answered; starting one", "socket", p.socket, "error", err)
	if reviveErr := p.revive(ctx); reviveErr != nil {
		// The original error describes what the caller actually hit; this one
		// says why recovery failed, and both matter.
		return nil, false, fmt.Errorf("%w (could not start jcode: %v)", err, reviveErr)
	}

	client, err = harness.Dial(ctx, harness.DialOptions{
		SocketPath:     p.socket,
		ClientName:     "jcode-manager/0.1.0",
		OnUnknownEvent: onUnknownEvent,
	})
	if err != nil {
		return nil, false, err
	}
	return client, false, nil
}

// put returns a connection for reuse. The caller must already have detached and
// must not use the connection afterwards.
func (p *connPool) put(client *harness.Client) {
	if client == nil {
		return
	}
	if client.Closed() {
		return
	}
	// The next owner installs its own handler; until then, unknown events are
	// ignored rather than delivered to a stopped watcher.
	client.SetUnknownEventHandler(nil)
	client.DrainEvents()

	p.mu.Lock()
	if len(p.idle) >= maxIdleConnections {
		p.mu.Unlock()
		_ = client.Close()
		return
	}
	p.idle = append(p.idle, client)
	p.mu.Unlock()
}

// closeAll releases every idle connection, for Manager shutdown.
func (p *connPool) closeAll() {
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, client := range idle {
		_ = client.Close()
	}
}

// idleCount reports how many connections are parked. For tests and diagnostics.
func (p *connPool) idleCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.idle)
}

// Sessions held by another jcode client.
//
// A refused attach does not just fail: the bridge closes the connection, so the
// pooled one is lost and the next attempt has to dial. jcode charges a session
// for that dial's first attach, which meant clicking a session open in a
// terminal window cost one unwanted session per click. Measured: five refused
// opens created four sessions.
//
// The refusal is therefore remembered briefly and answered locally. The user
// gets the same error without the Manager touching the harness at all. The
// memory expires so that closing the jcode window makes the session openable
// again without restarting the Manager.
const refusalMemory = 30 * time.Second

type refusals struct {
	mu   sync.Mutex
	seen map[string]refusal
}

type refusal struct {
	at  time.Time
	err error
}

func newRefusals() *refusals {
	return &refusals{seen: map[string]refusal{}}
}

// remember records that a session refused to attach.
func (r *refusals) remember(sessionID string, err error) {
	r.mu.Lock()
	r.seen[sessionID] = refusal{at: time.Now(), err: err}
	r.mu.Unlock()
}

// recent returns the remembered refusal for a session, if it is still fresh.
func (r *refusals) recent(sessionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.seen[sessionID]
	if !ok {
		return nil
	}
	if time.Since(entry.at) > refusalMemory {
		delete(r.seen, sessionID)
		return nil
	}
	return entry.err
}

// forget drops a session's refusal, so a retry actually reaches the harness.
func (r *refusals) forget(sessionID string) {
	r.mu.Lock()
	delete(r.seen, sessionID)
	r.mu.Unlock()
}
