package claudecode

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
 * Manager owns the Claude Code sessions this process has created.
 *
 * Sessions live in memory plus on disk: the conversation is Claude Code's own
 * JSONL, and this holds the small amount the Manager needs that the CLI does
 * not expose, namely which sessions exist, where each runs, and whether a turn
 * is in flight.
 *
 * Deliberately not persisted here. The transcript on disk is the durable record
 * and the Manager's own store already remembers metadata; keeping a third copy
 * of session state would be a third thing to contradict the other two.
 */
type Manager struct {
	log *slog.Logger

	mu       sync.RWMutex
	sessions map[string]*Session
	// created records when each session was made, which is the only ordering
	// available before a turn has run.
	created map[string]time.Time
	// lastPrompt is the instruction of the turn in flight, so the UI can offer
	// to correct it the way it can for jcode.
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

// Info is a Claude Code session as the API reports it.
type Info struct {
	SessionID  string    `json:"sessionId"`
	Runtime    string    `json:"runtime"`
	WorkingDir string    `json:"workingDir"`
	Running    bool      `json:"running"`
	CreatedAt  time.Time `json:"createdAt"`
	// Size of the stored conversation, the same figure the sidebar shows for a
	// jcode session. Read from disk on listing rather than tracked, because the
	// CLI owns the file and writes to it outside this process.
	TranscriptBytes int64 `json:"transcriptBytes"`
	// The chosen model, or "" for the CLI's default.
	Model string `json:"model,omitempty"`
}

// Create makes a session. Nothing runs until the first message.
func (m *Manager) Create(workingDir string) Info {
	session := NewSession(uuid.NewString(), workingDir)

	m.mu.Lock()
	m.sessions[session.ID] = session
	m.created[session.ID] = time.Now().UTC()
	m.mu.Unlock()

	return Info{
		SessionID:  session.ID,
		Runtime:    "claude-code",
		WorkingDir: workingDir,
		CreatedAt:  m.created[session.ID],
	}
}

// Adopt registers a session this process did not create, so a restart does not
// lose the ability to continue a conversation that is still on disk.
//
// `resumable` says whether the CLI actually has this conversation. A row is
// recorded when the Manager mints an id, which is before the first turn runs,
// so a session whose first turn never completed is recorded but unknown to the
// CLI. Adopting that as resumable sent `--resume <id>` for a conversation that
// was never created, and the CLI answered "No conversation found with session
// ID" on every message: the session opened, showed an empty transcript, and
// refused to talk, for good. Treating it as unstarted lets the next message
// claim the id with `--session-id` and bring the conversation into being.
func (m *Manager) Adopt(id, workingDir string, createdAt time.Time, resumable bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[id]; exists {
		return
	}
	session := NewSession(id, workingDir)
	session.started = resumable
	m.sessions[id] = session
	m.created[id] = createdAt
}

// Get returns a session by id.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	session, ok := m.sessions[id]
	return session, ok
}

// List returns every known session, newest first.
func (m *Manager) List() []Info {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Info, 0, len(m.sessions))
	for id, session := range m.sessions {
		out = append(out, Info{
			SessionID:       id,
			Runtime:         "claude-code",
			WorkingDir:      session.WorkingDir,
			Running:         session.Running(),
			CreatedAt:       m.created[id],
			TranscriptBytes: TranscriptBytes(session.WorkingDir, id),
			Model:           session.Model(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// InFlightPrompt returns the instruction of the running turn, or "".
func (m *Manager) InFlightPrompt(id string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastPrompt[id]
}

/**
 * Send runs a turn in the background and reports its events.
 *
 * Asynchronous because a turn takes as long as the model takes, and an HTTP
 * request that waits for it would hold a connection open for minutes and time
 * out. The caller gets an immediate acknowledgement; the events arrive through
 * onEvent, which is how the Manager forwards them to the browser.
 */
func (m *Manager) Send(id, prompt string, onEvent func(Event), onDone func(*Turn, error)) error {
	session, ok := m.Get(id)
	if !ok {
		return fmt.Errorf("unknown claude-code session %s", id)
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
			m.log.Debug("claude-code turn failed", "session", id, "error", err)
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
		return fmt.Errorf("unknown claude-code session %s", id)
	}
	return session.Interrupt()
}

/**
 * Capabilities says what a Claude Code session can actually do.
 *
 * The Manager's UI is built for jcode, which has a mid-turn channel and a state
 * directory full of side-channel facts. Claude Code has neither, so rather than
 * showing controls that fail, the API states the difference and the UI hides
 * what is missing. Honest absence beats a broken button.
 */
type Capabilities struct {
	// Steer needs a mid-turn channel; a subprocess has none.
	Steer bool `json:"steer"`
	// Queue is the harness's own held-message list, which does not exist here.
	Queue bool `json:"queue"`
	// Compact and Clear are jcode context operations.
	Compact bool `json:"compact"`
	Clear   bool `json:"clear"`
	// Insights read ~/.jcode: todos, memories, skills.
	Insights bool `json:"insights"`
	// Interrupt works, by signalling the process.
	Interrupt bool `json:"interrupt"`
	// Resume works, through --resume.
	Resume bool `json:"resume"`
}

// ClaudeCodeCapabilities is what this runtime supports.
func ClaudeCodeCapabilities() Capabilities {
	return Capabilities{
		Steer:     false,
		Queue:     false,
		Compact:   false,
		Clear:     false,
		Insights:  false,
		Interrupt: true,
		Resume:    true,
	}
}
