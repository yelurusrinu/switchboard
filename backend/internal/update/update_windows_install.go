package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// installWindows downloads the installer, checks its signature against the built-in key, and hands over to a detached
// script that stops the app, runs the installer and starts the app again. It returns once the script is running: the
// app is about to close, so there is nothing more this process can wait for.
func (u *Updater) installWindows(ctx context.Context, p Platform, _ string) error {
	dir := filepath.Join(os.TempDir(), "dispatch-update")
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	setup := filepath.Join(dir, "Dispatch-Setup.exe")
	if err := u.download(ctx, p, setup); err != nil {
		return err
	}
	data, err := os.ReadFile(setup)
	if err != nil {
		return err
	}
	if err := Verify(data, p.Signature); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	body, err := windowsUpdateScript(setup)
	if err != nil {
		return err
	}
	script := filepath.Join(dir, "update.cmd")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		return err
	}
	if err := startDetached(script); err != nil {
		return fmt.Errorf("could not start the installer: %w", err)
	}
	u.mu.Lock()
	u.state.Available, u.found = false, nil
	u.state.Ready = true
	u.mu.Unlock()
	return nil
}
