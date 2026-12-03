//go:build windows

package update

import (
	"os/exec"
	"syscall"
)

// startDetached runs a batch file with no window, in its own process group and not as part of this process's tree, so
// stopping the server (which the script does) does not stop the script.
func startDetached(script string) error {
	const (
		detached  = 0x00000008
		newGroup  = 0x00000200
		breakaway = 0x01000000
	)
	// Breaking away from a job the app was put in is refused when the job does not allow it, so try without when it fails.
	var err error
	for _, flags := range []uint32{detached | newGroup | breakaway, detached | newGroup} {
		cmd := exec.Command("cmd.exe", "/C", script)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
	}
	return err
}
