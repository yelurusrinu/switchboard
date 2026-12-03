package sandbox

/**
 * Confining an agent to the directory it was started in.
 *
 * The Manager roots where a session may *start*: browse, clone and create all
 * refuse a path outside the caller's workspace. That says nothing about what
 * the agent does once it is running, because the agent is a process with the
 * service user's permissions, and those permissions cover the whole home
 * directory.
 *
 * Demonstrated on the deployed server rather than argued: inside a session
 * rooted at a workspace, an agent asked to run `ls /home/ubuntu` listed
 * everything — two SSH private keys and a 35,507-line customer CSV among it.
 * Asked for the first bytes of a private key it declined, which is the model
 * behaving well and is exactly the problem: the boundary was the model's
 * judgement.
 *
 * So the kernel says no instead. Each turn runs inside a mount namespace where
 * the workspace is bound read-write, the runtime's own files read-only, and
 * the rest of the home directory simply is not there. Not "permission denied",
 * which tells an agent where to keep trying, but "no such file".
 *
 * What this does not do, stated because a half-described boundary is worse
 * than none: the provider credentials in ~/.jcode stay reachable, since the
 * runtime reads them to authenticate and masking them stops it working. Those
 * tokens already belong to the account the Manager runs as. The SSH keys and
 * the customer data do not, and those are now out of reach. See ADR 012.
 */

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Binary is the sandbox helper. A variable so a test can point it elsewhere.
var Binary = "bwrap"

/**
 * Available reports whether this machine can sandbox at all.
 *
 * Cached: it is asked once per turn and the answer cannot change while the
 * process runs, short of someone uninstalling bubblewrap underneath it.
 */
var (
	availableOnce sync.Once
	available     bool
	unavailable   string
)

func Available() (bool, string) {
	availableOnce.Do(func() {
		path, err := exec.LookPath(Binary)
		if err != nil {
			unavailable = Binary + " is not installed"
			return
		}
		/**
		 * Present is not the same as working.
		 *
		 * Unprivileged user namespaces can be disabled by sysctl, and on such a
		 * host bwrap exists and fails at run time. Finding that out per turn,
		 * as a failed session, is worse than finding it out once at startup, so
		 * the check actually runs something.
		 */
		probeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		/**
		 * The probe runs a real binary by absolute path.
		 *
		 * It was `true`, resolved from PATH, which does not exist inside a
		 * namespace holding only /usr: the probe then reported "execvp true:
		 * No such file or directory" and the Manager announced that agents
		 * were unsandboxed on a host where sandboxing worked perfectly well.
		 * A check that fails for its own reasons is worse than no check.
		 */
		probe := exec.CommandContext(probeCtx, path,
			"--ro-bind", "/usr", "/usr",
			"--ro-bind-try", "/bin", "/bin",
			"--ro-bind-try", "/lib", "/lib",
			"--ro-bind-try", "/lib64", "/lib64",
			"--dev", "/dev",
			"/usr/bin/env", "true")
		if out, err := probe.CombinedOutput(); err != nil {
			unavailable = strings.TrimSpace(string(out))
			if unavailable == "" {
				unavailable = err.Error()
			}
			return
		}
		available = true
	})
	return available, unavailable
}

/**
 * Enabled reports whether sandboxing should be applied.
 *
 * On by default where it works. JCM_SANDBOX=off turns it off, for a laptop
 * where the Manager and the person are the same user and the isolation buys
 * nothing but confusion when a sibling checkout goes missing.
 */
func Enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("JCM_SANDBOX"))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

/**
 * Wrap rewrites a command so it runs confined to workingDir.
 *
 * Returns the command unchanged when sandboxing is off or unsupported, so a
 * caller cannot accidentally make the agent unrunnable by enabling this on a
 * host that cannot do it. Whether that is acceptable is the caller's decision,
 * not this package's: Supported() is how it asks.
 */
func Wrap(ctx context.Context, cmd *exec.Cmd, workingDir string) *exec.Cmd {
	if !Enabled() {
		return cmd
	}
	if ok, _ := Available(); !ok {
		return cmd
	}
	dir := strings.TrimSpace(workingDir)
	if dir == "" {
		// No directory to confine to. Wrapping with an empty bind would
		// produce a sandbox with no workspace in it, which fails confusingly.
		return cmd
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return cmd
	}

	path, err := exec.LookPath(Binary)
	if err != nil {
		return cmd
	}

	args := bwrapArgs(resolved, cmd.Path, cmd.Args)
	wrapped := exec.CommandContext(ctx, path, args...)
	// Everything the caller set up stays: the pipes are attached after this
	// returns, and Dir/Env belong to the outer process.
	wrapped.Dir = cmd.Dir
	wrapped.Env = cmd.Env
	wrapped.Stdin = cmd.Stdin
	wrapped.Stdout = cmd.Stdout
	wrapped.Stderr = cmd.Stderr
	return wrapped
}

/**
 * WrapShared confines a long-lived process to a whole tree rather than one
 * workspace.
 *
 * The jcode bridge is one daemon serving every session, so it cannot be
 * confined to a single workspace the way a per-turn CLI can. Binding the
 * workspaces parent is what is honestly available: the bridge can still reach
 * any workspace, which is what it is for, and the service user's home — the
 * SSH keys, the customer spreadsheets — is gone.
 *
 * A per-account bridge is what makes this per-account, and it belongs with the
 * unix user per account in ADR 011 phase 2. Named here so the partial answer
 * is not mistaken for the whole one.
 */
func WrapShared(cmd *exec.Cmd, tree string, alsoBind ...string) *exec.Cmd {
	if !Enabled() {
		return cmd
	}
	if ok, _ := Available(); !ok {
		return cmd
	}
	dir := strings.TrimSpace(tree)
	if dir == "" {
		return cmd
	}
	// Created first: binding a directory that does not exist fails the whole
	// sandbox, and on a fresh install nobody has a workspace yet.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return cmd
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return cmd
	}
	path, err := exec.LookPath(Binary)
	if err != nil {
		return cmd
	}

	args := bwrapArgs(resolved, cmd.Path, cmd.Args, alsoBind...)
	/**
	 * No --die-with-parent and no --chdir into the tree.
	 *
	 * This process outlives the call that started it, and the Manager
	 * deliberately leaves a pre-existing bridge running on shutdown. Inheriting
	 * "die when my parent dies" would change that contract.
	 */
	filtered := args[:0]
	for _, a := range args {
		if a == "--die-with-parent" {
			continue
		}
		filtered = append(filtered, a)
	}

	wrapped := exec.Command(path, filtered...)
	wrapped.Dir = cmd.Dir
	wrapped.Env = cmd.Env
	wrapped.Stdin = cmd.Stdin
	wrapped.Stdout = cmd.Stdout
	wrapped.Stderr = cmd.Stderr
	return wrapped
}

/**
 * bwrapArgs builds the namespace.
 *
 * An allow-list. Everything the runtime needs is named; anything not named is
 * absent. The opposite shape — bind the whole filesystem and then hide a list
 * of secrets — fails the moment somebody puts a secret somewhere new.
 */
func bwrapArgs(workspace, binary string, argv []string, alsoBind ...string) []string {
	home, _ := os.UserHomeDir()

	args := []string{
		// The system, read-only. /usr covers most of it; the others are
		// symlinks into /usr on a merged-usr system but are bound explicitly
		// because not every host is merged.
		"--ro-bind", "/usr", "/usr",
		"--ro-bind-try", "/bin", "/bin",
		"--ro-bind-try", "/sbin", "/sbin",
		"--ro-bind-try", "/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		// /etc read-only for resolv.conf, ca-certificates and passwd. Writable
		// would let an agent edit the host's name resolution for later turns.
		"--ro-bind-try", "/etc", "/etc",
		/**
		 * The resolver stub, which /etc/resolv.conf is usually a symlink to.
		 *
		 * On systemd-resolved hosts /etc/resolv.conf points into
		 * /run/systemd/resolve, so binding /etc alone gives a dangling symlink
		 * and every hostname fails to resolve. The agent then starts, accepts
		 * a prompt, and silently never answers, because it cannot reach the
		 * model provider. That is exactly what happened here, and it looked
		 * like the sandbox breaking jcode rather than breaking DNS.
		 */
		"--ro-bind-try", "/run/systemd/resolve", "/run/systemd/resolve",
		"--proc", "/proc",
		"--dev", "/dev",
		// A private /tmp per turn, so two sessions cannot pass files to each
		// other through it, and nothing is left behind.
		"--tmpfs", "/tmp",
	}

	if home != "" {
		/**
		 * A tmpfs over the home directory first, then the pieces that are
		 * needed bound on top.
		 *
		 * Order matters: without the tmpfs the home directory is simply
		 * absent, and tools that resolve $HOME fail in obscure ways. With it,
		 * $HOME exists and is empty except for what is named below.
		 */
		args = append(args,
			"--tmpfs", home,
			// The runtime binaries and their support files.
			"--ro-bind-try", filepath.Join(home, ".local"), filepath.Join(home, ".local"),
			/**
			 * The runtime's own state, writable.
			 *
			 * These hold the provider credentials, and also the session
			 * records, logs and caches the runtime writes as it works. Bound
			 * read-only first, which let `jcode auth status` succeed and made
			 * every new session fail with "session has not started yet" — the
			 * runtime could authenticate and then could not record the session
			 * it had been asked to create.
			 *
			 * So this is honest about what it does not buy: an agent can read
			 * and write the credentials of the account the Manager runs as.
			 * Those tokens are already the Manager's. What it takes away is
			 * everything else in the home directory — the SSH keys, the
			 * customer files, another account's workspace. See ADR 012.
			 */
			"--bind-try", filepath.Join(home, ".jcode"), filepath.Join(home, ".jcode"),
			"--bind-try", filepath.Join(home, ".claude"), filepath.Join(home, ".claude"),
			"--bind-try", filepath.Join(home, ".codex"), filepath.Join(home, ".codex"),
			// Caches and state the runtimes keep outside their own directory.
			"--bind-try", filepath.Join(home, ".config", "jcode"), filepath.Join(home, ".config", "jcode"),
			"--bind-try", filepath.Join(home, ".cache"), filepath.Join(home, ".cache"),
			// Git identity, so commits from inside are attributed correctly.
			"--ro-bind-try", filepath.Join(home, ".gitconfig"), filepath.Join(home, ".gitconfig"),
		)
	}

	/**
	 * Extra writable binds, for things that must cross the boundary.
	 *
	 * The bridge's socket directory is the case this exists for: it lives
	 * under /tmp, which is a private tmpfs in here, so without this the socket
	 * the Manager dials is created inside the namespace and nothing outside
	 * can see it. The bridge would start, report healthy, and be unreachable.
	 */
	for _, extra := range alsoBind {
		extra = strings.TrimSpace(extra)
		if extra == "" {
			continue
		}
		if err := os.MkdirAll(extra, 0o700); err != nil {
			continue
		}
		args = append(args, "--bind", extra, extra)
	}

	args = append(args,
		// The workspace, writable. The whole point.
		"--bind", workspace, workspace,
		"--chdir", workspace,
		/**
		 * A new PID namespace, so an agent cannot signal the Manager or read
		 * another session's /proc. --die-with-parent means killing the turn
		 * kills everything it started, rather than leaving orphans behind.
		 */
		"--unshare-pid",
		"--die-with-parent",
		// Networking is deliberately shared. An agent that cannot reach the
		// model provider is not an agent; egress control is a separate problem
		// and ADR 012 says so rather than implying this covers it.
		"--",
		binary,
	)
	if len(argv) > 1 {
		args = append(args, argv[1:]...)
	}
	return args
}
