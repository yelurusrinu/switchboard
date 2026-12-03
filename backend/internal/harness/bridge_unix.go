//go:build !windows

package harness

import (
	"context"
	"os/exec"
)

// bridgeCommand is how the bridge is started where the jcode CLI serves it itself.
func (s *Supervisor) bridgeCommand(_ context.Context, bin string) (*exec.Cmd, error) {
	return exec.Command(bin, "api-bridge", "--api-socket", s.socketPath), nil
}
