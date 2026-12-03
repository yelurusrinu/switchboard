package events

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
)

// Envelope is the normalized event the browser receives. It carries a
// Manager-assigned sequence number because protocol v1 supplies no event ids,
// so ordering and gap detection are the Manager's responsibility.
type Envelope struct {
	Type      string          `json:"type"`
	Seq       uint64          `json:"seq"`
	Timestamp time.Time       `json:"timestamp"`
	ServerID  string          `json:"serverId,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Manager event type names. These are Manager-owned and stable for the
// frontend; the harness taxonomy is mapped onto them.
const (
	TypeServerConnected    = "server.connected"
	TypeServerDisconnected = "server.disconnected"
	TypeServerReconnecting = "server.reconnecting"

	TypeSessionCreated       = "session.created"
	TypeSessionUpdated       = "session.updated"
	TypeSessionStatusChanged = "session.status_changed"

	TypeTurnStarted    = "session.turn_started"
	TypeTextDelta      = "session.text_delta"
	TypeReasoningDelta = "session.reasoning_delta"
	TypeReasoningDone  = "session.reasoning_done"
	TypeTurnCompleted  = "session.turn_completed"

	TypeToolStarted   = "tool.started"
	TypeToolInput     = "tool.input"
	TypeToolExecution = "tool.execution"
	TypeToolCompleted = "tool.completed"
	TypeToolFailed    = "tool.failed"

	TypeUsageUpdated       = "usage.updated"
	TypeConnectionPhase    = "session.connection_phase"
	TypeBackgroundProgress = "session.background_progress"
	TypeCompacted          = "session.compacted"
	TypeSessionError       = "session.error"
	// A prompt sent mid-turn. jcode reports this as an error frame but queues
	// the message regardless, so it is surfaced as its own benign event.
	TypeMessageQueued = "session.message_queued"
	// A held prompt leaves the queue: sent (the turn ended or it was forced
	// through), or deleted by the user. Distinct from
	// TypeMessageQueued so a client watching the queue's depth does not have
	// to infer "one left" from the absence of anything.
	TypeMessageDequeued = "session.message_dequeued"
	// A held prompt was rewritten in place. It has neither joined nor left the
	// queue, so neither of the two events above says what happened, and a
	// client that only watched those would keep showing the text the user just
	// corrected until the next snapshot refetch.
	TypeMessageEdited = "session.message_edited"
	TypeAttention     = "session.attention"
	// TypeTerminalExited: a Terminal session's shell ended on its own.
	TypeTerminalExited = "terminal.exited"
)

// Bus fans one upstream event out to many browser subscribers.
//
// A slow subscriber must never stall the harness reader, so each subscriber has
// a bounded queue and is dropped from a burst rather than allowed to apply
// backpressure to the whole system.
type Bus struct {
	mu   sync.RWMutex
	subs map[uint64]*Subscriber
	next uint64
	seq  atomic.Uint64
}

// Subscriber is one consumer, typically one browser WebSocket.
type Subscriber struct {
	id      uint64
	ch      chan *Envelope
	bus     *Bus
	dropped atomic.Uint64

	// filter limits delivery. Empty means everything.
	mu       sync.RWMutex
	sessions map[string]bool
	all      bool

	// closed guards the channel. Publish takes it for reading and Close takes it
	// for writing, so a send can never race a close. Without this, a browser tab
	// closing during an event burst panics the process on "send on closed
	// channel", which would take down every other session too.
	closeMu sync.RWMutex
	closed  bool
}

// NewBus creates an empty bus.
func NewBus() *Bus { return &Bus{subs: make(map[uint64]*Subscriber)} }

// Subscribe registers a consumer with a bounded queue.
func (b *Bus) Subscribe(queue int) *Subscriber {
	if queue <= 0 {
		queue = 512
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.next++
	s := &Subscriber{
		id:       b.next,
		ch:       make(chan *Envelope, queue),
		bus:      b,
		sessions: make(map[string]bool),
		all:      true,
	}
	b.subs[s.id] = s
	return s
}

// Events is the subscriber's delivery channel.
func (s *Subscriber) Events() <-chan *Envelope { return s.ch }

// Dropped counts events discarded because this subscriber fell behind. The UI
// uses a non-zero value to trigger a rehydrate rather than showing a gap.
func (s *Subscriber) Dropped() uint64 { return s.dropped.Load() }

// SubscribeAll delivers every event.
func (s *Subscriber) SubscribeAll() {
	s.mu.Lock()
	s.all = true
	s.sessions = map[string]bool{}
	s.mu.Unlock()
}

// SubscribeSessions narrows delivery to the given sessions. The caller is
// responsible for having authorized them.
func (s *Subscriber) SubscribeSessions(ids []string) {
	s.mu.Lock()
	s.all = false
	s.sessions = make(map[string]bool, len(ids))
	for _, id := range ids {
		s.sessions[id] = true
	}
	s.mu.Unlock()
}

func (s *Subscriber) wants(e *Envelope) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.all {
		return true
	}
	// Server-level events are not session-scoped and always matter.
	if e.SessionID == "" {
		return true
	}
	return s.sessions[e.SessionID]
}

// Close removes the subscriber and releases its channel. It is safe to call
// concurrently with Publish and safe to call more than once.
func (s *Subscriber) Close() {
	s.bus.mu.Lock()
	delete(s.bus.subs, s.id)
	s.bus.mu.Unlock()

	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

// deliver sends without ever racing a close.
func (s *Subscriber) deliver(e *Envelope) {
	s.closeMu.RLock()
	defer s.closeMu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- e:
	default:
		// Bounded queue full: count the loss and move on. Stalling here would
		// let one stuck browser tab freeze every session.
		s.dropped.Add(1)
	}
}

// Publish stamps an envelope with the next sequence number and fans it out.
func (b *Bus) Publish(e *Envelope) {
	e.Seq = b.seq.Add(1)
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}

	b.mu.RLock()
	subs := make([]*Subscriber, 0, len(b.subs))
	for _, s := range b.subs {
		subs = append(subs, s)
	}
	b.mu.RUnlock()

	for _, sub := range subs {
		if !sub.wants(e) {
			continue
		}
		sub.deliver(e)
	}
}

// Emit is a convenience for publishing with a marshalled payload.
func (b *Bus) Emit(eventType, sessionID string, payload any) {
	var raw json.RawMessage
	if payload != nil {
		if encoded, err := json.Marshal(payload); err == nil {
			raw = encoded
		}
	}
	b.Publish(&Envelope{Type: eventType, SessionID: sessionID, Payload: raw})
}

// SubscriberCount is exposed for local metrics.
func (b *Bus) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}
