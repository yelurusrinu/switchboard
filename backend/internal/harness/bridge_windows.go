//go:build windows

package harness

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Microsoft/go-winio"
)

const standaloneBridge = "jcode-harness-api-bridge.exe"

/**
 * bridgeCommand starts the bridge the way jcode's own SDK does on Windows.
 *
 * The jcode CLI has no `api-bridge` command there (it is compiled for Unix
 * only, so `jcode api-bridge` exits with status 2 on an unknown subcommand).
 * The bridge is a separate program, jcode-harness-api-bridge.exe, taking the
 * API socket and the daemon socket as arguments, and it translates onto a
 * running jcode daemon but does not start one. So the daemon is started first.
 */
func (s *Supervisor) bridgeCommand(ctx context.Context, bin string) (*exec.Cmd, error) {
	legacy := filepath.Join(filepath.Dir(s.socketPath), "jcode.sock")
	if !pipeAccepts(TransportEndpoint(legacy)) {
		s.log.Info("starting the jcode daemon", "binary", bin)
		daemon := exec.Command(bin, "serve")
		daemon.Env = withHome(os.Environ(), os.Getenv("USERPROFILE"))
		setProcessGroup(daemon)
		if err := daemon.Start(); err != nil {
			return nil, fmt.Errorf("start jcode serve: %w", err)
		}
		go func() { _ = daemon.Wait() }()
		deadline := time.Now().Add(30 * time.Second)
		for !pipeAccepts(TransportEndpoint(legacy)) {
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("the jcode daemon did not come up on %s within 30s", legacy)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
	exe, err := standaloneBridgePath(bin)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, s.socketPath, legacy)
	cmd.Env = withHome(os.Environ(), os.Getenv("USERPROFILE"))
	return cmd, nil
}

// standaloneBridgePath finds jcode-harness-api-bridge.exe: shipped beside this
// server in the app, or beside jcode, or on PATH.
func standaloneBridgePath(jcode string) (string, error) {
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	dirs = append(dirs, filepath.Dir(jcode))
	for _, d := range dirs {
		if p := filepath.Join(d, standaloneBridge); fileExists(p) {
			return p, nil
		}
	}
	if p, err := exec.LookPath(standaloneBridge); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s was not found: Windows jcode serves the harness API through it", standaloneBridge)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func pipeAccepts(endpoint string) bool {
	timeout := 500 * time.Millisecond
	c, err := winio.DialPipe(endpoint, &timeout)
	if err != nil {
		return false
	}
	_ = net.Conn(c).Close()
	return true
}
