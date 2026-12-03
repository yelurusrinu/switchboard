package api

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/winpath"
)

/*
 * Installing a runtime from the Manager.
 *
 * The setup screen used to print a command and ask you to run it in a terminal
 * on the machine the Manager is running on. That is fine on a laptop, where
 * you are already at that terminal. On a server it is a detour through SSH for
 * something the Manager could do itself, and it is the reason a fresh instance
 * shows a setup screen nobody can complete from the browser.
 *
 * This runs the installer instead. Doing that safely rests on four rules, and
 * they are worth stating because each is load bearing:
 *
 *  1. The command is chosen from a fixed table, never taken from the request.
 *     The client sends a runtime name; anything not in the table is refused.
 *     No part of the request reaches a shell.
 *
 *  2. MANAGE_SERVER only, which is admin. The same permission already guards
 *     provider credentials and the harness connection.
 *
 *  3. One at a time, and never twice at once. Two concurrent installs of the
 *     same runtime would race over the same files.
 *
 *  4. Bounded. A hung installer must not hold a goroutine and a lock forever.
 *
 * What this deliberately does not do is offer a general "run this command"
 * endpoint. The Manager already runs agents that execute arbitrary commands,
 * but those are a session the user drove; an HTTP endpoint that shells out to
 * its own request body is a different thing entirely, and on a cloud instance
 * it is the instance role that pays for it.
 */

// installTimeout bounds one install. Generous because these download compilers
// and toolchains over links of unknown quality, but finite: without it a
// wedged installer holds the lock and every later attempt reports "already
// running" forever.
const installTimeout = 10 * time.Minute

/*
 * installer is how one runtime is put on this machine.
 *
 * `args` is an exact argv, not a string to be parsed, so nothing is quoted or
 * word-split on the way to exec.
 *
 * Every runtime now installs through its vendor's own shell script, so each
 * entry is a `bash -c` with that script spelled out in full rather than
 * abbreviated or built at runtime. Piping a downloaded script into a shell
 * deserves to be read before it is approved, and `describe` shows the person
 * approving it exactly the line that will run.
 */
type installer struct {
	// Human name for messages.
	label string
	// argv. Index 0 is the program.
	args []string
	// The binary that should exist afterwards, checked so success is observed
	// rather than inferred from an exit code.
	binary string
	// Shown before the install starts, so the person approving it can see what
	// they are approving.
	describe string
	// Extra environment for the installer, as KEY=value.
	env []string
}

func init() {
	if runtime.GOOS != "windows" {
		return
	}
	// Windows has no bash and no curl-pipe. Nothing here suggests curl: each runtime is installed by its vendor's own
	// PowerShell script (Claude Code, Codex) or by the app's own checksum-verified download (jcode, see
	// installManagedJcode, which puts it in a folder the app owns rather than relying on PATH).
	ps := func(script string) []string {
		return []string{"powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			"[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12; " + script}
	}
	installers["jcode"] = installer{
		label:    "jcode",
		args:     ps("irm https://jcode.sh/install.ps1 | iex"),
		binary:   "jcode",
		describe: "Download jcode (checksum verified) into " + jcodeinstall.Dir(),
	}
	installers["claude-code"] = installer{
		label:    "Claude Code",
		args:     ps("irm https://claude.ai/install.ps1 | iex"),
		binary:   "claude",
		describe: "irm https://claude.ai/install.ps1 | iex",
	}
	// CODEX_NON_INTERACTIVE stops the script asking, through Read-Host, whether to add Codex to PATH: nobody can answer
	// a prompt that has no console.
	installers["codex"] = installer{
		label:    "Codex",
		args:     ps("irm https://chatgpt.com/codex/install.ps1 | iex"),
		binary:   "codex",
		describe: "irm https://chatgpt.com/codex/install.ps1 | iex",
		env:      []string{"CODEX_NON_INTERACTIVE=1"},
	}
}

// InstallCommands is what each runtime's install button will run on this machine, for the setup screen to show. The
// screen asks the server rather than guessing from the browser, because the machine that installs is the server's.
func InstallCommands() map[string]string {
	out := make(map[string]string, len(installers))
	for name, spec := range installers {
		out[name] = spec.describe
	}
	return out
}

var installers = map[string]installer{
	"jcode": {
		label:    "jcode",
		args:     []string{"bash", "-c", "curl -fsSL https://jcode.sh/install | bash"},
		binary:   "jcode",
		describe: "curl -fsSL https://jcode.sh/install | bash",
	},
	// Codex and Claude Code both publish their own install scripts, and
	// those are used here in preference to the npm packages.
	//
	// The npm route needs a global prefix the user can write to, and
	// "permission denied on /usr/local/lib/node_modules" was one of the two
	// failures this handler's output exists to explain. The vendors' scripts
	// install to a user-owned location and need no npm at all, so the
	// machine needs one less thing set up correctly before an install can
	// work.
	"codex": {
		label:    "Codex",
		args:     []string{"bash", "-c", "curl -fsSL https://chatgpt.com/codex/install.sh | sh"},
		binary:   "codex",
		describe: "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
	},
	"claude-code": {
		label:    "Claude Code",
		args:     []string{"bash", "-c", "curl -fsSL https://claude.ai/install.sh | bash"},
		binary:   "claude",
		describe: "curl -fsSL https://claude.ai/install.sh | bash",
	},
}

// installLocks serialises installs per runtime. A plain map guarded by a mutex
// rather than sync.Map: the set of keys is fixed and tiny, and the clarity of
// one lock is worth more than the contention it never sees.
var (
	installMu      sync.Mutex
	installRunning = map[string]bool{}
)

func claimInstall(runtime string) bool {
	installMu.Lock()
	defer installMu.Unlock()
	if installRunning[runtime] {
		return false
	}
	installRunning[runtime] = true
	return true
}

func releaseInstall(runtime string) {
	installMu.Lock()
	delete(installRunning, runtime)
	installMu.Unlock()
}

/*
 * handleInstallRuntime installs one runtime and reports what happened.
 *
 * Synchronous, and the response carries the installer's output. An install
 * that fails is far more useful with the output than with a status code: the
 * common failures are "npm not found" and a permission error on the global
 * prefix, and both are obvious from the log and invisible from anything else.
 */
func (s *Server) handleInstallRuntime(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("runtime")
	spec, ok := installers[name]
	if !ok {
		// Naming the acceptable values rather than only rejecting: a typo here
		// is the likeliest cause and the fix is then obvious.
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"Unknown runtime. Expected one of: claude-code, codex, jcode.", nil)
		return
	}

	// On Windows an installer edits the saved user PATH, which this running process never sees. Re-read it, so a
	// runtime installed by hand since the Manager started is found too (a no-op everywhere else).
	winpath.Refresh()

	// Already there is a success, not an error: the button may have been
	// pressed twice, or the runtime installed by hand in between.
	if path, err := exec.LookPath(spec.binary); err == nil {
		// Present on disk but the Manager started before it could see it (a different PATH, or installed by hand):
		// connect now, or the status keeps saying "not installed" and the first screen never moves on.
		if name == "jcode" && s.Sessions != nil {
			if err := s.Sessions.Reconnect(r.Context()); err != nil {
				s.Log.Warn("jcode is present but did not connect", "error", err)
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"runtime": name, "installed": true, "alreadyPresent": true, "path": path,
		})
		return
	}

	// Windows: jcode goes into the app's own folder, downloaded and checksum-verified here, rather than through
	// jcode.sh's PowerShell installer (which edits a PATH this process never sees).
	if name == "jcode" && runtime.GOOS == "windows" {
		s.installManagedJcode(w, r, spec)
		return
	}

	if _, err := exec.LookPath(spec.args[0]); err != nil {
		// The prerequisite, not the runtime. "npm: no such file" from a failed
		// install reads as though the install is broken.
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
			fmt.Sprintf("%s is needed to install %s, and is not on this machine's PATH.", spec.args[0], spec.label), err)
		return
	}

	if !claimInstall(name) {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			fmt.Sprintf("An install of %s is already running.", spec.label), nil)
		return
	}
	defer releaseInstall(name)

	ctx, cancel := context.WithTimeout(r.Context(), installTimeout)
	defer cancel()

	s.Log.Info("installing runtime", "runtime", name, "command", spec.describe)
	cmd := exec.CommandContext(ctx, spec.args[0], spec.args[1:]...)
	if len(spec.env) > 0 {
		cmd.Env = append(os.Environ(), spec.env...)
	}
	output, runErr := cmd.CombinedOutput()
	// The installer has just changed the saved PATH (Windows); pick that up before looking for the binary.
	winpath.Refresh()

	// Truncated from the front: an installer's last lines carry the error, and
	// npm in particular prints a great deal before it.
	log := tailLines(string(output), 40)

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		s.Log.Warn("runtime install timed out", "runtime", name)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"runtime": name, "installed": false,
			"error": fmt.Sprintf("The install did not finish within %s.", installTimeout),
			"log":   log,
		})
		return
	}

	// Exit code is not the test: an installer can exit 0 having placed nothing
	// on PATH, and the question the caller actually has is whether the binary
	// is there now.
	path, lookErr := exec.LookPath(spec.binary)
	installed := lookErr == nil

	body := map[string]any{"runtime": name, "installed": installed, "log": log}
	if installed {
		body["path"] = path
		s.Log.Info("runtime installed", "runtime", name, "path", path)
		// The Manager connected to jcode (or failed to) when it started, so without this the status keeps saying "not
		// installed" and the first screen waits forever for a change that already happened.
		if name == "jcode" && s.Sessions != nil {
			if err := s.Sessions.Reconnect(ctx); err != nil {
				s.Log.Warn("jcode installed but did not connect", "error", err)
			}
		}
	} else {
		reason := fmt.Sprintf("%s did not end up on the PATH.", spec.label)
		if runErr != nil {
			reason = fmt.Sprintf("The install failed: %v", runErr)
		}
		body["error"] = reason
		s.Log.Warn("runtime install did not take", "runtime", name, "error", runErr)
	}
	s.writeJSON(w, http.StatusOK, body)
}

// tailLines keeps the last n lines. Installer output is long and the end is
// the part that says what went wrong.
func tailLines(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return ""
	}
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	// Installer output can carry a very long single line, and the default
	// 64KiB scanner limit turns that into a silent truncation of everything.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

// installManagedJcode is the Windows jcode install: download into the app's own folder (internal/jcodeinstall).
func (s *Server) installManagedJcode(w http.ResponseWriter, r *http.Request, spec installer) {
	if !claimInstall("jcode") {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			fmt.Sprintf("An install of %s is already running.", spec.label), nil)
		return
	}
	defer releaseInstall("jcode")
	ctx, cancel := context.WithTimeout(r.Context(), installTimeout)
	defer cancel()
	var steps []string
	path, err := jcodeinstall.Install(ctx, func(m string) { steps = append(steps, m) })
	winpath.Refresh()
	body := map[string]any{"runtime": "jcode", "installed": err == nil, "log": strings.Join(steps, "\n")}
	if err != nil {
		body["error"] = "The install failed: " + err.Error()
		s.Log.Warn("jcode download failed", "error", err)
	} else {
		body["path"] = path
		s.Log.Info("jcode downloaded", "path", path)
		if s.Sessions != nil {
			if rerr := s.Sessions.Reconnect(ctx); rerr != nil {
				s.Log.Warn("jcode downloaded but did not connect", "error", rerr)
			}
		}
	}
	s.writeJSON(w, http.StatusOK, body)
}
