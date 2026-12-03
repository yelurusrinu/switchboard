package terminal

import (
	"context"
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

/**
 * Policy decides whether a terminal may be opened, and on what terms.
 *
 * The rule the multi-user deployment depends on: no confinement, no terminal.
 * A shell there runs as the service account, which can read every account's
 * workspace and the host's secrets, so opening one without the kernel boundary
 * would hand that to anyone with a login. Refused, with the reason.
 *
 * The single-user desktop app (local trust) is the one exception, and only
 * when the sandbox itself is unavailable: the person at the keyboard already
 * owns the machine, so an unconfined shell grants nothing they lack. The UI
 * says so on screen rather than implying a boundary.
 *
 * JCM_TERMINAL=off removes the runtime entirely, for a deployment that does
 * not want interactive shells at all.
 */
type Policy struct {
	// SingleUser is true for the local-trust desktop app.
	SingleUser bool
}

// Enabled reports whether the Terminal runtime is offered at all.
func Enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("JCM_TERMINAL"))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// Status is what the UI needs to decide whether to offer a terminal.
type Status struct {
	Available   bool        `json:"available"`
	Confinement Confinement `json:"confinement"`
	// Reason is set when Available is false.
	Reason string `json:"reason,omitempty"`
}

// Status reports whether a terminal can be opened under this policy.
func (p Policy) Status() Status {
	if !Enabled() {
		return Status{Reason: "Terminals are turned off on this server."}
	}
	c := Probe()
	if !c.Available && !p.SingleUser {
		return Status{
			Confinement: c,
			Reason: "This server cannot confine a shell to your workspace (" + c.Reason +
				"), so terminals are not offered here.",
		}
	}
	return Status{Available: true, Confinement: c}
}

// ErrUnavailable is returned by Open when the policy refuses a terminal.
var ErrUnavailable = errors.New("terminal unavailable")

/**
 * Manager owns the running shells.
 *
 * In memory only: a shell is a process, and a process does not survive the
 * Manager restarting. The session list reflects that honestly rather than
 * showing rows for shells that are gone.
 */
type Manager struct {
	Policy Policy

	mu       sync.RWMutex
	sessions map[string]*Session
}

func NewManager(p Policy) *Manager {
	return &Manager{Policy: p, sessions: map[string]*Session{}}
}

/**
 * Open starts a shell in dir, confined to workspace, owned by owner.
 *
 * dir must already have been resolved inside workspace by the caller; this
 * checks again, because the check is cheap and the cost of trusting a caller
 * that forgot is a shell anywhere on the disk.
 */
func (m *Manager) Open(workspace, dir, owner string) (*Session, error) {
	status := m.Policy.Status()
	if !status.Available {
		return nil, errors.Join(ErrUnavailable, errors.New(status.Reason))
	}
	cmd, confined, mechanism, err := Command(workspace, dir)
	if err != nil {
		return nil, err
	}
	if !confined && !m.Policy.SingleUser {
		// Status said a sandbox was available and Command could not use it.
		// Refuse rather than fall through to an unconfined shell.
		return nil, errors.Join(ErrUnavailable, errors.New("the sandbox could not be started"))
	}
	session, err := start(uuid.NewString(), cmd.Dir, owner, cmd, confined, mechanism)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.sessions[session.ID] = session
	m.mu.Unlock()
	return session, nil
}

func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

// List reports every shell, newest first, including ones that have exited
// (shown as stopped until closed, so the scrollback can still be read).
func (m *Manager) List() []*Session {
	m.mu.RLock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Close ends a shell and forgets it.
func (m *Manager) Close(id string) bool {
	m.mu.Lock()
	s, ok := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if ok {
		s.Close()
	}
	return ok
}

// IdleTimeout: a shell with no output and nobody watching for this long is
// closed (ROADMAP P1), so a forgotten terminal does not hold a process and
// its workspace open for ever.
var IdleTimeout = 12 * time.Hour

// CloseIdle closes shells idle past IdleTimeout and returns their ids.
func (m *Manager) CloseIdle(now time.Time) []string {
	var idle []string
	for _, s := range m.List() {
		if s.Idle(now) >= IdleTimeout {
			idle = append(idle, s.ID)
		}
	}
	for _, id := range idle {
		m.Close(id)
	}
	return idle
}

// StartIdleReaper checks every 10 minutes until ctx ends.
func (m *Manager) StartIdleReaper(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				m.CloseIdle(now)
			}
		}
	}()
}

// Shutdown ends every shell, for a clean exit.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	all := m.sessions
	m.sessions = map[string]*Session{}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Add(1)
		go func(s *Session) { defer wg.Done(); s.Close() }(s)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}
