//go:build !windows

package api

import (
	"errors"
	"syscall"
)

// pidAlive asks the system whether a process exists.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
