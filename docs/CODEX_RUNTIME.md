# Codex as a third runtime

Verified against `codex-cli 0.146.0` on 2026-09-06. This file exists so the
next person does not have to rediscover the two things that cost the most time.

## It is viable

The Codex CLI offers everything the Manager needs from a runtime, in the same
shape Claude Code does:

- `codex exec --json` emits one JSON object per line: `thread.started` carrying
  a `thread_id`, `turn.started`, `item.completed` with the agent's message, and
  `turn.completed` with a token `usage` breakdown.
- `codex exec resume <thread_id> --json <prompt>` continues a conversation with
  its context intact. Confirmed by asking a second turn what it had said in the
  first and getting the right answer back.
- `codex login status` reports OAuth state in one line: "Logged in using
  ChatGPT". `codex login --with-api-key` reads a key from stdin.
- `codex --version` answers for a presence check, as `claude --version` does.

A round trip measured 15-17 seconds for a trivial prompt.

## Two traps

**stdin must be closed.** Without it the CLI prints "Reading additional input
from stdin..." and waits. An early probe here appeared to hang for five minutes
and was abandoned as "Codex is too slow"; it was not slow, it was waiting for
input that was never coming. Claude Code has the same requirement and
`internal/claudecode` already closes stdin for exactly this reason.

**`-C` cannot follow `resume`.** `codex exec resume <id> -C <dir>` is rejected
with a usage error suggesting `-- -C`. The working directory has to come from
the process's own cwd on a resume, rather than from the flag that works on a
fresh `exec`.

## What building it involves

Roughly what `internal/claudecode` is: a package that owns the process per
turn, parses the JSONL into the Manager's normalised `Event`, maps the thread id
to a Manager session id, and reports its own `Capabilities` honestly. Codex has
no mid-turn steering and no queue, so the capability set is close to Claude
Code's rather than to jcode's.

The UI side is smaller than it looks: the runtime picker already renders from a
list, `Runtime` is a union type in one place, and the session routes are shared
once a session exists.
