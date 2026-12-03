# Why a running session showed as idle

Reported: `session_zebra_1787922078148_88716431f73a5359` was generating in a
terminal, and the web UI showed it idle after a refresh.

## What the harness actually reports

`list_sessions` returns `"status": "idle"` for **every** session. Measured on
this machine: 1,406 sessions, one distinct status value.

    total 1407 | distinct status: {'idle'}

It is not a stale value, it is a stub. The bridge's own store has no status
column at all:

    CREATE TABLE recent_sessions (
      session_id TEXT PRIMARY KEY NOT NULL,
      working_dir TEXT, generated_title TEXT, custom_title TEXT,
      todo_title TEXT, updated_at_ms INTEGER NOT NULL,
      last_active_at_ms INTEGER, saved INTEGER NOT NULL DEFAULT 0)

So `NormalizeStatus(info.Status)` could only ever return IDLE from a list, and
every session in the sidebar was idle by construction. `RUNNING` was reachable
only through a Watcher, and only via `message_accepted`, which the bridge sends
to the connection that *submitted* the turn. A turn started in a terminal
window, or by another Manager tab, never produces one here.

That is the whole bug: the list had no live signal, and the watcher's single
path to RUNNING was one this session could not take.

## What is actually available

Probed rather than assumed. The bridge pushes **nothing** unsolicited: a
connection that completes the handshake and then only reads receives exactly one
frame (`hello_ok`) in 40 seconds. There is no subscribe, watch, session_status
or get_status request either, all four answer `unknown_request`. Polling
`list_sessions` is the only channel.

Two fields we were decoding away:

| field              | behaviour                                                    |
| ------------------ | ------------------------------------------------------------ |
| `updated_at_ms`    | ticks continuously while a session generates                  |
| `last_active_at_ms`| moves only on a user turn, so it read 2,842s on a live session |

`updated_at_ms` is the signal. Correlated against the on-disk journal, it tracks
`~/.jcode/sessions/<id>.journal.jsonl` mtime exactly, and over 891 sessions only
3 were under 300 seconds old, so it discriminates sharply rather than marking
everything live.

`last_active_at_ms` is a trap for exactly this case: on the reported session it
was 47 minutes stale *while the agent was mid-turn*, because the user's last
message really was 47 minutes ago. It answers "when did a human last speak",
not "is this working".

## Ruled out

`~/.jcode/streaming_pids/` is exact ground truth, but only for sessions hosted
by the shared server. The reported session is driven by its own process and
never appeared there, nor in `active_pids`, across a 57-second poll while it was
demonstrably generating. Using it would have reintroduced the same bug for
precisely the session that was reported.

## The rule

A session is RUNNING when its `updated_at_ms` is within `RunningWindow`, unless
the Manager itself caused that write.

A watcher beats the inference **except when it has nothing to say**. That
exception is the whole point and the first version of this note got it backwards
by claiming the watcher is simply authoritative. A watcher only learns a turn
began from `message_accepted`, which the bridge sends to the connection that
submitted the message, so a turn started in a terminal leaves the watcher
sitting at IDLE while streaming that turn's output. IDLE and UNKNOWN therefore
mean "no information" here and yield to the timestamp; every other state wins.

Writes the Manager caused do not count. Attaching moves `updated_at_ms`, so
without that exclusion simply opening a session marked it RUNNING for the whole
window afterwards: the Manager reading its own footprints. Every attach is
recorded, reconnects included, and a write that coincides with one of ours is
ignored. The comparison is between timestamps rather than "did we touch this
lately", so a session that genuinely starts working after we attach still moves
past our footprint and is seen.

The window is a compromise the UI must not hide. A session that stops generating
keeps its inferred RUNNING for up to that long, and one that pauses longer
between writes flickers to idle. This is labelled in the API as
`stateSource: "INFERRED"` so the frontend can say how it knows, rather than
presenting a guess in the same voice as a fact.

## Opening a session is a third case

The list and the watcher are not the whole story: a session's own page reads
its state from the attach reply, and that reply carries the same stubbed
`"idle"`. So the sidebar said running while the page said Idle, until the next
frame happened to arrive.

The obvious fix is wrong, and it is worth stating why because it looks right.
**Attaching writes to the session**, so the attach reply's `updated_at_ms` is
always "now". Probed directly against the bridge:

    attach a session untouched for a day
    -> {"status": "idle", "updated_at_ms": <11 seconds ago>}

Seeding from that value marks every session RUNNING the instant it is opened,
which is a worse failure than the one it fixes, and an invisible one: it looks
like the feature working.

The reading has to come from before the attach. `Open` already lists the session
first, because `attach_session` with an unknown id makes jcode invent one rather
than fail, so the honest timestamp is already in hand and is handed to the
watcher as a seed. `TestOpenDoesNotInventRunningForAnIdleSession` exists to fail
if anyone reaches for `info.UpdatedAtMS` again.

**And the seed has to expire.** Only a frame clears a watcher's state, and a
session that finished moments before the Manager attached sends no frames at
all, so the guess froze: a reported session sat RUNNING with zero token usage
and no event ever received, long after jcode had stopped writing to it. The
guess now lapses after `RunningWindow`, the same window it was made with, which
is the honest lifetime of evidence that nothing has renewed.

Any real frame clears the guess first, so a session that is genuinely working
never lapses mid-turn. That direction has its own test, because an expiry that
fired under a live agent would be a worse bug than the one it fixes.

## The mirror image: stuck on RUNNING

Reported: `session_chipmunk_1789776230944_abb5572f912ba24c` showed RUNNING for
twelve hours after it had stopped, with `currentActivity: "streaming"`, while
`list_sessions` said its last write was twelve hours ago.

Everything above is about a working session that looked idle. This is the same
subsystem failing the other way, and it came from the fix for the first one.
`markStreaming` promotes IDLE to RUNNING when a delta or tool frame arrives, and
it cleared `inferredAt` to stop a genuinely streaming session lapsing mid-turn.
Clearing that flag also removed the only path back to idle: from then on, the
state could only be changed by a frame.

The missing frame was `turn_done`. The session's last event was a failed tool
call and no completion ever followed.

**That is known behaviour, already documented in this codebase.** `flushQueued`
in `watcher.go` says so directly: a connection whose send was refused stops
receiving `turn_done` for that turn, verified live by watching every frame on
the bridge. The queue therefore drains on observed quiet rather than waiting for
a frame that never comes. The state machine had no equivalent, so it waited
forever.

The rule now matches the queue's:

> A RUNNING state that rests on a stream is only as good as the stream. If no
> frame of any kind has arrived on the connection for `RunningWindow`, the
> session is reported IDLE, marked INFERRED.

Measured on `lastSeen` — the last frame of *any* kind — rather than on when the
stream started. A long tool call is silent on deltas while the socket keeps
talking, so timing from the start of the stream would cut off a working agent
mid-turn. Silence across the whole connection is the signal, which is the same
one the queue uses and for the same measured reason.

Two smaller lies were fixed alongside it:

- `currentActivity` kept its last value regardless of state, so "streaming" sat
  next to an idle session. It now follows the state it describes.
- `Service.summaryFor` overwrote the snapshot's `stateSource` with a hardcoded
  `OBSERVED` whenever the watcher's state won. Both watcher deductions — the
  attach-time guess and this new one — were being reported to the UI as fact.

## Claude Code and Codex do not have this problem

Checked rather than assumed, because the same bug in a different runtime would
be invisible from here.

Neither goes through the bridge. The Manager forks the CLI itself and holds the
`*exec.Cmd`; `Running()` is that handle being non-nil, and it is cleared after
`cmd.Wait()` returns, which the operating system guarantees happens when the
process ends by any means — cleanly, by signal, or by crash. There is no frame
to miss because there is no protocol in between, and no inference because the
process *is* the answer.

A restarted Manager reports nothing running, which is also correct: the CLIs
were its children and died with it.

`internal/claudecode/running_test.go` and `internal/codex/running_test.go` pin
this, so that reporting running state from a transcript, a timestamp or a
heartbeat instead of from the process handle fails the build.
