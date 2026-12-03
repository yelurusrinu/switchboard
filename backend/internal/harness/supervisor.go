package harness

import (
	"context"
	"errors"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

// Supervisor ensures a harness API bridge is reachable, starting one if it is
// not.
//
// Ownership matters: a bridge the Manager started is stopped on shutdown, and a
// bridge that was already running is left alone. Closing the Manager must never
// stop the user's jcode.
type Supervisor struct {
	socketPath string
	binary     string
	log        *slog.Logger
	// sandboxTree is the directory the bridge is confined to. Empty means no
	// sandbox, which is the right default for a laptop where the Manager and
	// the person are the same user.
	sandboxTree string

	// reclaimOnce runs the orphan check on the first Ensure only.
	reclaimOnce sync.Once

	mu      sync.Mutex
	cmd     *exec.Cmd
	owned   bool
	started time.Time
	// exited is closed by the single reaper goroutine when the bridge process
	// ends. Shutdown waits on this rather than calling Wait itself: two waiters
	// on one process is a race, and the second returns immediately, which made
	// Shutdown report success while the bridge was still running and skip its
	// kill escalation entirely.
	exited chan struct{}
}

// SupervisorOptions configures bridge discovery and launch.
type SupervisorOptions struct {
	// SocketPath defaults to APISocketPath().
	SocketPath string
	// SandboxTree confines the bridge to this directory. Empty leaves it
	// unconfined.
	SandboxTree string
	// Binary is the jcode executable. Defaults to "jcode" on PATH.
	Binary string
	Logger *slog.Logger
}

// NewSupervisor builds a supervisor. It does not touch the socket yet.
func NewSupervisor(opts SupervisorOptions) *Supervisor {
	if opts.SocketPath == "" {
		opts.SocketPath = APISocketPath()
	}
	if opts.Binary == "" {
		opts.Binary = "jcode"
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Supervisor{
		socketPath:  opts.SocketPath,
		binary:      opts.Binary,
		log:         opts.Logger,
		sandboxTree: opts.SandboxTree,
	}
}

// SocketPath is the socket this supervisor manages.
func (s *Supervisor) SocketPath() string { return s.socketPath }

// Owned reports whether this process started the running bridge.
func (s *Supervisor) Owned() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owned
}

// ErrJcodeNotInstalled means the jcode binary could not be found on PATH.
var ErrJcodeNotInstalled = errors.New("jcode is not installed or not on PATH")

// BinaryPath resolves the jcode executable.
func (s *Supervisor) BinaryPath() (string, error) {
	path, err := exec.LookPath(jcodeinstall.Resolve(s.binary))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrJcodeNotInstalled, err)
	}
	return path, nil
}

// Version returns jcode's version via the documented wrapper command. Wrapper
// flags keep it non-interactive and prevent a self-update side effect.
func (s *Supervisor) Version(ctx context.Context) (string, error) {
	bin, err := s.BinaryPath()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, "version", "--quiet", "--no-update", "--no-selfdev")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("jcode version: %w", err)
	}
	return parseVersion(string(out)), nil
}

// parseVersion reads the version out of `jcode version --quiet`.
//
// The command prints a tab-separated table now, not a bare string: eleven rows
// of version, semver, git_hash, build_time and so on. Storing all of it as "the
// version" put a multi-line blob into /api/v1/jcode/status and the diagnostics
// panel, so the `version` row is taken when the output looks like that table.
//
// Anything that is not that shape is returned whole, because a single-line
// answer from an older or newer jcode is already the value we want.
func parseVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, "\t")
		if ok && trimSpace(key) == "version" {
			return trimSpace(value)
		}
	}
	return trimSpace(out)
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// Ensure returns once the bridge is accepting connections, starting one if
// needed. It is safe to call repeatedly.
func (s *Supervisor) Ensure(ctx context.Context) error {
	// A bridge an earlier run started and never stopped is replaced, not
	// adopted (P2): once, before anything decides the socket is someone else's.
	s.reclaimOnce.Do(func() {
		if s.reclaimOrphan() {
			// Its socket file is left behind; the stale-socket clean-up below
			// removes it once nothing answers on it.
			_ = s.waitUnreachable(ctx, 3*time.Second)
		}
	})
	if s.reachable(ctx) {
		s.log.Debug("harness bridge already reachable", "socket", s.socketPath)
		return nil
	}

	s.mu.Lock()
	if s.cmd != nil && s.cmd.Process != nil && s.cmd.ProcessState == nil {
		// We started one and it is still alive; it just is not up yet.
		s.mu.Unlock()
		return s.waitReachable(ctx, 30*time.Second)
	}
	s.mu.Unlock()

	bin, err := s.BinaryPath()
	if err != nil {
		return err
	}

	// A stale socket file left by a crashed bridge would make bind fail, but
	// removing a socket that a live bridge owns would break it. reachable()
	// already proved nothing is listening, so a leftover file is safe to clear.
	if st, statErr := os.Stat(s.socketPath); statErr == nil && st.Mode()&os.ModeSocket != 0 {
		if rmErr := os.Remove(s.socketPath); rmErr != nil {
			s.log.Warn("could not remove stale harness socket", "socket", s.socketPath, "error", rmErr)
		} else {
			s.log.Info("removed stale harness socket", "socket", s.socketPath)
		}
	}

	if err := os.MkdirAll(filepath.Dir(s.socketPath), 0o700); err != nil {
		return fmt.Errorf("create runtime dir: %w", err)
	}

	// Detached from this process's stdio: the bridge is a long-lived daemon and
	// must not inherit or block on the Manager's streams.
	cmd, err := s.bridgeCommand(ctx, bin)
	if err != nil {
		return err
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	// What the bridge says if it dies, kept beside its socket. Without it a bridge that exits at once (a wrong
	// argument, an older jcode, a refused socket) leaves only "exit status 2" and a 30 second wait.
	bridgeLog := s.socketPath + ".log"
	if f, err := os.Create(bridgeLog); err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer f.Close()
	}
	/**
	 * Confined to the workspaces tree, when one is configured.
	 *
	 * This daemon serves every session, so it cannot be confined to one
	 * workspace; binding the parent is what is honestly available. It removes
	 * the service user's home — SSH keys, customer files — from every agent
	 * that runs through it, and leaves every workspace reachable, which is
	 * what the bridge is for. Per-account confinement needs a bridge per
	 * account; see ADR 011 phase 2 and ADR 012.
	 *
	 * The socket directory is bound through explicitly: it lives under /tmp,
	 * which is private in the sandbox, so without it the socket would be
	 * created inside the namespace and the Manager could never dial it.
	 */
	if s.sandboxTree != "" {
		cmd = sandbox.WrapShared(cmd, s.sandboxTree, filepath.Dir(s.socketPath))
	}
	// Its own process group, so stopping it (now, or as an orphan on a later
	// launch) reaches a sandbox wrapper's child too, not just the wrapper.
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start jcode api-bridge: %w", err)
	}

	s.mu.Lock()
	s.cmd = cmd
	s.owned = true
	s.started = time.Now()
	exited := make(chan struct{})
	s.exited = exited
	s.mu.Unlock()
	s.log.Info("started jcode api-bridge", "socket", s.socketPath, "pid", cmd.Process.Pid)
	s.recordBridge(cmd.Process.Pid)

	// One reaper, so the bridge cannot become a zombie and Shutdown has a single
	// authoritative signal to wait on.
	go func() {
		err := cmd.Wait()
		close(exited)
		s.mu.Lock()
		owned := s.owned
		s.mu.Unlock()
		if owned {
			s.log.Warn("jcode api-bridge exited", "error", err, "output", tailOf(bridgeLog, 1500))
		}
	}()

	// A bridge that has already died will never answer: stop waiting at once instead of for the full budget.
	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	go func() {
		select {
		case <-exited:
			cancelWait()
		case <-waitCtx.Done():
		}
	}()
	if err := s.waitReachable(waitCtx, 30*time.Second); err != nil {
		select {
		case <-exited:
			return fmt.Errorf("jcode api-bridge exited at once: %s", tailOf(bridgeLog, 800))
		default:
		}
		return err
	}
	return nil
}

func (s *Supervisor) reachable(ctx context.Context) bool {
	dialCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c, err := Dial(dialCtx, DialOptions{SocketPath: s.socketPath, ClientName: "jcode-manager-probe", RequestTimeout: 2 * time.Second})
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// waitUnreachable waits for a stopped bridge's socket to stop answering.
func (s *Supervisor) waitUnreachable(ctx context.Context, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	for s.reachable(ctx) {
		if time.Now().After(deadline) {
			return fmt.Errorf("the old bridge still answers on %s", s.socketPath)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func (s *Supervisor) waitReachable(ctx context.Context, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	delay := 100 * time.Millisecond
	for {
		if s.reachable(ctx) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("jcode api-bridge did not accept connections on %s within %s", s.socketPath, budget)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		if delay < time.Second {
			delay *= 2
		}
	}
}

// Shutdown stops the bridge only if this process started it. It returns once the
// process has actually exited, escalating to a kill if a graceful stop is
// ignored, so a Manager restart cannot leak bridges.
func (s *Supervisor) Shutdown() {
	s.mu.Lock()
	cmd, owned, exited := s.cmd, s.owned, s.exited
	s.cmd, s.owned, s.exited = nil, false, nil
	s.mu.Unlock()

	if !owned || cmd == nil || cmd.Process == nil {
		s.log.Debug("leaving pre-existing jcode api-bridge running")
		return
	}

	pid := cmd.Process.Pid
	s.log.Info("stopping jcode api-bridge we started", "pid", pid)
	// Stopped deliberately, so there is nothing for the next launch to reclaim.
	defer s.forgetBridge()

	// SIGTERM, not SIGINT: the released bridge ignores an interrupt (observed
	// live, where every shutdown then waited out the full grace period before
	// escalating), and SIGTERM is the conventional request to stop.
	signalGroup(pid, false)

	// A short grace period. This is a local daemon with no long flush to perform,
	// so a slow exit means it is not going to exit.
	select {
	case <-exited:
		s.log.Debug("jcode api-bridge stopped", "pid", pid)
		return
	case <-time.After(2 * time.Second):
	}

	// It ignored the request, so take it down and confirm.
	s.log.Warn("jcode api-bridge did not stop gracefully; killing", "pid", pid)
	signalGroup(pid, true)
	select {
	case <-exited:
		s.log.Debug("jcode api-bridge killed", "pid", pid)
	case <-time.After(5 * time.Second):
		// Reported rather than hidden: a surviving bridge is a leak the user can see.
		s.log.Error("jcode api-bridge could not be stopped", "pid", pid)
	}
}

// tailOf is the last max bytes of a small text file, trimmed, for a log line.
func tailOf(path string, max int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(raw) > max {
		raw = raw[len(raw)-max:]
	}
	return strings.TrimSpace(string(raw))
}
