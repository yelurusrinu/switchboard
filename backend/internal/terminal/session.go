// Package terminal runs interactive shells for the Manager's Terminal runtime.
//
// A Terminal session is a login shell on a pseudo-terminal, started in a
// folder inside the owner's workspace and, wherever the host can do it,
// confined by the kernel to that workspace (see confine.go). The browser
// attaches over a WebSocket and sees exactly what the PTY writes.
//
// Unlike the agent runtimes there is no conversation to persist: the shell
// lives as long as the Manager process does, and a reattaching browser is
// shown the recent scrollback so a reload does not blank the screen.
package terminal

import (
	"errors"
	"io"
	"os/exec"
	"sync"
	"time"
)

// ptyHandle is a running process on a pseudo-terminal. Unix uses a PTY and
// process groups (pty_unix.go), Windows uses ConPTY (pty_windows.go).
type ptyHandle interface {
	io.ReadWriter
	// Resize tells the process its new window size.
	Resize(cols, rows uint16) error
	// Wait blocks until the process has exited and returns its exit code
	// (-1 when it was killed by a signal or the code is unknown).
	Wait() int
	// Hangup asks the whole session to end and releases the terminal.
	Hangup()
	// Kill ends it for certain.
	Kill()
	// Close releases the terminal's handles.
	Close() error
}

// scrollbackBytes is how much recent output is replayed to a browser that
// attaches to a running shell. Enough for a few screens of a build log; a
// terminal's history beyond that belongs in a file, not in memory.
const scrollbackBytes = 256 * 1024

// ErrClosed is returned when writing to a shell that has exited.
var ErrClosed = errors.New("the terminal has exited")

/**
 * Session is one shell on one PTY.
 *
 * Output is fanned out to any number of attached viewers (the same session
 * open in two windows shows the same screen) and kept in a bounded ring so a
 * late viewer starts with context.
 */
type Session struct {
	ID         string
	WorkingDir string
	Owner      string
	CreatedAt  time.Time
	// Confined says whether the kernel is enforcing the workspace boundary,
	// and Confinement names the mechanism, so the UI can state it plainly.
	Confined    bool
	Confinement string

	pty ptyHandle

	mu        sync.Mutex
	buf       []byte
	viewers   map[chan []byte]struct{}
	exited    bool
	exitCode  int
	done      chan struct{}
	lastWrite time.Time
}

// start launches cmd on a new PTY and begins pumping its output.
func start(id, dir, owner string, cmd *exec.Cmd, confined bool, how string) (*Session, error) {
	h, err := startPTY(cmd, 100, 30)
	if err != nil {
		return nil, err
	}
	s := &Session{
		ID:          id,
		WorkingDir:  dir,
		Owner:       owner,
		CreatedAt:   time.Now().UTC(),
		Confined:    confined,
		Confinement: how,
		pty:         h,
		viewers:     map[chan []byte]struct{}{},
		done:        make(chan struct{}),
	}
	go s.pump()
	return s, nil
}

func (s *Session) pump() {
	chunk := make([]byte, 32*1024)
	for {
		n, err := s.pty.Read(chunk)
		if n > 0 {
			data := append([]byte(nil), chunk[:n]...)
			s.mu.Lock()
			s.buf = append(s.buf, data...)
			if len(s.buf) > scrollbackBytes {
				s.buf = append([]byte(nil), s.buf[len(s.buf)-scrollbackBytes:]...)
			}
			s.lastWrite = time.Now()
			for ch := range s.viewers {
				select {
				case ch <- data:
				default:
					// A viewer that cannot keep up is dropped rather than
					// allowed to stall the shell for everyone else. It will
					// reattach and replay the scrollback.
					close(ch)
					delete(s.viewers, ch)
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	code := s.pty.Wait()
	s.mu.Lock()
	s.exited = true
	s.exitCode = code
	for ch := range s.viewers {
		close(ch)
		delete(s.viewers, ch)
	}
	s.mu.Unlock()
	_ = s.pty.Close()
	close(s.done)
}

/**
 * Attach returns the scrollback so far and a channel of everything after it.
 *
 * Taken under one lock, so no output falls between the replay and the live
 * stream. The channel is closed when the shell exits or the viewer falls too
 * far behind; call the returned function to detach.
 */
func (s *Session) Attach() ([]byte, <-chan []byte, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	replay := append([]byte(nil), s.buf...)
	ch := make(chan []byte, 256)
	if s.exited {
		close(ch)
		return replay, ch, func() {}
	}
	s.viewers[ch] = struct{}{}
	return replay, ch, func() {
		s.mu.Lock()
		if _, ok := s.viewers[ch]; ok {
			delete(s.viewers, ch)
			close(ch)
		}
		s.mu.Unlock()
	}
}

// Write sends keystrokes to the shell.
func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	exited := s.exited
	s.mu.Unlock()
	if exited {
		return ErrClosed
	}
	_, err := s.pty.Write(p)
	return err
}

// Resize tells the shell its new window size, so full-screen programs redraw.
func (s *Session) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return nil
	}
	return s.pty.Resize(cols, rows)
}

// Running reports whether the shell is still alive.
func (s *Session) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.exited
}

// ExitCode is the shell's exit status once it has exited: 0 for a clean
// exit, -1 when it was killed by a signal or has not exited.
func (s *Session) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.exited {
		return -1
	}
	return s.exitCode
}

// Busy reports recent output, the closest a shell has to "working".
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.exited && time.Since(s.lastWrite) < 2*time.Second
}

// Done is closed when the shell exits.
func (s *Session) Done() <-chan struct{} { return s.done }

// Close ends the shell: hang up the whole session, then kill if it lingers.
//
// The shell is a session leader (pty.Start sets Setsid), so its pid is also its
// process group. Signalling the group reaches whatever it is running too, a
// build or a `tail -f`, which closing the PTY alone left waiting two seconds
// for the kill and made "Close terminal" feel stuck.
func (s *Session) Close() {
	s.pty.Hangup()
	select {
	case <-s.done:
		return
	case <-time.After(1 * time.Second):
	}
	s.pty.Kill()
	<-s.done
}

// Idle reports how long the shell has been without output and without a
// viewer (zero while someone is watching it).
func (s *Session) Idle(now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.viewers) > 0 {
		return 0
	}
	last := s.lastWrite
	if last.IsZero() {
		last = s.CreatedAt
	}
	return now.Sub(last)
}

var errConPTYMissing = errors.New("this version of Windows has no pseudo-console (needs Windows 10 version 1809 or later)")
