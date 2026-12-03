package update

import (
	"fmt"
	"strings"
)

// The names of the programs an update has to stop before the installer can replace them. Windows will not overwrite a
// program that is running, and the app, its server and the jcode bridge all live in the install folder.
const (
	windowsMainExe   = "equal-work-manager-app.exe"
	windowsServerExe = "equal-work-manager-server.exe"
	windowsBridgeExe = "jcode-harness-api-bridge.exe"
)

// windowsUpdateScript is the batch file that finishes an update after the app has handed over: wait a few seconds so the
// page can be told, stop the app and what it started, run the installer quietly (passive: a progress bar and nothing to
// click) in update mode (no uninstall first, your data stays) and start the app again (/R).
//
// It runs detached from the server, because the server is one of the things it stops. The installer path is quoted and
// must not contain a quote (it is a path this process made itself).
func windowsUpdateScript(setupPath string) (string, error) {
	if strings.ContainsAny(setupPath, "\"\r\n%") {
		return "", fmt.Errorf("unexpected characters in the installer path")
	}
	lines := []string{
		"@echo off",
		"ping -n 4 127.0.0.1 >nul",
		"taskkill /F /IM " + windowsMainExe + " >nul 2>&1",
		"taskkill /F /IM " + windowsServerExe + " >nul 2>&1",
		"taskkill /F /IM " + windowsBridgeExe + " >nul 2>&1",
		"ping -n 3 127.0.0.1 >nul",
		"\"" + setupPath + "\" /P /UPDATE /R",
		"",
	}
	return strings.Join(lines, "\r\n"), nil
}
