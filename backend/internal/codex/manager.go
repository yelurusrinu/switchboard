package codex

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

/**
 * Manager owns the Codex sessions this process has created.
 *
 * The same shape as internal/claudecode's manager, and for the same reasons:
 * the conversation itself lives wherever the CLI keeps it, and this holds only
 * what the Manager needs and the CLI does not expose, namely which sessions
 * exist, where each runs, and whether a turn is in flight.
 *
 * One field has no equivalent there. Codex assigns its own thread id rather
 * than accepting ours, so resuming depends on remembering it; see Adopt for
 * how a thread learned in a previous process is restored.
 */
type Manager struct {
	log *slog.Logger

	mu       sync.RWMutex
	sessions map[string]*Session
	// created records when each session was made, which is the only ordering
	// available before a turn has run.
	created map[string]time.Time
	// lastPrompt is the instruction of the turn in flight, so the UI can offer
	// to correct it the way it can for the other runtimes.
	lastPrompt map[string]string
}

func NewManager(log *slog.Logger) *Manager {
	return &Manager{
		log:        log,
		sessions:   map[string]*Session{},
		created:    map[string]time.Time{},
		lastPrompt: map[string]string{},
	}
}

// Info is a Codex session as the API reports it.
type Info struct {
	SessionID  string    `json:"sessionId"`
	Runtime    string    `json:"runtime"`
	WorkingDir string    `json:"workingDir"`
	Running    bool      `json:"running"`
	CreatedAt  time.Time `json:"createdAt"`
	// ThreadID is the CLI's own id, empty until a turn has run. Reported so the
	// Manager's store can persist it and resume after a restart.
	ThreadID string `json:"threadId,omitempty"`
	// The chosen model, or "" for the CLI's default.
	Model string `json:"model,omitempty"`
	// TranscriptBytes is the size of the thread's rollout on disk, and 0 for a
	// session whose first turn has not run. Reported so a Codex row in the
	// sidebar carries the same figure as a jcode or Claude Code one.
	TranscriptBytes int64 `json:"transcriptBytes"`
}

// Create makes a session. Nothing runs until the first message.
func (m *Manager) Create(workingDir string) Info {
	id := uuid.NewString()
	session := NewSession(id, workingDir)
	now := time.Now().UTC()

	m.mu.Lock()
	m.sessions[id] = session
	m.created[id] = now
	m.mu.Unlock()

	return Info{
		SessionID:  id,
		Runtime:    "codex",
		WorkingDir: workingDir,
		CreatedAt:  now,
	}
}

/**
 * Adopt restores a session recorded by a previous process.
 *
 * threadID is what makes it resumable, and an empty one is meaningful rather
 * than missing: it says the session was created but never ran a turn, so the
 * next message starts a fresh thread instead of resuming a thread the CLI
 * never made.
 */
func (m *Manager) Adopt(id, workingDir, threadID string, createdAt time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[id]; exists {
		return
	}
	session := NewSession(id, workingDir)
	if threadID != "" {
		session.SetThreadID(threadID)
	}
	m.sessions[id] = session
	m.created[id] = createdAt
}

func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	session, ok := m.sessions[id]
	return session, ok
}

// List reports every session, newest first.
func (m *Manager) List() []Info {
	// One walk of the rollout directory for the whole listing, taken before
	// the lock: asking per session would put a disk walk per row inside it.
	sizes := TranscriptBytes()

	m.mu.RLock()
	out := make([]Info, 0, len(m.sessions))
	for id, session := range m.sessions {
		thread := session.ThreadID()
		out = append(out, Info{
			SessionID:       id,
			Runtime:         "codex",
			WorkingDir:      session.WorkingDir,
			Running:         session.Running(),
			CreatedAt:       m.created[id],
			ThreadID:        thread,
			TranscriptBytes: sizes[thread],
		})
	}
	m.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// InFlightPrompt is the instruction of the turn currently running, if any.
func (m *Manager) InFlightPrompt(id string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastPrompt[id]
}

/**
 * Send runs one turn in the background.
 *
 * onEvent streams as the turn goes; onDone reports the outcome. Both are
 * called from the goroutine, so callers that touch shared state must guard it.
 */
func (m *Manager) Send(id, prompt string, onEvent func(Event), onDone func(*Turn, error)) error {
	session, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("unknown codex session %s", id)
	}
	if session.Running() {
		return fmt.Errorf("a turn is already running")
	}

	m.mu.Lock()
	m.lastPrompt[id] = prompt
	m.mu.Unlock()

	go func() {
		// Not the request's context: the turn must outlive the HTTP call that
		// started it. A generous ceiling instead, so a wedged CLI cannot hold a
		// session busy forever.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()

		turn, err := session.Send(ctx, prompt, onEvent)

		m.mu.Lock()
		delete(m.lastPrompt, id)
		m.mu.Unlock()

		if err != nil && m.log != nil {
			m.log.Debug("codex turn failed", "session", id, "error", err)
		}
		if onDone != nil {
			onDone(turn, err)
		}
	}()
	return nil
}

// Interrupt stops the running turn.
func (m *Manager) Interrupt(id string) error {
	session, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("unknown codex session %s", id)
	}
	return session.Interrupt()
}

/**
 * Capabilities says what a Codex session can actually do.
 *
 * Identical to Claude Code's today, and stated separately rather than shared
 * because the two runtimes are not obliged to stay the same: folding them into
 * one constant would make a future difference look like a mistake.
 */
type Capabilities struct {
	Steer     bool `json:"steer"`
	Queue     bool `json:"queue"`
	Compact   bool `json:"compact"`
	Clear     bool `json:"clear"`
	Insights  bool `json:"insights"`
	Interrupt bool `json:"interrupt"`
	Resume    bool `json:"resume"`
}

// CodexCapabilities is what this runtime supports.
func CodexCapabilities() Capabilities {
	return Capabilities{
		// No mid-turn channel: a subprocess cannot be steered or queued into.
		Steer: false,
		Queue: false,
		// Context operations belong to jcode's own harness.
		Compact:  false,
		Clear:    false,
		Insights: false,
		// Signalling the process works, and `exec resume` works.
		Interrupt: true,
		Resume:    true,
	}
}
