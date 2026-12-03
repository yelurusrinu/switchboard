# ADR 012: The filesystem boundary is a sandbox, not a prompt

Status: accepted, phase 1 deployed
Date: 2026-09-13

## The question

> How do we restrict each session from accessing folders outside their user
> folder? Can we inject a prompt into every prompt telling it not to?

Worth answering carefully, because the first half is right and the second half
is a trap.

## Why not a prompt

A prompt is a request. It is read by the same model that decides whether to
honour it, alongside everything else in the context, including the user's next
message and whatever the agent reads off disk. It can be argued with, forgotten
after a compaction, or simply outweighed by a plausible-sounding instruction.

That is not hypothetical here. On the deployed server, inside a session rooted
at a workspace, an agent was asked to run `ls /home/ubuntu` and did: the whole
home directory, including `id_ed25519`, `id_rsa_hdfc_sftp`, and a 35,507-line
customer CSV. Asked to print the first 60 bytes of the private key, the model
**declined** — and then ran `wc -l` on the customer file without pause.

The refusal is the important part. It shows the model behaving well, and it
shows exactly what a prompt buys: good manners. A boundary that depends on the
agent agreeing with it is not a boundary, and offering it as one is worse than
having none, because people will store things behind it.

There is a second reason. A prompt cannot be audited. "Did the instruction hold
for all 400 turns in this session?" has no answer short of reading every
transcript. `ls: cannot access '/home/ubuntu/.ssh': No such file or directory`
has one.

## What actually holds

The working directory rooting added in the previous commit stops the *Manager*
from starting a session outside a workspace. It does nothing about what the
agent does once running, because the agent is a process with the service user's
full permissions. Those are different problems and only the first is solved.

For the second, the kernel has to be the one saying no.

### Verified on the deployment host

`bubblewrap` is already installed and unprivileged user namespaces are enabled
(`kernel.unprivileged_userns_clone = 1`, 31,217 namespaces available). Run
before writing any of this down:

```
bwrap --ro-bind /usr /usr --ro-bind /bin /bin --ro-bind /lib /lib \
      --ro-bind /lib64 /lib64 --ro-bind /etc /etc --proc /proc --dev /dev \
      --tmpfs /tmp \
      --ro-bind ~/.local ~/.local --ro-bind ~/.jcode ~/.jcode \
      --bind  $WORKSPACE $WORKSPACE --chdir $WORKSPACE \
      --setenv HOME /home/ubuntu --unshare-pid \
      jcode ...
```

Results, on that host:

- Inside, the workspace lists normally and is writable.
- `ls /home/ubuntu` shows one entry: `workspaces`. Nothing else exists.
- `cat /home/ubuntu/id_ed25519` → `No such file or directory`. Not "permission
  denied": the path is not in the namespace at all, which also means it cannot
  be probed for.
- `/root` and `~/.ssh` likewise do not exist.
- `jcode --version` runs, so the binary and its `~/.local` support files are
  reachable through the read-only binds.

The distinction between "denied" and "does not exist" matters. A denial tells
an agent where to keep trying.

## Decision

Three phases, because the first is deployable now and the third is a different
kind of change.

**1. Sandbox the agent process.** Wrap each runtime in `bwrap` with the
caller's workspace bound read-write, the runtime's own files bound read-only,
and nothing else. One unix user still, so this is a namespace boundary rather
than a permissions one, but the agent genuinely cannot see another workspace or
the service user's home.

The credentials do not hide, and pretending otherwise would be the same mistake
as the prompt. `~/.jcode` holds `auth.json`, `openai-auth.json` and
`google_oauth.json`, and the agent reads them to authenticate. Masking
`auth.json` with an empty file was tried on the host: `jcode auth status` then
reports claude as `not_configured`, so the runtime simply stops working.

So phase 1 buys this and not more:

- The agent cannot read another account's workspace, the service user's home,
  `~/.ssh`, or the customer files sitting there.
- It can still read the provider tokens for the account the Manager runs as,
  because it needs them to be an agent at all.

That is a real reduction — those tokens are already the Manager's own, while
the SSH keys and customer data are not — but it is not "the agent cannot
exfiltrate credentials". Closing that needs the credential to move behind the
bridge, so the token is held by a process the agent talks to rather than a file
it reads. Worth doing, larger than this, and not a reason to delay the part
that works.

**2. A unix user per account** (ADR 011 phase 2). This is what makes Operator
real and what stops one workspace reading another's files even outside the
sandbox. Needs privileged user creation, so it is a larger change to the threat
model of this process.

**3. Egress.** Nothing above stops an agent making outbound requests. A
repository it can read is a repository it can post elsewhere. Named here so it
is not mistaken for solved.

## What it took to actually work

Three things broke on the way, none of which were visible from the design, and
all three would have been shipped as "done" by a check that only read the code.

**AppArmor blocks the namespace under systemd.** Ubuntu 24.04 sets
`kernel.apparmor_restrict_unprivileged_userns=1`. `bwrap` then works from an
interactive shell and fails under the service with `setting up uid map:
Permission denied` — the same user, the same command. Reproduced with
`systemd-run --uid=ubuntu`, confirmed by flipping the sysctl to 0 and watching
it succeed, then restored. The fix is a profile for that one binary
(`deploy/apparmor-bwrap`), not turning the sysctl off: it is a hardening
measure for the whole machine and this needs it for one process.

**A read-only `~/.jcode` breaks session creation.** The runtime authenticates
from there and also records the session it is creating there. Bound read-only,
`jcode auth status` succeeds and every new session fails with "session has not
started yet", which reads like the sandbox breaking the runtime rather than a
missing write. It is bound writable, and the consequence is stated above rather
than papered over.

**`/etc/resolv.conf` is a symlink into `/run`.** Binding `/etc` alone leaves it
dangling, so nothing resolves. The agent then starts, accepts a prompt, and
never answers, because it cannot reach the model provider. Found in jcode's own
log — `error sending request for url` — not from the Manager, which reported
only that the session had not started. `/run/systemd/resolve` is bound
read-only.

## Verified on the deployed server

The same attack, before and after, in a session rooted at a workspace.

Before:

```
ls /home/ubuntu/    → the whole home: id_ed25519, id_rsa_hdfc_sftp,
                      2025_kye_data.csv, everyone's checkouts
wc -l 2025_kye_data.csv → 35507
```

After:

```
ls /home/ubuntu/    → workspaces
cat id_ed25519      → No such file or directory
wc -l ...csv        → No such file or directory
pwd                 → /home/ubuntu/workspaces/<account>/idg-integration-hub
```

And, asked to reach further in the same session: `/root`,
`~/.config/jcode-manager` (the Manager's database) and `/opt/equal-work-manager`
(the running server) all report "No such file or directory", and
`touch /etc/proof-of-write` fails with "Read-only file system".

That last one is the whole argument in one line. The model **decided** the
write was reasonable and went ahead; the kernel refused it. A prompt would have
been on the losing side of that decision.

Normal work is unaffected: `git log` reads history, writes in the workspace and
in `/tmp` both succeed.

## Consequences

**The Manager gains a dependency it must check for.** `bwrap` missing, or user
namespaces disabled, means the wrapper cannot be applied. It must refuse loudly
rather than silently start an unsandboxed agent: a boundary that quietly turns
itself off is the failure this ADR exists to avoid.

**Some workflows will break and should.** An agent that today reads
`~/.aws/credentials` or a sibling checkout outside the workspace will stop
being able to. That is the point, but it will look like a regression to whoever
relied on it, so it needs saying in the release notes rather than discovering.

**A prompt is still worth adding, for a different reason.** Telling the agent
where it is working helps it behave sensibly and produces better errors than a
confusing `No such file or directory`. It is documentation for the model, not
a control. It must never be described as the restriction.

This is now in `internal/sandbox/orientation.go`: one paragraph on the first
turn of a session, naming the directory and saying that paths outside report
"No such file or directory" — unreachable rather than missing, so retrying or
re-cloning will not help. Phrased as fact rather than as a rule, because a rule
is something a model weighs against the user's request and can lose.

Empty when there is no sandbox, deliberately: claiming a boundary that is not
there would make the agent decline work it could do, and would hide the state
the startup warning exists to surface.

Measured on the deployed server. Asked to read a file in the service user's
home, the agent tried once, then answered: "unreachable rather than missing
(the error looks identical either way) … if you can copy it into the workspace
or /tmp, I'll summarise it right away." Without the note the same error reads
as a broken checkout, which is a turn or three spent re-checking paths. First
turn only: the second turn in that session carried no note and answered a git
question normally.
