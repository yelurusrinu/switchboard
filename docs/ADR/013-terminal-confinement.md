# ADR 013: A terminal is offered only where it can be confined

Status: accepted
Date: 2026-09-27

## The question

> Along with jcode, Claude Code and Codex, give an option for a terminal. On
> stage, this terminal must abide by folder-access permissions: the user's own
> workspace only.

## Why this is sharper than ADR 012

An agent reaches outside its folder only if it decides to. A person with a
shell reaches outside it by typing `cd ..`. On the shared server every process
the Manager starts runs as one service account, and that account can read every
user's workspace, `~/.ssh`, the provider credentials in `~/.jcode`, and the
Manager's own database. A terminal that is not confined hands all of that to
anyone with a login. So the rule is stricter than for agents: **no confinement,
no terminal.**

## What holds

Three layers, only the last of which is a real boundary:

1. **Where it may start.** The folder goes through `resolveWithinWorkspace`,
   the resolver browse, clone and session creation already share. Another
   account's workspace, the parent of them all, `/etc`, and a symlink pointing
   out all answer the same "That folder is not available."
2. **Where it can reach.** `internal/terminal` runs the shell under
   `bubblewrap` on Linux: `/usr`, `/etc` and friends read-only, a private
   `/tmp`, empty tmpfs over `/home` and `/root`, and **only the caller's
   workspace** bound back read-write. Narrower than an agent: no `~/.jcode`,
   `~/.claude` or `~/.codex`, because a person can copy a token out where an
   agent merely uses it. Own PID, IPC and UTS namespaces. The environment is
   built from scratch, so nothing in the Manager's own environment leaks in,
   and `HOME` is the workspace so history and dotfiles land somewhere the user
   owns.
3. **Whether it runs.** `terminal.Policy` probes the sandbox once by actually
   running a confined command. On a multi-user server, if that fails the
   Terminal option is shown disabled with the reason and the create endpoint
   answers 412. It never falls back to an unconfined shell.

The single-user desktop app (local trust) uses `sandbox-exec` with a profile
that denies `/Users` and `/Volumes` except the workspace. If even that is
unavailable it may run unconfined, because the person at the keyboard already
owns the machine, and the terminal header says "Not sandboxed" in words.

Who may attach is the same rule as every session: owner, anyone it is shared
with, and the super administrator (`CanSeeSession`), checked before the
WebSocket upgrade. Viewers without `SEND_MESSAGE` are read-only.

## Evidence

Run in a Linux container shaped like stage (service user `svc`, secrets and two
accounts' workspaces under its home), terminal opened for alice:

```
confined=true via bubblewrap
whoami=svc pwd=/home/svc/workspaces/alice-1/repo home=/home/svc/workspaces/alice-1
ALICE-DATA
cat: /home/svc/.ssh/id_rsa: No such file or directory
cat: /home/svc/workspaces/bob-2/notes.txt: No such file or directory
cat: /home/svc/.jcode/auth.json: No such file or directory
ls /home/svc/workspaces  ->  alice-1
```

The same script without namespaces permitted printed the private key, bob's
notes and the provider token, which is exactly the case the policy refuses.
On macOS, `TestConfinedShellCannotReadOutsideItsWorkspace` shows
`Operation not permitted` for a file beside the workspace and for `ls ~`.

## What it does not do

- **Network egress is not restricted**, same as agents. A shell can `curl`.
- **The shell runs as the service account**, not a per-user unix account. The
  namespace is what separates users; ADR 011 phase 2 would add a second layer.
- **Shells do not survive a Manager restart.** They are child processes; the
  list shows only live ones.
- **CPU and memory are not limited.** A cgroup per terminal would be the next
  step if abuse is a concern.

## Operating it

Same host setup as ADR 012 (bubblewrap plus the AppArmor profile on Ubuntu
24.04). `JCM_TERMINAL=off` removes the runtime entirely.
