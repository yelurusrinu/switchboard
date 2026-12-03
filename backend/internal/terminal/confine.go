package terminal

/**
 * Keeping a shell inside its owner's workspace.
 *
 * A terminal is the bluntest tool the Manager offers: whatever the person
 * types runs as the service account. Rooting where it *starts* (the API only
 * accepts a folder inside the caller's workspace) says nothing about where it
 * can go afterwards, since `cd ..` and `cat ~/.ssh/id_rsa` are one line each.
 * So, as with the agents (ADR 012), the kernel is what says no.
 *
 * Linux (the shared deployment): bubblewrap. The namespace holds the system
 * read-only, a private /tmp, and the owner's workspace read-write. Nothing
 * else of the host's home directories, and deliberately *less* than an agent
 * gets: no ~/.jcode, ~/.claude or ~/.codex, because those hold the service
 * account's provider credentials, and a human with a shell could simply copy
 * them out. An agent needs them to run; a person's shell does not.
 *
 * macOS (the desktop app): sandbox-exec with a profile that denies every home
 * directory and external volume except the workspace. Deprecated by Apple but
 * still shipped and enforced by the kernel; used because the alternative on a
 * Mac is no boundary at all.
 *
 * The environment is rebuilt rather than inherited on both, so a secret in the
 * Manager's own environment (a token, an API key) never reaches the shell.
 *
 * When neither mechanism works the caller decides: the multi-user server
 * refuses to start the terminal (see Policy), the single-user desktop app may
 * run it unconfined and says so on screen.
 */

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Binaries, as variables so tests can point them elsewhere.
var (
	BwrapBinary   = "bwrap"
	SandboxBinary = "/usr/bin/sandbox-exec"
)

// Confinement describes how, if at all, a shell will be confined here.
type Confinement struct {
	// Available is true when the kernel will enforce the workspace boundary.
	Available bool `json:"available"`
	// Mechanism names it: "bubblewrap", "sandbox-exec", or "" when none.
	Mechanism string `json:"mechanism,omitempty"`
	// Reason says why it is unavailable, for the UI and the log.
	Reason string `json:"reason,omitempty"`
}

var (
	probeOnce sync.Once
	probed    Confinement
)

/**
 * Probe reports whether shells can be confined on this machine.
 *
 * Runs a real confined command once and caches the answer: a helper that is
 * installed but refused by the kernel (user namespaces disabled, AppArmor)
 * must count as unavailable, and finding that out per terminal would mean a
 * shell that dies the moment it opens.
 */
func Probe() Confinement {
	probeOnce.Do(func() { probed = probe() })
	return probed
}

func probe() Confinement {
	switch runtime.GOOS {
	case "windows":
		return Confinement{Reason: "Windows has no per-folder sandbox for a shell"}
	case "linux":
		path, err := exec.LookPath(BwrapBinary)
		if err != nil {
			return Confinement{Reason: "bubblewrap is not installed"}
		}
		tmp, err := os.MkdirTemp("", "jcm-term-probe")
		if err != nil {
			return Confinement{Reason: err.Error()}
		}
		defer os.RemoveAll(tmp)
		args := bwrapArgs(tmp, tmp, []string{"/usr/bin/env", "true"})
		if out, err := exec.Command(path, args...).CombinedOutput(); err != nil {
			return Confinement{Reason: strings.TrimSpace(string(out) + " " + err.Error())}
		}
		return Confinement{Available: true, Mechanism: "bubblewrap"}
	case "darwin":
		if _, err := os.Stat(SandboxBinary); err != nil {
			return Confinement{Reason: "sandbox-exec is not available"}
		}
		tmp, err := os.MkdirTemp("", "jcm-term-probe")
		if err != nil {
			return Confinement{Reason: err.Error()}
		}
		defer os.RemoveAll(tmp)
		resolved, _ := filepath.EvalSymlinks(tmp)
		out, err := exec.Command(SandboxBinary, "-p", seatbeltProfile(resolved), "/usr/bin/true").CombinedOutput()
		if err != nil {
			return Confinement{Reason: strings.TrimSpace(string(out) + " " + err.Error())}
		}
		return Confinement{Available: true, Mechanism: "sandbox-exec"}
	}
	return Confinement{Reason: "no sandbox is supported on " + runtime.GOOS}
}

// shell picks the login shell to run inside the boundary.
func shell() string {
	if runtime.GOOS == "windows" {
		return windowsShell()
	}
	for _, candidate := range []string{"/bin/zsh", "/bin/bash", "/usr/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(candidate); err == nil {
			if runtime.GOOS == "linux" && candidate == "/bin/zsh" {
				// Prefer bash on the server: zsh is often absent from minimal
				// images, and a missing rc file there is noisier.
				continue
			}
			return candidate
		}
	}
	return "/bin/sh"
}

/**
 * environment is the whole environment the shell sees.
 *
 * Built, not inherited. HOME is the workspace so dotfiles, history and tool
 * caches land somewhere the person owns and can see, instead of failing to
 * write into a home directory that is not there.
 */
func environment(workspace, sh string) []string {
	if runtime.GOOS == "windows" {
		return windowsEnvironment(workspace, sh)
	}
	user := os.Getenv("USER")
	if user == "" {
		user = "workspace"
	}
	return []string{
		"HOME=" + workspace,
		"PWD=" + workspace,
		"SHELL=" + sh,
		"USER=" + user,
		"LOGNAME=" + user,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		// C.UTF-8 exists on every glibc and macOS system; en_US.UTF-8 is often
		// not generated on servers and bash warns on every start without it.
		"LANG=C.UTF-8",
		"LC_CTYPE=C.UTF-8",
		"PATH=/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin",
		"HISTFILE=" + filepath.Join(workspace, ".terminal_history"),
		// Tells scripts (and the prompt) that this is the Manager's terminal.
		"JCM_TERMINAL=1",
	}
}

/**
 * Command builds the process for a shell rooted at dir, confined to workspace.
 *
 * dir must already be inside workspace; the API checks that with the same
 * resolver it uses for every other path. confined=false means the returned
 * command has no kernel boundary, and the caller must decide whether that is
 * acceptable (see Policy).
 */
func Command(workspace, dir string) (cmd *exec.Cmd, confined bool, mechanism string, err error) {
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, false, "", fmt.Errorf("workspace: %w", err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, false, "", fmt.Errorf("folder: %w", err)
	}
	if !within(workspace, dir) {
		return nil, false, "", fmt.Errorf("%s is outside the workspace", dir)
	}

	sh := shell()
	env := environment(workspace, sh)
	c := Probe()

	switch {
	case c.Available && c.Mechanism == "bubblewrap":
		path, _ := exec.LookPath(BwrapBinary)
		cmd = exec.Command(path, bwrapArgs(workspace, dir, []string{sh, "-l"})...)
		confined, mechanism = true, c.Mechanism
	case c.Available && c.Mechanism == "sandbox-exec":
		cmd = exec.Command(SandboxBinary, "-p", seatbeltProfile(workspace), sh, "-l")
		confined, mechanism = true, c.Mechanism
	default:
		cmd = exec.Command(sh, shellArgs()...)
	}
	cmd.Dir = dir
	cmd.Env = env
	return cmd, confined, mechanism, nil
}

// within reports whether path is root or below it. Both must be resolved.
func within(root, path string) bool {
	if path == root {
		return true
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

/**
 * bwrapArgs builds the namespace for a shell.
 *
 * An allow-list, like the agents' sandbox, and narrower than it. Anything not
 * named does not exist inside: every home directory, /srv, /var, /opt, other
 * accounts' workspaces, the Manager's database.
 */
func bwrapArgs(workspace, dir string, argv []string) []string {
	args := []string{
		"--ro-bind", "/usr", "/usr",
		"--ro-bind-try", "/bin", "/bin",
		"--ro-bind-try", "/sbin", "/sbin",
		"--ro-bind-try", "/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/etc", "/etc",
		"--ro-bind-try", "/run/systemd/resolve", "/run/systemd/resolve",
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		// Every home directory replaced with an empty one, so /home and /root
		// list nothing. The workspace is bound back on top below, which is
		// what makes it reachable even when it lives under a home directory.
		"--tmpfs", "/home",
		"--tmpfs", "/root",
		"--bind", workspace, workspace,
		"--chdir", dir,
		"--setenv", "HOME", workspace,
		// Own PID namespace: the shell cannot see or signal the Manager,
		// the agents, or anyone else's terminal.
		"--unshare-pid",
		"--unshare-ipc",
		"--unshare-uts",
		"--hostname", "workspace",
		"--die-with-parent",
		"--",
	}
	return append(args, argv...)
}

/**
 * seatbeltProfile is the macOS sandbox for a shell.
 *
 * Seatbelt applies the last matching rule, so this allows by default, denies
 * every user's home and every mounted volume, then re-allows the workspace.
 * The system (/usr, /bin, /System, /Library, /opt/homebrew) stays readable so
 * ordinary tools work; nothing under /Users is, except the workspace.
 *
 * Quoted with %q-style escaping because the path is interpolated into a
 * profile language: a workspace name containing a quote must not end the
 * string and start a rule.
 */
func seatbeltProfile(workspace string) string {
	q := func(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }
	return fmt.Sprintf(`(version 1)
(allow default)
(deny file-read* file-write* (subpath "/Users") (subpath "/Volumes") (subpath "/private/var/root"))
(allow file-read-metadata (literal "/Users"))
(allow file-read* file-write* (subpath "%s"))
`, q(workspace))
}
