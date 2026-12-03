//go:build windows

package terminal

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/UserExistsError/conpty"
)

type winPTY struct {
	cpty *conpty.ConPty
}

// startPTY runs cmd on a ConPTY (Windows 10 1809 and later).
func startPTY(cmd *exec.Cmd, cols, rows uint16) (ptyHandle, error) {
	if !conpty.IsConPtyAvailable() {
		return nil, errConPTYMissing
	}
	opts := []conpty.ConPtyOption{conpty.ConPtyDimensions(int(cols), int(rows))}
	if cmd.Dir != "" {
		opts = append(opts, conpty.ConPtyWorkDir(cmd.Dir))
	}
	if len(cmd.Env) > 0 {
		opts = append(opts, conpty.ConPtyEnv(cmd.Env))
	}
	c, err := conpty.Start(commandLine(cmd.Args), opts...)
	if err != nil {
		return nil, err
	}
	return &winPTY{cpty: c}, nil
}

// commandLine joins argv the way CreateProcess expects.
func commandLine(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = syscall.EscapeArg(a)
	}
	return strings.Join(parts, " ")
}

func (p *winPTY) Read(b []byte) (int, error)  { return p.cpty.Read(b) }
func (p *winPTY) Write(b []byte) (int, error) { return p.cpty.Write(b) }
func (p *winPTY) Close() error                { return p.cpty.Close() }

func (p *winPTY) Resize(cols, rows uint16) error {
	return p.cpty.Resize(int(cols), int(rows))
}

func (p *winPTY) Wait() int {
	code, err := p.cpty.Wait(context.Background())
	if err != nil {
		return -1
	}
	return int(code)
}

// Hangup ends the shell and anything it started. taskkill /T walks the tree.
func (p *winPTY) Hangup() { p.Kill() }

func (p *winPTY) Kill() {
	kill := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.cpty.Pid()))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = kill.Run()
}
