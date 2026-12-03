package sessions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
)

// Watcher owns one harness connection attached to one session.
//
// The bridge permits a single attached session per connection, so watching is
// necessarily one connection per session. The watcher translates harness events
// into normalized Manager events, tracks live activity that status frames are
// too coarse to express, and reconnects with bounded backoff.
type Watcher struct {
	sessionID string
	socket    string
	bus       *events.Bus
	log       *slog.Logger
	// pool recycles harness connections. jcode creates a stray session on the
	// first attach of every new connection, so a watcher borrows rather than
	// dials whenever it can. Nil means always dial, which is what tests want.
	pool *connPool

	mu       sync.RWMutex
	client   *harness.Client
	state    State
	provider string
	model    string
	title    string
	workDir  string
	usage    Usage
	activity string
	conn     ConnectionState
	attn     map[AttentionReason]bool
	lastErr  string
	lastSeen time.Time

	// Prompts jcode refused because a turn was already running, oldest first.
	//
	// jcode answers such a send with `message_accepted` and then, in the same
	// breath, `error/internal "Already processing a message"`, and the prompt
	// never reaches the transcript: verified live, repeatedly, by sending while
	// `currentActivity` was "streaming" and finding the text absent from
	// history after the turn ended. The acceptance is therefore a lie and the
	// message is genuinely lost, so the Manager holds it and sends it again
	// when the turn finishes.
	//
	// Each entry carries a Manager-assigned ID, not just the text: a client
	// listing the queue needs something stable to target with delete or
	// force-push that survives entries being added or removed around it.
	queued []QueuedMessage
	// Guards against two drain loops racing over the same queue.
	flushing bool
	// autoFlushDisabled stops flushQueued's background drain loop from
	// starting. Tests only: it lets a test observe a queued prompt and act on
	// it (delete, force-push) without racing the drain loop that would
	// otherwise resend it the moment the mock bridge goes quiet.
	autoFlushDisabled bool
	// The message most recently handed to jcode, which is the one an
	// "already processing" error refers to.
	inFlight string

	// What this turn did, for a notification that says it: the reply's
	// text (its end kept, bounded), tools used, files touched, when it began.
	turnText    strings.Builder
	turnTools   int
	turnFailed  int
	turnFiles   map[string]bool
	turnStarted time.Time
	turnAsked   string
	// turnCancelled: the person stopped this turn, so ending without text is what they asked for.
	turnCancelled bool

	// seedUpdatedAtMS is jcode's updated_at_ms for this session as read before
	// the Manager attached. Zero means nobody looked, which is treated as "not
	// running" rather than guessed at.
	seedUpdatedAtMS int64

	// pinnedWorkDir is the directory inferred from the transcript, which
	// outranks the launch directory jcode reports on attach. Empty when the
	// transcript had nothing clear to say, and then jcode's value stands.
	//
	// Without this the session page contradicted the sidebar: the list applied
	// the inference, the watcher's snapshot did not, so opening a session
	// reverted its directory to wherever it happened to be launched.
	pinnedWorkDir string

	// inferredAt is when the running state was guessed from write recency rather
	// than seen in a frame. Zero once any real frame has spoken.
	inferredAt time.Time

	/*
	 * streamingSince is when output last began arriving for the current turn.
	 *
	 * Set whenever a delta or tool frame proves the agent is producing
	 * something, and cleared by whatever ends a turn. It exists because
	 * "observed" is not the same as "permanent": a stream is evidence that
	 * expires, and the frame that would formally end a turn is one the bridge
	 * does not always send. A session sat RUNNING for twelve hours after a
	 * failed tool call because nothing distinguished "seen streaming, still
	 * streaming" from "seen streaming, stopped hours ago".
	 *
	 * Non-zero means the RUNNING state rests on the stream continuing. Zero
	 * means either nothing is running or a real frame settled it.
	 */
	streamingSince time.Time

	// onAttach is called immediately before each attach, including reconnects.
	// Attaching writes to the session, and the service needs to know that so a
	// later list does not read the Manager's own footprint as agent activity.
	onAttach func(sessionID string)

	// forceTakeover asks jcode to detach the current owner during attach. It is set
	// only by the explicit force-open API path; ordinary opens must not steal focus
	// from another client.
	forceTakeover bool

	cancel context.CancelFunc
	done   chan struct{}
}

// ConnectionState is the watcher's link to the harness.
type ConnectionState string

const (
	ConnConnecting   ConnectionState = "CONNECTING"
	ConnConnected    ConnectionState = "CONNECTED"
	ConnReconnecting ConnectionState = "RECONNECTING"
	ConnDisconnected ConnectionState = "DISCONNECTED"
)

// Usage is token accounting as reported by the harness. There is no context
// limit in protocol v1, so no percentage is derived: absolute counts only.
type Usage struct {
	Input          int64 `json:"input"`
	Output         int64 `json:"output"`
	CacheReadInput int64 `json:"cacheReadInput"`
}

// Snapshot is the watcher's current view, for API responses.
type Snapshot struct {
	SessionID string `json:"sessionId"`
	State     State  `json:"state"`
	// StateSource says whether a watcher saw the frames behind State or whether
	// it was deduced from write recency. The Summary has carried this since the
	// inference was introduced, but the Snapshot did not, so the session page
	// was the one place that could not tell a guess from an observation and
	// showed a bare "Running" for a session that had already finished.
	StateSource     StateSource       `json:"stateSource,omitempty"`
	ConnectionState ConnectionState   `json:"connectionState"`
	Provider        string            `json:"provider,omitempty"`
	Model           string            `json:"model,omitempty"`
	Title           string            `json:"title,omitempty"`
	WorkingDir      string            `json:"workingDir,omitempty"`
	Usage           Usage             `json:"usage"`
	CurrentActivity string            `json:"currentActivity,omitempty"`
	Attention       []AttentionReason `json:"attention"`
	LastError       string            `json:"lastError,omitempty"`
	LastSeenAt      time.Time         `json:"lastSeenAt"`
	Freshness       Freshness         `json:"freshness"`
	// Queued lists prompts jcode refused because a turn was already running,
	// oldest first. Exposed so a client can show them, force one through
	// (interrupt, send, dequeue), or delete one before it is ever sent,
	// rather than the prompt sitting invisibly until the turn ends on its
	// own. Omitted (nil, not empty) when nothing is queued, so the common
	// case costs nothing on the wire.
	Queued []QueuedMessage `json:"queued,omitempty"`
}

// QueuedMessage is one prompt jcode refused mid-turn and the Manager is
// holding to resend. ID is a Manager-local identifier, not something jcode
// knows about: nothing on the wire between here and jcode names a refused
// prompt, so the Manager assigns its own the moment one is queued and uses
// it to target a later delete or force-push.
type QueuedMessage struct {
	ID       string    `json:"id"`
	Content  string    `json:"content"`
	QueuedAt time.Time `json:"queuedAt"`
}

// NewWatcher creates a watcher. Start must be called to connect.
func NewWatcher(sessionID, socket string, bus *events.Bus, log *slog.Logger) *Watcher {
	return newWatcher(sessionID, socket, bus, log, nil)
}

// newPooledWatcher builds a watcher that borrows its connection.
//
// Separate from NewWatcher so the pool stays an internal detail: a caller with
// no pool still gets a watcher that dials for itself, which is what the tests
// and any single-shot use want.
func newPooledWatcher(sessionID, socket string, bus *events.Bus, log *slog.Logger, pool *connPool) *Watcher {
	return newWatcher(sessionID, socket, bus, log, pool)
}

func newWatcher(sessionID, socket string, bus *events.Bus, log *slog.Logger, pool *connPool) *Watcher {
	return &Watcher{
		sessionID: sessionID,
		socket:    socket,
		bus:       bus,
		log:       log.With("session", sessionID),
		pool:      pool,
		state:     StateUnknown,
		conn:      ConnConnecting,
		attn:      map[AttentionReason]bool{},
		done:      make(chan struct{}),
	}
}

// Start connects, attaches, and begins streaming. It returns once the first
// attach succeeds so callers can surface an immediate failure, then keeps the
// connection alive in the background.
func (w *Watcher) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	w.cancel = cancel

	if err := w.connect(ctx); err != nil {
		cancel()
		close(w.done)
		return err
	}
	go w.run(runCtx)
	return nil
}

// ErrSessionMismatch means the harness attached a different session than the
// one requested. attach_session with an unknown id returns the session already
// attached rather than an error, so this check is the only thing preventing the
// Manager from silently operating on the wrong session.
var ErrSessionMismatch = errors.New("harness attached a different session than requested")

func (w *Watcher) connect(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	onUnknown := func(kind string, raw json.RawMessage) {
		// Forward compatibility: log at debug and keep the connection. The
		// live bridge already emits connection_phase, which the published
		// SDK does not list.
		w.log.Debug("unknown harness event", "kind", kind)
	}

	var (
		client *harness.Client
		err    error
	)
	if w.pool != nil {
		client, _, err = w.pool.get(dialCtx, onUnknown)
	} else {
		client, err = harness.Dial(dialCtx, harness.DialOptions{
			SocketPath:     w.socket,
			ClientName:     "jcode-manager/0.1.0",
			OnUnknownEvent: onUnknown,
		})
	}
	if err != nil {
		w.setConn(ConnDisconnected)
		return fmt.Errorf("connect harness: %w", err)
	}

	// Every attach, not just the first: a reconnect writes to the session too,
	// so a watcher recovering from a blip would otherwise look like activity.
	if w.onAttach != nil {
		w.onAttach(w.sessionID)
	}
	info, err := client.AttachSessionWithTakeover(dialCtx, w.sessionID, w.forceTakeover)
	if err != nil {
		// A refused attach closes the connection, so the request itself fails
		// with EOF and the reason arrives separately as an error event. Reporting
		// the EOF would tell the user their session is broken when it is only
		// open in a terminal window, so the real reason is recovered first.
		if reason := drainAttachError(client); reason != nil {
			err = reason
		}
		// The connection is not returned to the pool: handing a dead one to the
		// next watcher would turn a single failure into several.
		_ = client.Close()
		w.setConn(ConnDisconnected)
		return fmt.Errorf("attach %s: %w", w.sessionID, err)
	}
	if info == nil || info.SessionID != w.sessionID {
		_ = client.Close()
		w.setConn(ConnDisconnected)
		got := "<nil>"
		if info != nil {
			got = info.SessionID
		}
		return fmt.Errorf("%w: requested %s, got %s", ErrSessionMismatch, w.sessionID, got)
	}

	w.mu.Lock()
	w.client = client
	w.title = info.Title
	if info.WorkingDir != "" && w.pinnedWorkDir == "" {
		w.workDir = info.WorkingDir
	}
	w.state = NormalizeStatus(info.Status)
	// Deliberately not inferred from info.UpdatedAtMS, which is the attach
	// reply's own timestamp. Attaching *writes* to the session, so that value is
	// always "now": probed directly, a session untouched for a day answered with
	// an age of 11 seconds. Seeding from it would mark every session RUNNING the
	// instant it was opened, which is a worse lie than the one it fixes.
	//
	// seedUpdatedAtMS is the reading from before the attach, captured by the
	// caller, and is the only honest evidence available here. Without it, opening
	// a session that was already mid-turn showed Idle on its own page while the
	// sidebar showed it running, until the next frame happened to arrive.
	if w.state == StateIdle && InferRunning(w.seedUpdatedAtMS, time.Now()) {
		w.state = StateRunning
		w.inferredAt = time.Now()
	}
	w.conn = ConnConnected
	w.lastSeen = time.Now().UTC()
	w.mu.Unlock()

	// Runtime info is best-effort: a session whose provider is unavailable must
	// still be listable and openable. It gets its own short budget so a server
	// that never answers delays opening by a moment rather than by the whole
	// attach timeout.
	infoCtx, infoCancel := context.WithTimeout(ctx, 2*time.Second)
	if ri, err := client.GetRuntimeInfo(infoCtx, w.sessionID); err == nil && ri != nil {
		w.mu.Lock()
		w.provider, w.model = ri.Provider, ri.Model
		w.mu.Unlock()
	}
	infoCancel()

	w.bus.Emit(events.TypeSessionUpdated, w.sessionID, w.Snapshot())
	return nil
}

// drainAttachError looks for the error frame explaining a failed attach.
//
// The bridge sends `error` as an event and then closes the connection, so
// AttachSession returns EOF and the explanation is left in the event buffer.
// Without this the Manager reports "jcode could not complete the request" for
// the ordinary case of a session already open in a jcode window.
func drainAttachError(client *harness.Client) error {
	deadline := time.After(500 * time.Millisecond)
	for {
		select {
		case frame, ok := <-client.Events():
			if !ok {
				return nil
			}
			if frame.Ev == harness.EvError && frame.Message != "" {
				return &harness.Error{Code: frame.Code, Message: frame.Message}
			}
		case <-deadline:
			return nil
		}
	}
}

func (w *Watcher) run(ctx context.Context) {
	defer close(w.done)

	backoff := 500 * time.Millisecond
	const maxBackoff = 30 * time.Second

	for {
		w.mu.RLock()
		client := w.client
		w.mu.RUnlock()

		if client == nil {
			// Bounded backoff, never an unbounded retry loop.
			w.setConn(ConnReconnecting)
			w.bus.Emit(events.TypeServerReconnecting, w.sessionID, map[string]any{"retryInMs": backoff.Milliseconds()})
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if err := w.connect(ctx); err != nil {
				w.log.Debug("reconnect failed", "error", err)
				backoff *= 2
				if backoff > maxBackoff {
					backoff = maxBackoff
				}
				continue
			}
			backoff = 500 * time.Millisecond
			// Protocol v1 has no replay, so the transcript must be re-read
			// rather than stitched from remembered deltas. The UI reacts to
			// this by refetching history.
			w.bus.Emit(events.TypeServerConnected, w.sessionID, map[string]any{"rehydrateRequired": true})
			continue
		}

		select {
		case <-ctx.Done():
			// Stop owns what happens to this connection: it detaches and hands it
			// back to the pool. Closing it here won that race, so every detach
			// failed with "connection closed" and no connection was ever reused,
			// which is what kept the stray sessions coming.
			return
		case frame, ok := <-client.Events():
			if !ok {
				w.log.Info("harness connection lost")
				w.mu.Lock()
				w.client = nil
				w.mu.Unlock()
				w.setConn(ConnReconnecting)
				w.bus.Emit(events.TypeServerDisconnected, w.sessionID, nil)
				continue
			}
			w.handle(frame)
		}
	}
}

func (w *Watcher) handle(f *harness.Frame) {
	w.mu.Lock()
	w.lastSeen = time.Now().UTC()
	w.mu.Unlock()

	switch f.Ev {
	case harness.EvSessionStatus:
		// "attached" is a fact about this connection, not about the agent, and
		// the bridge sends one immediately after every attach. Treating it as a
		// state overwrote the running state that was just inferred from write
		// recency, so a session opened mid-turn dropped straight back to Idle
		// about a millisecond after being correctly identified as running.
		//
		// NormalizeStatus already maps it to IDLE for want of anything better;
		// what it cannot know is that IDLE here means "no information". Skipping
		// it entirely keeps whatever the watcher already believed, and a real
		// status frame still lands as usual.
		if !isAttachAcknowledgement(f.Status) {
			w.setState(NormalizeStatus(f.Status))
		}
		w.bus.Emit(events.TypeSessionStatusChanged, w.sessionID, map[string]any{
			"state":     w.State(),
			"rawStatus": f.Status,
		})

	case harness.EvModelInfo:
		w.mu.Lock()
		if f.Provider != "" {
			w.provider = f.Provider
		}
		if f.Model != "" {
			w.model = f.Model
		}
		w.mu.Unlock()
		w.bus.Emit(events.TypeSessionUpdated, w.sessionID, w.Snapshot())

	case harness.EvMessageAccepted:
		w.setState(StateRunning)
		w.setActivity("")
		w.clearAttention()
		w.mu.Lock()
		w.turnText.Reset()
		w.turnTools, w.turnFailed, w.turnFiles = 0, 0, map[string]bool{}
		w.turnCancelled = false
		w.turnStarted = time.Now()
		w.turnAsked = w.inFlight
		w.mu.Unlock()
		w.bus.Emit(events.TypeTurnStarted, w.sessionID, nil)

	case harness.EvTextDelta:
		w.markStreaming()
		w.mu.Lock()
		// Each turn's reply, to the last 4 KB: a notification needs its end.
		if w.turnText.Len() > 8000 {
			keep := w.turnText.String()[w.turnText.Len()-4000:]
			w.turnText.Reset()
			w.turnText.WriteString(keep)
		}
		w.turnText.WriteString(f.Text)
		w.mu.Unlock()
		w.bus.Emit(events.TypeTextDelta, w.sessionID, map[string]any{"text": f.Text})

	case harness.EvReasoningDelta:
		w.markStreaming()
		w.bus.Emit(events.TypeReasoningDelta, w.sessionID, map[string]any{"text": f.Text})

	case harness.EvReasoningDone:
		w.bus.Emit(events.TypeReasoningDone, w.sessionID, map[string]any{"durationSecs": f.DurationSecs})

	case harness.EvToolStart:
		w.markStreaming()
		w.setActivity(f.Name)
		w.bus.Emit(events.TypeToolStarted, w.sessionID, map[string]any{"callId": f.CallID, "name": f.Name})

	case harness.EvToolInputDelta:
		w.bus.Emit(events.TypeToolInput, w.sessionID, map[string]any{"callId": f.CallID, "delta": f.Delta})

	case harness.EvToolExec:
		w.markStreaming()
		w.setActivity(f.Name)
		w.bus.Emit(events.TypeToolExecution, w.sessionID, map[string]any{"callId": f.CallID, "name": f.Name})

	case harness.EvToolDone:
		w.setActivity("")
		payload := map[string]any{"callId": f.CallID, "name": f.Name, "output": f.Output()}
		w.mu.Lock()
		w.turnTools++
		if f.Error != "" {
			w.turnFailed++
		}
		w.mu.Unlock()
		if f.Error != "" {
			payload["error"] = f.Error
			w.addAttention(AttentionToolFailure)
			w.bus.Emit(events.TypeToolFailed, w.sessionID, payload)
			return
		}
		w.bus.Emit(events.TypeToolCompleted, w.sessionID, payload)

	case harness.EvTokenUsage:
		w.mu.Lock()
		w.usage = Usage{Input: f.Input, Output: f.OutputTokens(), CacheReadInput: f.CacheReadInput}
		usage := w.usage
		w.mu.Unlock()
		w.bus.Emit(events.TypeUsageUpdated, w.sessionID, usage)

	case harness.EvTurnDone:
		w.setState(StateCompleted)
		w.setActivity("")
		w.addAttention(AttentionCompleted)
		// A turn that ends with no words and no steps, that nobody cancelled, was not answered: the model
		// returned nothing (a refusal, an empty reply). Without this the session just went "running" then
		// idle, as if it had been ignored. jcode's own log has the reason, but it does not reach us.
		if w.turnWasSilent() {
			w.addAttention(AttentionNoReply)
		}
		w.bus.Emit(events.TypeTurnCompleted, w.sessionID, w.turnSummary())
		// A completed turn leaves the session available, so it settles to idle.
		w.setState(StateIdle)
		w.bus.Emit(events.TypeSessionStatusChanged, w.sessionID, map[string]any{"state": StateIdle})
		// The session is free now, so anything jcode refused mid-turn can go.
		w.flushQueued()

	case harness.EvBackgroundProgress:
		w.bus.Emit(events.TypeBackgroundProgress, w.sessionID, map[string]any{
			"taskId": f.TaskID, "label": f.Label, "percent": f.Percent,
			"summary": f.Summary, "done": f.Done,
		})

	case harness.EvConnectionPhase:
		// Undocumented upstream but emitted live, and the only signal that
		// separates "provider retrying" from "agent thinking". Surfaced as
		// transient activity, never as a session state.
		w.setActivity(f.Phase)
		w.bus.Emit(events.TypeConnectionPhase, w.sessionID, map[string]any{"phase": f.Phase})

	case harness.EvCompacted:
		w.bus.Emit(events.TypeCompacted, w.sessionID, map[string]any{"message": f.Message})

	case harness.EvSessionRenamed:
		w.mu.Lock()
		w.title = f.DisplayTitle
		w.mu.Unlock()
		w.bus.Emit(events.TypeSessionUpdated, w.sessionID, w.Snapshot())

	case harness.EvError:
		// A prompt sent while a turn is running is refused, and jcode drops it.
		//
		// It is not a session fault, so painting the session red and raising an
		// attention badge is wrong. But it is not harmless either: jcode
		// acknowledges the send with `message_accepted` and then discards it,
		// so a message the user watched leave the composer never arrives. The
		// Manager holds it and sends it again when the turn ends, which is what
		// the user meant by typing it.
		if isQueuedNotice(f.Message) {
			w.mu.Lock()
			dropped := w.inFlight
			w.inFlight = ""
			var queuedID string
			if dropped != "" {
				queuedID = newQueuedID()
				w.queued = append(w.queued, QueuedMessage{ID: queuedID, Content: dropped, QueuedAt: time.Now().UTC()})
			}
			depth := len(w.queued)
			w.mu.Unlock()
			if dropped != "" {
				w.bus.Emit(events.TypeMessageQueued, w.sessionID, map[string]any{
					"message": "Queued until the current turn finishes.",
					"depth":   depth,
					"id":      queuedID,
					"content": dropped,
				})
				// Started here, not on turn_done: that frame never arrives on a
				// connection whose send was refused.
				if !w.autoFlushDisabled {
					w.flushQueued()
				}
			}
			return
		}
		w.setState(StateError)
		w.setActivity("")
		w.addAttention(AttentionError)
		code := MapHarnessError(&harness.Error{Code: f.Code, Message: f.Message})
		w.mu.Lock()
		w.lastErr = f.Message
		w.mu.Unlock()
		// The provider's raw JSON can appear in Message, so the stable code is
		// the primary field and the raw text is secondary detail.
		w.bus.Emit(events.TypeSessionError, w.sessionID, map[string]any{
			"code":    code,
			"message": friendlyError(code, f.Message),
			"detail":  f.Message,
		})
	}
}

// flushQueued re-sends prompts jcode refused while it was busy.
//
// One at a time and off the reader goroutine: sending blocks on the socket the
// reader is draining, and a second prompt sent immediately would be refused for
// the same reason as the first. Each send sets inFlight, so a prompt refused
// again is simply re-queued rather than lost.
func (w *Watcher) flushQueued() {
	w.mu.Lock()
	if len(w.queued) == 0 || w.flushing {
		w.mu.Unlock()
		return
	}
	w.flushing = true
	w.mu.Unlock()

	// Polled rather than driven by turn_done.
	//
	// A connection whose send was refused stops receiving turn_done for that
	// turn: verified live by watching every frame on the bridge from before the
	// refusal until well after the transcript showed the turn complete. The
	// turn does end, and the session does go quiet, but the frame that would
	// wake a listener never arrives on this connection. Waiting for it means
	// waiting forever, so the queue drains on observed quiet instead.
	go func() {
		defer func() {
			w.mu.Lock()
			w.flushing = false
			w.mu.Unlock()
		}()

		const (
			// Long enough that a pause between tokens is not mistaken for the
			// end of a turn, short enough that a held prompt is not left
			// sitting once the agent really has stopped.
			quietFor = 6 * time.Second
			tick     = 2 * time.Second
			giveUp   = 30 * time.Minute
		)
		deadline := time.Now().Add(giveUp)

		for {
			w.mu.RLock()
			pending := len(w.queued)
			// Quiet alone, not the activity field. A refused connection is
			// left with activity stuck at "streaming" indefinitely, because
			// the frame that would clear it is the one that never arrives, so
			// requiring an empty activity means never resending at all.
			// Silence on the socket is the only trustworthy signal here.
			idle := time.Since(w.lastSeen) >= quietFor
			w.mu.RUnlock()
			if pending == 0 || time.Now().After(deadline) {
				return
			}
			if idle {
				w.mu.Lock()
				if len(w.queued) == 0 {
					w.mu.Unlock()
					return
				}
				next := w.queued[0]
				w.queued = w.queued[1:]
				w.mu.Unlock()

				if err := w.Send(next.Content); err != nil {
					w.log.Warn("could not resend a prompt jcode refused",
						"session", w.sessionID, "error", err)
					w.mu.Lock()
					w.queued = append([]QueuedMessage{next}, w.queued...)
					w.mu.Unlock()
					return
				}
				// The auto-resend above already calls Send, which sets
				// inFlight; a refusal re-queues it there, not here. This
				// event marks the case that matters to a client watching the
				// queue: the entry is gone because it was actually sent, not
				// because it silently vanished.
				w.bus.Emit(events.TypeMessageDequeued, w.sessionID, map[string]any{
					"id":     next.ID,
					"reason": "sent",
				})
				// One at a time: a second prompt sent immediately would be
				// refused for exactly the same reason as the first.
				time.Sleep(quietFor)
			}
			time.Sleep(tick)
		}
	}()
}

// DisableAutoFlush stops the background drain loop that flushQueued would
// otherwise start once a prompt is queued. Test-only: it lets a test act on
// a queued prompt (RemoveQueued, ForcePushQueued) without racing the drain
// loop over the same entry, since both would otherwise be free to resend or
// remove it the moment the mock bridge falls quiet.
func (w *Watcher) DisableAutoFlush() {
	w.mu.Lock()
	w.autoFlushDisabled = true
	w.mu.Unlock()
}

// RemoveQueued deletes one held prompt without ever sending it.
//
// Returns an error if id does not name a currently queued prompt, which
// covers the double-click case (the user's first click already removed it,
// perhaps because the turn ended and flushQueued sent it) without the
// caller needing to re-check the queue first.
func (w *Watcher) RemoveQueued(id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, m := range w.queued {
		if m.ID == id {
			w.queued = append(w.queued[:i], w.queued[i+1:]...)
			w.bus.Emit(events.TypeMessageDequeued, w.sessionID, map[string]any{
				"id":     id,
				"reason": "deleted",
			})
			return nil
		}
	}
	return fmt.Errorf("%w: %s is not queued", ErrQueuedMessageNotFound, id)
}

// EditQueued rewrites one held prompt in place, keeping its position in the
// queue.
//
// Correcting a queued prompt was otherwise a delete followed by a fresh send,
// which is not the same operation: the replacement goes to the back of the
// queue, so a typo fixed in the first of three held prompts silently reordered
// them and the agent would have run them out of sequence. Editing in place
// keeps the order the user chose.
//
// Empty content is refused rather than treated as a delete. Deleting is its own
// action with its own button, and a prompt that vanished because a text box was
// cleared is a surprising way to lose work.
func (w *Watcher) EditQueued(id, content string) error {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return fmt.Errorf("%w: a queued prompt cannot be emptied; delete it instead", ErrEmptyPrompt)
	}
	w.mu.Lock()
	for i, m := range w.queued {
		if m.ID == id {
			w.queued[i].Content = trimmed
			w.mu.Unlock()
			w.bus.Emit(events.TypeMessageEdited, w.sessionID, map[string]any{
				"id":      id,
				"content": trimmed,
			})
			return nil
		}
	}
	w.mu.Unlock()
	return fmt.Errorf("%w: %s is not queued", ErrQueuedMessageNotFound, id)
}

// ForcePushQueued interrupts the running turn, sends the named queued
// prompt, and removes it from the queue.
//
// The three effects are sequenced, not run concurrently, because each
// depends on the one before it: sending before the interrupt lands would
// just be refused again the same way the original send was, and removing
// from the queue before the send is confirmed accepted would lose the
// prompt if the send itself failed.
//
// jcode's Cancel does not wait for the turn to actually stop, so a small
// settle window follows it before sending: sending immediately raced the
// harness and was refused with the same "already processing" error the
// user was trying to force past, which made the button look broken.
func (w *Watcher) ForcePushQueued(ctx context.Context, id string) error {
	w.mu.RLock()
	var content string
	found := false
	for _, m := range w.queued {
		if m.ID == id {
			content = m.Content
			found = true
			break
		}
	}
	w.mu.RUnlock()
	if !found {
		return fmt.Errorf("%w: %s is not queued", ErrQueuedMessageNotFound, id)
	}

	if err := w.Interrupt(ctx); err != nil {
		return fmt.Errorf("interrupt before force-push: %w", err)
	}

	const (
		settleFor = 500 * time.Millisecond
		retryFor  = 5 * time.Second
		retryTick = 500 * time.Millisecond
	)
	time.Sleep(settleFor)

	deadline := time.Now().Add(retryFor)
	var sendErr error
	for {
		sendErr = w.Send(content)
		if sendErr == nil {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(retryTick)
	}
	if sendErr != nil {
		return fmt.Errorf("send forced prompt: %w", sendErr)
	}

	w.mu.Lock()
	for i, m := range w.queued {
		if m.ID == id {
			w.queued = append(w.queued[:i], w.queued[i+1:]...)
			break
		}
	}
	w.mu.Unlock()
	w.bus.Emit(events.TypeMessageDequeued, w.sessionID, map[string]any{
		"id":     id,
		"reason": "forced",
	})
	return nil
}

// newQueuedID mints an identifier for a held prompt. jcode assigns nothing
// to a refused send, so this is entirely the Manager's own bookkeeping.
func newQueuedID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("queued_%d", time.Now().UnixNano())
	}
	return "queued_" + hex.EncodeToString(buf)
}

// isQueuedNotice reports whether an error frame is jcode refusing a prompt
// because a turn is already running.
//
// It is a refusal, not a queue: jcode acknowledges the send with
// `message_accepted`, emits this a moment later, and then never delivers the
// prompt. Verified live against the bridge, and the reason the Manager keeps
// its own queue.
//
// Matched on the message rather than the code: the bridge sends code
// "internal" for this, which is indistinguishable from a genuine internal
// fault, so the text is the only signal available. Deliberately narrow, so an
// unrelated internal error is still reported as one.
func isQueuedNotice(message string) bool {
	return strings.Contains(strings.ToLower(message), "already processing a message")
}

// friendlyError renders a message the UI can show without exposing provider
// internals or stack traces.
func friendlyError(code ManagerErrorCode, raw string) string {
	switch code {
	case CodeSessionNotFound:
		return "This session is no longer available on the jcode server."
	case CodeHarnessAPIUnsupported:
		return "This jcode version does not support the requested operation."
	case CodeInvalidInput:
		return "jcode rejected the request as invalid."
	case CodeTimeout:
		return "The request to jcode timed out."
	case CodeServerNotFound, CodeServerConnectionFailed:
		return "The jcode server is not currently reachable."
	case CodeSessionInUse:
		return "This session is open in a jcode window. Close it there to open it here."
	default:
		if len(raw) > 0 && len(raw) < 160 && raw[0] != '{' {
			return raw
		}
		return "The agent reported an error. See details for the raw message."
	}
}

func (w *Watcher) setState(s State) {
	w.mu.Lock()
	w.state = s
	// A frame has spoken, so the guess made at attach is no longer load-bearing.
	w.inferredAt = time.Time{}
	/*
	 * And neither is the stream, unless this frame is the one that starts it.
	 *
	 * Every caller here is a real state transition: message_accepted, turn_done,
	 * an error, a stop. Each of those settles the question the stream was
	 * standing in for, so the stream-backed expiry stops applying. Leaving it
	 * set would mean a session that properly completed still carried a reason
	 * to be retired later, which is harmless today and exactly the kind of
	 * stale flag that becomes a bug when someone adds a third state path.
	 */
	if s != StateRunning {
		w.streamingSince = time.Time{}
	}
	w.mu.Unlock()
}

// seedRunningFrom records how recently jcode wrote to this session before the
// Manager attached to it. Must be called before Start.
func (w *Watcher) seedRunningFrom(updatedAtMS int64) {
	w.mu.Lock()
	w.seedUpdatedAtMS = updatedAtMS
	w.mu.Unlock()
}

// pinWorkingDir fixes the directory inferred from the transcript so attach
// replies cannot replace it with the launch directory. Must be called before
// Start. An empty dir leaves jcode's value in charge.
func (w *Watcher) pinWorkingDir(dir string) {
	if dir == "" {
		return
	}
	w.mu.Lock()
	w.pinnedWorkDir = dir
	w.workDir = dir
	w.mu.Unlock()
}

// seedWorkingDir is the folder to show until jcode reports one. It never replaces a folder already known, and jcode's
// own answer still wins when it arrives (unlike pinWorkingDir).
func (w *Watcher) seedWorkingDir(dir string) {
	if dir == "" {
		return
	}
	w.mu.Lock()
	if w.workDir == "" {
		w.workDir = dir
	}
	w.mu.Unlock()
}

// markStreaming records that output is arriving right now.
//
// The watcher used to learn a turn had begun from exactly one event,
// `message_accepted`, which the bridge sends only to the connection that
// submitted the message. Open a session in a terminal, type there, and the
// Manager's watcher receives every text delta, tool call and usage frame of
// that turn but no acceptance, so it reported IDLE while visibly streaming the
// agent's output into the browser.
//
// Deltas and tool frames are proof of work by themselves: they cannot arrive
// unless the agent is producing something. Only the three resting states are
// promoted: IDLE, UNKNOWN, and COMPLETED, the last because `turn_done` settles
// to idle and a follow-on turn must be able to lift it again. A session that is
// stopping, erroring or waiting for input keeps its state, so a straggling
// frame cannot paper over a condition the user needs to see.
func (w *Watcher) markStreaming() {
	w.mu.Lock()
	promote := w.state == StateIdle || w.state == StateUnknown || w.state == StateCompleted
	if promote {
		w.state = StateRunning
	}
	/*
	 * Output is arriving, so the attach-time guess is no longer what is holding
	 * this session up: the stream is. Cleared whether or not the state changed,
	 * because a seeded RUNNING that turns out to be correct is exactly the case
	 * that would otherwise lapse mid-turn.
	 *
	 * What this does NOT do any more is make the RUNNING permanent. It used to,
	 * and a session sat RUNNING for twelve hours because of it: the last frame
	 * was a failed tool call, `turn_done` never arrived, and with the guess
	 * cleared there was no path back to idle at all. `streamingSince` records
	 * that the state rests on a stream, so `Snapshot` can retire it when the
	 * stream stops. See the expiry there.
	 */
	w.inferredAt = time.Time{}
	w.streamingSince = time.Now()
	w.mu.Unlock()
	if promote {
		w.bus.Emit(events.TypeSessionStatusChanged, w.sessionID, map[string]any{
			"state": StateRunning,
		})
	}
}

func (w *Watcher) setConn(c ConnectionState) {
	w.mu.Lock()
	w.conn = c
	w.mu.Unlock()
}

func (w *Watcher) setActivity(a string) {
	w.mu.Lock()
	w.activity = a
	w.mu.Unlock()
}

func (w *Watcher) addAttention(r AttentionReason) {
	w.mu.Lock()
	w.attn[r] = true
	w.mu.Unlock()
	w.bus.Emit(events.TypeAttention, w.sessionID, map[string]any{"reason": r})
}

func (w *Watcher) clearAttention() {
	w.mu.Lock()
	w.attn = map[AttentionReason]bool{}
	w.mu.Unlock()
}

// Acknowledge clears attention state, which otherwise persists until resolved.
func (w *Watcher) Acknowledge() {
	w.clearAttention()
	w.bus.Emit(events.TypeSessionUpdated, w.sessionID, w.Snapshot())
}

// State is the current normalized state.
func (w *Watcher) State() State {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.state
}

// Snapshot is the current view of the session.
func (w *Watcher) Snapshot() Snapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()

	reasons := make([]AttentionReason, 0, len(w.attn))
	for r := range w.attn {
		reasons = append(reasons, r)
	}

	// A guessed running state has to be able to expire.
	//
	// Attaching to a session that looked busy seeds RUNNING, and only a frame
	// clears it. A session that finished just before the Manager attached sends
	// no frames at all, so that guess froze: the reported session sat RUNNING
	// with zero token usage and no event ever received, long after jcode had
	// stopped writing to it. The guess now lapses on the same window it was made
	// with, which is the honest lifetime of evidence nothing has renewed.
	state := w.state
	source := StateSourceObserved
	if !w.inferredAt.IsZero() {
		source = StateSourceInferred
	}
	if state == StateRunning && !w.inferredAt.IsZero() && time.Since(w.inferredAt) > RunningWindow {
		state = StateIdle
		// The guess expired, so IDLE here is the absence of evidence rather than
		// something seen. Saying OBSERVED would overstate it.
		source = StateSourceInferred
	}

	/*
	 * A stream that stopped without ending the turn.
	 *
	 * `turn_done` is the frame that settles a turn, and the bridge does not
	 * always send it: the queue-flush code above documents a connection whose
	 * send was refused never receiving one again, verified live. A failed tool
	 * call produced the same silence on the reported session, which then sat
	 * RUNNING for twelve hours with `currentActivity: "streaming"` while the
	 * harness said its last write was twelve hours ago.
	 *
	 * So a RUNNING that rests on a stream is only as good as the stream. The
	 * measure is `lastSeen`, the last frame of *any* kind on this connection,
	 * rather than `streamingSince`: a long tool call is silent on deltas but
	 * the socket keeps talking, and timing from the start of the stream would
	 * cut off a genuinely working agent mid-turn. Silence on the whole socket
	 * is the same signal the queue drains on, for the same measured reason.
	 *
	 * The window is the one the rest of this file already uses, so there is one
	 * answer to "how long is evidence good for" rather than two that drift.
	 */
	if state == StateRunning && !w.streamingSince.IsZero() &&
		time.Since(w.lastSeen) > RunningWindow {
		state = StateIdle
		// Deduced from silence, not seen. The UI says so, which is the whole
		// point of carrying a source at all.
		source = StateSourceInferred
	}

	freshness := FreshnessLive
	if w.conn != ConnConnected {
		freshness = FreshnessStale
	}

	/*
	 * The activity label follows the state it describes.
	 *
	 * "streaming" beside an idle session is the same stale claim in a second
	 * place, and it is the one that was actually visible: the reported session
	 * read `currentActivity: "streaming"` twelve hours after its last frame.
	 * Cleared here rather than in the field, so the stored value still reflects
	 * the last frame seen and only the reported view is corrected.
	 */
	activity := w.activity
	if state != StateRunning {
		activity = ""
	}

	// Copied, not aliased: the caller's Snapshot must not change out from
	// under it if a queue mutation runs concurrently. Nil rather than an
	// empty non-nil slice when there is nothing queued, so it is omitted
	// from the JSON the same as every other omitempty field here.
	var queued []QueuedMessage
	if len(w.queued) > 0 {
		queued = make([]QueuedMessage, len(w.queued))
		copy(queued, w.queued)
	}

	return Snapshot{
		SessionID:       w.sessionID,
		State:           state,
		StateSource:     source,
		ConnectionState: w.conn,
		Provider:        w.provider,
		Model:           w.model,
		Title:           w.title,
		WorkingDir:      w.workDir,
		Usage:           w.usage,
		CurrentActivity: activity,
		Attention:       reasons,
		LastError:       w.lastErr,
		LastSeenAt:      w.lastSeen,
		Freshness:       freshness,
		Queued:          queued,
	}
}

// client returns the live harness client, or an error when disconnected.
func (w *Watcher) harnessClient() (*harness.Client, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.client == nil {
		return nil, fmt.Errorf("session %s is not connected to jcode", w.sessionID)
	}
	return w.client, nil
}

// History re-reads the authoritative transcript from jcode. The Manager keeps
// no transcript of its own, so this is the only source.
func (w *Watcher) History(ctx context.Context) ([]harness.HistoryMessage, error) {
	c, err := w.harnessClient()
	if err != nil {
		return nil, err
	}
	return c.GetHistory(ctx, w.sessionID)
}

// Send submits a user prompt. The harness acknowledges by event, not by reply.
func (w *Watcher) Send(content string) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	// Held so a refusal can identify which prompt was dropped. jcode's error
	// frame carries no content of its own.
	w.mu.Lock()
	w.inFlight = content
	w.mu.Unlock()
	return c.SendMessage(w.sessionID, content, false)
}

// Steer queues a soft interrupt for the running turn. This is deliberately
// distinct from Send: jcode's queue semantics must not be collapsed into a
// generic chat queue.
func (w *Watcher) Steer(ctx context.Context, content string, urgent bool) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	return c.SoftInterrupt(ctx, w.sessionID, content, urgent)
}

// Interrupt cancels the current turn. The session remains available; protocol
// v1 exposes no separate "stop session" operation.
func (w *Watcher) Interrupt(ctx context.Context) error {
	w.mu.Lock()
	w.turnCancelled = true
	w.mu.Unlock()
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	w.setState(StateStopping)
	return c.Cancel(ctx, w.sessionID)
}

// Compact asks jcode to summarise the transcript, freeing context without
// losing the thread. Asynchronous: the summary arrives as a `compacted` event,
// which this watcher already forwards onto the bus.
func (w *Watcher) Compact(ctx context.Context) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	return c.Compact(ctx, w.sessionID)
}

// Fork copies this session into a new one (ROADMAP S1).
func (w *Watcher) Fork(ctx context.Context) (*harness.SessionInfo, error) {
	c, err := w.harnessClient()
	if err != nil {
		return nil, err
	}
	return c.ForkSession(ctx, w.sessionID)
}

// Clear discards the transcript and keeps the session. Destructive: the caller
// is responsible for having asked.
func (w *Watcher) Clear(ctx context.Context) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	return c.Clear(ctx, w.sessionID)
}

// Rename sets the session title over this watcher's attached connection.
// Empty title restores the generated one.
func (w *Watcher) Rename(ctx context.Context, title string) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	return c.RenameSession(ctx, w.sessionID, title)
}

// Models lists the models this session can switch to.
func (w *Watcher) Models(ctx context.Context) ([]string, string, error) {
	c, err := w.harnessClient()
	if err != nil {
		return nil, "", err
	}
	return c.ListModels(ctx, w.sessionID)
}

/*
 * SearchText finds text in the session's working directory.
 *
 * Goes through the Watcher rather than a fresh connection because the bridge
 * scopes the search to whatever session that connection last attached, and
 * refuses outright when nothing is attached. A Watcher already owns an
 * attached connection, so this is the one place the requirement is met by
 * construction rather than by remembering to attach first.
 */
func (w *Watcher) SearchText(ctx context.Context, query, subdir string, limit int) ([]harness.TextMatch, error) {
	c, err := w.harnessClient()
	if err != nil {
		return nil, err
	}
	return c.SearchText(ctx, w.sessionID, query, subdir, limit)
}

// ReadFile reads one file from the session's working directory. Attachment
// scopes it to that directory, and the bridge refuses a path containing "..".
func (w *Watcher) ReadFile(ctx context.Context, path string, maxBytes int) (*harness.FileContent, error) {
	c, err := w.harnessClient()
	if err != nil {
		return nil, err
	}
	return c.ReadFile(ctx, w.sessionID, path, maxBytes)
}

// SetModel switches the session's model.
func (w *Watcher) SetModel(ctx context.Context, model string) error {
	c, err := w.harnessClient()
	if err != nil {
		return err
	}
	if err := c.SetModel(ctx, w.sessionID, model); err != nil {
		return err
	}
	w.mu.Lock()
	w.model = model
	w.mu.Unlock()
	w.bus.Emit(events.TypeSessionUpdated, w.sessionID, w.Snapshot())
	return nil
}

// Stop detaches and closes this watcher's connection. It never stops the jcode
// session: the server owns session lifetime.
func (w *Watcher) Stop() {
	w.stop(true)
}

/**
 * Discard shuts a watcher down without detaching its session.
 *
 * For a duplicate watcher that lost the race to register: another watcher is
 * attached to the same session on a different connection, and detaching is
 * session-scoped rather than connection-scoped, so detaching here would revoke
 * the winner's attachment and leave it answering for whatever its connection
 * attaches to next.
 *
 * The connection is closed rather than pooled, because a connection still
 * attached to a live session is not safe to hand to the next watcher. That
 * costs one connection, which is the cheaper of the two mistakes.
 */
func (w *Watcher) Discard() {
	w.stop(false)
}

func (w *Watcher) stop(detach bool) {
	if w.cancel != nil {
		w.cancel()
	}
	// Wait for the run loop to let go of the connection before touching it. It
	// reads frames on the same socket, so detaching underneath it would race the
	// reader.
	select {
	case <-w.done:
	case <-time.After(3 * time.Second):
	}

	w.mu.RLock()
	client := w.client
	w.mu.RUnlock()
	/**
	 * Let go of the connection before parking it.
	 *
	 * The pool hands this same connection to the next watcher, which attaches
	 * its own session over it, and `attach_session` replaces the attachment
	 * rather than adding to one. A stopped watcher still holding the pointer
	 * therefore has a live handle to a connection that now answers for a
	 * different session, and every session-scoped request it makes returns that
	 * other session's data under this session's id.
	 *
	 * That is not hypothetical: a watcher for session_sabertooth_… kept its
	 * pointer after stopping, the connection was reused for session_tiger_…, and
	 * the Manager then served tiger's transcript to anyone opening sabertooth's
	 * URL. Clearing it here makes the mistake unexpressible; harnessClient
	 * reports "not connected" instead, which is true.
	 */
	w.mu.Lock()
	w.client = nil
	w.mu.Unlock()
	if client != nil {
		if !detach {
			// Never pooled: this connection is still attached to a session
			// somebody else owns.
			_ = client.Close()
			return
		}
		detachCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := client.DetachSession(detachCtx, w.sessionID)
		cancel()
		// Closing here is what produced 262 stray sessions in a day: the next
		// watcher had to dial, and jcode makes a session on every connection's
		// first attach. A detached connection is reusable, so it goes back to the
		// pool. One that would not detach is closed, since its state is unknown.
		if w.pool != nil && err == nil {
			w.pool.put(client)
		} else {
			_ = client.Close()
		}
	}
}

// turnSummary is what the turn that just ended did, for its notification:
// the last thing the agent said, how long it took and how much it did.
// turnWasSilent: the turn that just ended produced no text and ran no tools, and was not cancelled.
func (w *Watcher) turnWasSilent() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return !w.turnCancelled && w.turnTools == 0 && strings.TrimSpace(w.turnText.String()) == "" && !w.turnStarted.IsZero()
}

func (w *Watcher) turnSummary() map[string]any {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := map[string]any{"tools": w.turnTools}
	if !w.turnCancelled && w.turnTools == 0 && strings.TrimSpace(w.turnText.String()) == "" && !w.turnStarted.IsZero() {
		out["noReply"] = true
	}
	if w.turnFailed > 0 {
		out["toolsFailed"] = w.turnFailed
	}
	if !w.turnStarted.IsZero() {
		out["seconds"] = int(time.Since(w.turnStarted).Seconds())
	}
	if t := strings.TrimSpace(w.turnText.String()); t != "" {
		out["lastText"] = t[max(0, len(t)-1500):]
	}
	if a := strings.TrimSpace(w.turnAsked); a != "" {
		out["asked"] = a[:min(len(a), 300)]
	}
	return out
}
