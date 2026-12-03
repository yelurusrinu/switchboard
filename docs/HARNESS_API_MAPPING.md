# Harness API Mapping

**Status:** verified against a live jcode on 2026-08-18.
**Server:** `jcode-harness-api-bridge/0.1.0`
**Protocol:** v1 (`API_VERSION_MAJOR=1`, `API_VERSION_MINOR=0`)
**Reference client:** `@1jehuang/jcode-sdk@1.1.0` (TypeScript), whose shipped
`.d.ts` files are the published wire contract for `crates/jcode-harness-api`.

This document is evidence, not intention. Every row was exercised by
`backend/cmd/probe`, `cmd/probe2`, and `cmd/probe3` against the user's real
jcode. Re-run them after any jcode upgrade; jcode evolves and this file is the
first thing that goes stale.

```
go run ./backend/cmd/probe           # read-only
go run ./backend/cmd/probe -write    # creates a session, sends one message
go run ./backend/cmd/probe2          # attachment and create semantics
go run ./backend/cmd/probe3          # create_session scoping and working_dir
go run ./backend/cmd/verify-mapping  # asserts every reply tag in the table below
go run ./backend/cmd/inspect-history # shape of persisted tool messages
go run ./backend/cmd/probe-sys       # whether a system prompt can be supplied
```

`verify-mapping` exists because the first version of this table took several reply
events from the SDK's type definitions rather than from observation, while
claiming to be evidence. It found one row that was simply wrong: `rename_session`
replies `ok`, and a client asserting `session_renamed` fails every time. Run it
after any jcode upgrade.

---

## 1. Transport

| Property | Value |
| --- | --- |
| Transport | Unix domain socket (named pipe on Windows) |
| Framing | NDJSON, one JSON object per line, blank lines skipped |
| Socket path | `$JCODE_API_SOCKET`, else `<runtimeDir>/jcode-api.sock` |
| Runtime dir | `$JCODE_RUNTIME_DIR`, else `$XDG_RUNTIME_DIR`, else `$TMPDIR` on macOS, else `<tmp>/jcode-<user>` |
| Observed path | `/Users/bhargava/.jcode/scratch/jcode-api.sock` (mode `Srw-------`, owner only) |
| Authentication | None. Socket file permissions are the access control. |

Implemented in `backend/internal/harness/sockets.go`, mirroring the SDK's
`sockets.js` exactly. If the two disagree, nothing connects.

Every client frame carries `v` (protocol major) and `id` (client-assigned
correlation id). Every server frame carries `v`, an `ev` tag, and `reply_to`
when it answers a request. **A frame without `reply_to` is a stream event.**

## 2. Handshake

Request `{"req":"hello","min_version":1,"max_version":1,"client":"..."}`
replies `hello_ok`:

```json
{"ev":"hello_ok","version":1,"server":"jcode-harness-api-bridge/0.1.0",
 "capabilities":["sessions","streaming","persisted_session_discovery",
   "runtime_info","api_key_provisioning","session_archive",
   "session_retention","session_files"]}
```

### Capabilities observed

| Capability | Meaning for the Manager |
| --- | --- |
| `sessions` | list/create/attach/detach |
| `streaming` | text and tool deltas |
| `persisted_session_discovery` | `list_sessions` returns sessions from disk, not just live ones |
| `runtime_info` | provider/model identity and route catalog |
| `api_key_provisioning` | `set_api_key` / `clear_api_key` |
| `session_archive` | `archive_session` / `restore_session` |
| `session_retention` | `set_retention_policy` |
| `session_files` | `read_file`, `find_files`, `search_text`, `file_status` |

**`permissions` is absent.** This bridge never emits `permission_request`, so
the Manager must not build an approval-gated UX that waits for one. Approval
flow is TUI-side today. Capability-gate it and hide the panel.

## 3. The central architectural constraint

> **One attached session per connection.**

### Which requests need an attachment

Verified with `cmd/check-scoping`, which issues each request over a connection
that was deliberately never attached:

| Works on any connection | Requires an attached connection |
| --- | --- |
| `list_sessions`, `peek_session`, `ping` | `get_history`, `list_models` |
| `archive_session`, `restore_session` | `get_runtime_info`, `cancel` |
| `set_retention_policy` | `rename_session`, `send_message`, `soft_interrupt` |

This table is not a curiosity. The Manager keeps one control connection that is
never attached, and routing a session-scoped request over it returns
`unknown_session`. That is exactly how the rename endpoint shipped broken: it used
the control connection and returned 404 for every session that existed.


`attach_session` replaces the connection's attachment rather than adding to it,
and every session-scoped request is answered only for the currently attached
session. Attempting otherwise returns a precise error:

```
unknown_session: this connection is attached to `session_mouse_...`,
not `definitely-not-a-session-xyz`; attach to it first or use another connection
```

Consequences the Manager is built around:

1. **`attach_session` with an unknown id does not fail.** It returns `attached`
   describing the session already attached to that connection. A client that
   trusts the reply will silently operate on the wrong session. The Manager
   therefore asserts `reply.session.session_id == requested_id` and treats a
   mismatch as `SESSION_NOT_FOUND`.
2. **Watching N sessions needs N connections.** There is no server-wide event
   stream in protocol v1. The SDK's `globalEvents()` does exactly this: it
   discovers sessions and opens one child connection per session.
3. **Per-connection state is not shared.** Two connections attached to two
   different sessions were confirmed independent.

## 3a. There is no way to supply a system prompt

Asked because the Manager offers an expressive reply style, which needs an
instruction the model will follow. Claude Code takes one through
`--append-system-prompt`. jcode has no equivalent.

| Attempt | Result |
| --- | --- |
| `system_prompt` on `create_session` | Accepted, session created, ignored |
| `append_system_prompt` on `create_session` | Accepted, session created, ignored |
| `instructions` on `create_session` | Accepted, session created, ignored |
| The same three on `send_message` | Accepted, turn runs, ignored |

The bridge **silently ignores unknown request fields** rather than rejecting
them, so a successful reply proves nothing by itself. `probe-sys` therefore asks
for a word the model has no other way to produce ("begin every reply with
ZARQUON") and checks the answer:

```
session: session_bug_1788518308371_2a145eeeaf022fe9
reply:   "Hello, nice to meet you."
honoured system prompt: false
```

Corroborated by the `hello_ok` capability list, which names `sessions`,
`streaming`, `persisted_session_discovery`, `runtime_info`,
`api_key_provisioning`, `session_archive`, `session_retention`,
`session_files` and `session_fork`, and nothing about prompts or instructions.

The only remaining lever for a jcode session is the user's own `AGENTS.md`,
which applies to every session on the machine including ones the Manager never
opened. That is why the reply-style setting is scoped to Claude Code and says so
in the UI rather than appearing to work for both.

---

## 4. `create_session` semantics (the biggest surprise)

`create_session` is **per-connection, not per-directory**.

| Observation | Result |
| --- | --- |
| Create in dirA, then dirB, on one connection | Same `session_id` both times |
| Create in dirA on a second connection | A different, new `session_id` |
| `working_dir` in the `attached` reply | Always `""` |
| `working_dir` in `list_sessions` | Correct, and reflects the **most recent** create on that connection |
| Does `working_dir` take effect? | Yes. The agent's `pwd` matched the requested directory. |

So a connection owns exactly one session slot. A second `create_session` on the
same connection re-homes the existing session to the new directory instead of
creating another. **To create N sessions, open N connections.** The reply's
empty `working_dir` is not authoritative; read it back from `list_sessions`.

## 5. Request mapping

| Manager capability | Request | Reply event | Notes |
| --- | --- | --- | --- |
| Connect | `hello` | `hello_ok` | Version and capability negotiation |
| Health | `ping` | `pong` | Liveness |
| List sessions | `list_sessions {include_archived?}` | `sessions` | 413 sessions observed; needs pagination in the Manager, not the harness |
| Create session | `create_session {working_dir?}` | `attached` | Per-connection. See §4 |
| Open session | `attach_session {session_id}` | `attached` | Verify the returned id. See §3 |
| Close view | `detach_session {session_id}` | `ok` | Does not stop the session |
| Send prompt | `send_message {session_id, content, images?, no_reply?}` | **none** | Acknowledged by the `message_accepted` **event**. Awaiting a reply times out |
| Interrupt turn | `cancel {session_id}` | `ok` | Accepted even when idle; not an error |
| Steer running turn | `soft_interrupt {session_id, content, urgent?}` | `ok` | Distinct from `send_message`; queue semantics must not be collapsed into a chat queue |
| Drop queued steering | `cancel_soft_interrupts {session_id}` | `ok` | |
| Full transcript | `get_history {session_id}` | `history` | Requires attachment. 600 messages observed |
| Transcript tail | `peek_session {session_id, limit?}` | `history` | **No attachment required.** Ideal for list previews |
| Hide session | `archive_session {session_id}` | `ok` | Reversible. No transcript deleted |
| Unhide | `restore_session {session_id}` | `ok` | |
| Retention | `set_retention_policy {archive_after_days?}` | `ok` | |
| Rename | `rename_session {session_id, title?}` | **`ok`** | Omit title to restore the generated one. The SDK types imply `session_renamed`, but the live bridge replies `ok` and emits `session_renamed` as a **stream event**. Verified with `cmd/verify-mapping` |
| Model list | `list_models {session_id}` | `models` | 505 models observed. Never hardcode |
| Switch model | `set_model {session_id, model}` | `ok` | |
| Reasoning effort | `set_reasoning_effort {session_id, effort}` | `ok` | Accepted set is per-provider |
| Runtime identity | `get_runtime_info {session_id}` | `runtime_info` | 1881 routes, 1878 available |
| Compact context | `compact {session_id}` | `compacted`, or `error invalid_request` | Asynchronous; acceptance only. A session with nothing to compact is refused with `invalid_request`, so the success tag is not observable on a fresh session |
| Clear transcript | `clear {session_id}` | `ok` | Destructive; must be explicit in the UI |
| Rewind | `rewind {session_id, message_index}` | `ok` | |
| Undo rewind | `rewind_undo {session_id}` | `ok` | |
| Permission answer | `permission_response {...}` | `ok` | Unreachable: no `permissions` capability |
| Read file | `read_file {session_id, path, max_bytes?}` | `file_content {path, content, size, truncated}`, or `error invalid_request` | **Used.** Verified live: `max_bytes` caps the read and sets `truncated`, while `size` stays the file's real size. A path containing `..` is refused with "path may not contain `..`"; a missing file with "No such file or directory (os error 2)". Both arrive as `invalid_request`, so the Manager distinguishes them by message to answer 404 rather than 400 |
| Find files | `find_files {session_id, query, limit?}` | `files` | Used by the `@` mention picker |
| Search text | `search_text {session_id, query, path?, limit?}` | `text_matches {path, line, column, preview}` | **Used.** Requires the session to be attached first, otherwise "not attached to session `…`; call attach_session". The parameter is `query`: sending `pattern` yields "query must not be empty", naming neither cause nor fix. `path` genuinely scopes the walk, verified live with a query present only under `backend/`: 20 matches unscoped, 0 scoped to `web/src` |
| File status | `file_status {session_id, path}` | `file_status` | |
| Provider keys | `set_api_key {provider, api_key}` / `clear_api_key {provider}` | `credential_updated {provider, configured}` | Manager never stores keys; jcode persists them. Field names and reply verified live, see "Provider keys" below |

### Not exposed in protocol v1

Documented here rather than worked around, per PRD Rule 8:

- **No session deletion.** `archive_session` is the only removal. "Delete jcode
  session" must not appear in the UI.
- **No `stop session` distinct from `cancel`.** `cancel` interrupts the turn;
  the session stays available. The UI must not offer both as if they differed.
- **No event ids or sequence numbers.** No replay, no gap detection, no
  deduplication by id. Recovery is: reconnect, re-attach, re-read `get_history`.
- **No server-wide event subscription.** One connection per watched session.
- **No MCP, swarm, or browser visibility.** Those panels stay hidden. Memory and
  the agent's todo list are not in the protocol either, but they are on disk in
  jcode's state directory, so the side panel reads them there rather than
  pretending the harness offers them. See "Out-of-band data" below.
- **No git information.** The Manager computes it locally, read-only.
- **No usage cost.** `token_usage` gives counts only; cost must not be invented.
- **No idempotency keys.** Duplicate submission is guarded Manager-side.
- **No context limit.** `token_usage` has no denominator, so a context-percent
  gauge cannot be shown honestly. Resolving one from the model name was tried
  and abandoned: sessions on this machine reached 804,324 tokens on
  `claude-sonnet-5` and 477,355 on `claude-opus-5` against a table claiming
  200,000 for both, which would have rendered "402% full" for a healthy session.
  jcode also exposes `model[1m]` variants, so the name does not identify the
  window at all. The panel therefore scales against the largest context the
  session has actually held, a measured lower bound, and says in words that this
  is not a percentage of the model's limit.

### Out-of-band data

The side panel shows three things protocol v1 does not carry. All are read-only,
local, and best effort: a missing one is an absent section, never an error.

| Data | Source | Why not the harness |
| --- | --- | --- |
| Agent todo list and plan | `~/.jcode/todos/<session-id>.json` and `-plan.json` | No request exposes it |
| Skills | `<workdir>/.claude/skills`, `<workdir>/.jcode/skills`, `~/.jcode/skills`, `~/.claude/skills`, and `~/.claude/plugins/cache/*/*/*/skills` | No request lists them. Read nearest-first, so a project skill shadows a user skill of the same name, matching how jcode resolves them |
| Project memories | `~/.jcode/memory/projects/*.json`, matched to the session's working directory | No request exposes it |
| Provider usage limits | `jcode usage --json` | Account-scoped, not session-scoped |
| Token counts | `~/.jcode/sessions/<session-id>.json`, `token_usage` on each assistant message | `token_usage` is emitted only during a live turn, so a finished session reports nothing |

Token counts deserve the detail. The harness emits `token_usage` as an event, so
a watcher learns a session's size only by observing a turn. That leaves the
figure absent for exactly the sessions most likely to be opened: finished ones. A
900-message session displayed "No tokens used yet". jcode records the same counts
on every assistant message, so the current context is read from there and the
live event stream is used only when it reports *more*, since an event describes
one turn rather than the whole context.

`jcode usage` calls the provider's own usage API, which returns HTTP 429 on a
second call in quick succession, so the Manager caches the report and shares one
in-flight fetch between callers. A provider that fails to report is shown as
having failed, because a rate-limited response must never render as an unused
allowance.

## 6. Event mapping

| Harness event | Payload | Manager event |
| --- | --- | --- |
| `session_status` | `status` | `session.status_changed` |
| `model_info` | `provider`, `model` | `session.updated` |
| `message_accepted` | | `session.turn_started` |
| `text_delta` | `text` (append) | `session.text_delta` |
| `reasoning_delta` | `text` (append) | `session.reasoning_delta` |
| `reasoning_done` | `duration_secs?` | `session.reasoning_done` |
| `tool_start` | `call_id`, `name` | `tool.started` |
| `tool_input_delta` | `call_id`, `delta` | `tool.input` |
| `tool_exec` | `call_id`, `name` | `tool.execution` |
| `tool_done` | `call_id`, `name`, `output` (string), `error?` | `tool.completed` / `tool.failed` |
| `token_usage` | `input`, `output` (number), `cache_read_input?` | `usage.updated` |
| `turn_done` | | `session.turn_completed` |
| `background_progress` | `task_id`, `label`, `percent?`, `summary`, `done?` | `session.background_progress` |
| `error` | `code`, `message` | `session.error` |
| `compacted` | `message` | `session.compacted` |
| `session_renamed` | `title?`, `display_title` | `session.updated` |
| `connection_phase` | `phase` | `session.connection_phase` |

### `output` is polymorphic

`output` is a **string** in `tool_done` and a **number** in `token_usage`. One
Go struct field cannot hold both, so `Frame.OutputRaw` stays raw and is read
through `Output()` or `OutputTokens()`. This is a real trap: a naive struct
fails to compile, or worse, silently decodes one as zero.

### `connection_phase` is undocumented but real

Not in the SDK's `KNOWN_EVENT_KINDS`, yet the live bridge emits it:

```json
{"v":1,"ev":"connection_phase","session_id":"...","phase":"sending request"}
{"v":1,"ev":"connection_phase","session_id":"...","phase":"waiting for response"}
{"v":1,"ev":"connection_phase","session_id":"...","phase":"retrying (2/3)"}
```

This is exactly why unknown events must never be fatal. It is valuable: it is
the only signal distinguishing "the provider is retrying" from "the agent is
thinking", which §142 of the PRD demands. The Manager surfaces it as transient
status and does not treat a text-less period as a dead agent.

### Observed event order for one turn

```
session_status → session_status → model_info → message_accepted
  → connection_phase* → (text_delta* | reasoning_delta* | tool_*)*
  → token_usage → turn_done
```

A failing turn ends in `error` instead of `turn_done`. Observed live:

```
error internal: Retryable stream error: {"type":"overloaded_error", ...}
```

Note the provider's raw JSON leaks into `message`. The Manager maps this to a
stable code and must not render the raw string as the primary message.

## 7. Session status vocabulary

**`status` in `list_sessions` is a stub.** It reads `idle` for every session the
bridge has ever seen: 1,406 of 1,406 on 2026-08-29, one distinct value. It is not
stale data, the field has no backing store. The bridge keeps sessions in
`~/.jcode/session-metadata-v1.sqlite3`, whose `recent_sessions` table has columns
for `working_dir`, titles, `updated_at_ms`, `last_active_at_ms` and `saved`, and
no status column at all.

An earlier revision of this document claimed "a session with a live turn reports
a running-style status". That was never verified and is false. Believing it is
what made a session generating in a terminal window show as idle in the web UI.

`attached` does appear, on the `attached` frame, and is a fact about the
connection rather than about activity. The mapping below therefore describes a
vocabulary that is mostly unreachable from a list; it is kept because the same
normalizer handles `session_status` frames on a watched connection, where the
values do vary.

| Harness status | Manager state |
| --- | --- |
| `idle` | `IDLE` |
| `attached` | `IDLE` (attached is a connection fact, not activity) |
| `running`, `busy`, `streaming`, `thinking` | `RUNNING` |
| `waiting` | `WAITING` |
| `error`, `failed` | `ERROR` |
| anything else | `UNKNOWN`, shown verbatim in diagnostics |

Because the status field carries no information, running is established two other
ways, both in `docs/RUNNING_STATE.md`:

- **Watched sessions**: streaming frames themselves. `message_accepted` is not
  enough on its own, because the bridge sends it only to the connection that
  submitted the turn, so a turn started in a terminal window produces text and
  tool frames here but no acceptance.
- **Listed sessions**: `updated_at_ms` within `sessions.RunningWindow`. This is a
  deduction, so it is labelled `stateSource: "INFERRED"` all the way to the UI.

## 8. Error mapping

| Harness code | Manager code |
| --- | --- |
| `unsupported_version` | `HARNESS_API_UNSUPPORTED` |
| `unknown_request` | `HARNESS_API_UNSUPPORTED` |
| `unknown_session` | `SESSION_NOT_FOUND` |
| `invalid_request` | `INVALID_INPUT` |
| `internal` | `UNKNOWN`, or `PROTOCOL_ERROR` when the frame is undecodable |
| socket missing / dial failure | `SERVER_NOT_FOUND` |
| connection lost mid-request | `SERVER_CONNECTION_FAILED` |
| request timeout | `TIMEOUT` |

Verified: `{"req":"no_such_request_xyz"}` returns
`code="unknown_request", message="unknown request: no_such_request_xyz"`.

## 9. Bridge lifecycle

`jcode api-bridge` serves this socket and ships in the released binary. The
Manager starts it when the socket is absent, using documented flags only:

```
jcode api-bridge --api-socket <path>
```

The Manager stops a bridge only if it started it. A pre-existing bridge is left
running on shutdown: closing the Manager must never stop the user's jcode.

## 10. Recovery, given no event ids

Protocol v1 offers no replay, so delivery is at-least-from-attach. Any events
during a disconnect are unrecoverable. The Manager's only honest recovery is:

1. reconnect the socket (bounded exponential backoff);
2. re-attach the session, verifying the returned id;
3. re-read `get_history` as the authoritative transcript;
4. resume streaming.

The browser transcript is never authoritative. This is why the Manager stores no
transcript of its own.

## list_sessions gained timestamps (verified 2026-08-18, revised 2026-08-29)

On 2026-08-18 the `sessions` frame contained exactly four fields per session:

```json
{ "session_id": "...", "working_dir": "/private/tmp", "status": "idle", "transcript_bytes": 2862885 }
```

No created, updated, or last-activity time, and no `limit`/`sort`/`order_by` hint is
honoured (all three were sent and all three returned the full list of 575).
Verified on the wire with `backend/cmd/count/probe-raw.py`, which enumerates every
key across every session rather than sampling one.

**This changed.** Re-probed on 2026-08-29 against 1,406 sessions, the frame now
also carries `title`, `updated_at_ms` and `last_active_at_ms`. The two timestamps
are not interchangeable and picking the wrong one produces exactly the bug they
were added to fix:

| field | moves when | use |
| --- | --- | --- |
| `updated_at_ms` | jcode writes anything, continuously during a turn | liveness |
| `last_active_at_ms` | the user takes a turn | never for liveness |

A session mid-turn was measured with `last_active_at_ms` 47 minutes stale, because
the human's last message really was 47 minutes earlier.

## create_session returns an id for a session that does not exist yet

`create_session` answers with a session id immediately, but the session is not
persisted until something is said in it. Probed on 2026-08-29: three sessions
created this way were still absent from `list_sessions` twenty seconds later,
with no `~/.jcode/sessions/<id>.json` on disk.

So the Manager cannot show a session it just created until the first message.
That is jcode's behaviour and nothing here can paper over it: `list_sessions` is
the only enumeration the protocol offers. `row-actions-check` reports this
explicitly rather than timing out, because "we could not test it" and "it works"
are different answers.

Consequences the Manager has to live with:

- Recency is recovered from the id, which encodes creation time in milliseconds
  (`session_turkey_1786552523134_...`). This is jcode's id format, not a protocol
  guarantee, so failing to parse leaves the time unknown instead of guessing.
- There is still no *last activity* time. Ordering uses creation time; a session
  revived after two weeks sorts by when it began, not when it was last used.
- Sessions accumulate without bound. On this machine jcode reported 575, of which
  503 held under 2KB and were artifacts of automated runs that attached without
  exchanging a turn. Any UI that lists everything by default buries real work, so
  the Manager filters and says that it is filtering.

### attach_session creates a session

`attach_session` has a side effect the protocol does not mention: it makes jcode
create a session nobody asked for, in **two** distinct cases.

**First, on the first attach of every new connection.**
Measured with `backend/cmd/straycheck`:

- One stray per connection, regardless of which session is attached, and
  regardless of whether that session exists.
- Later attaches on the same connection are free, including attaches to
  different sessions after a detach.
- Three fresh connections produced three strays; six attaches across two
  sessions on one pooled connection produced none.

This machine held 1,264 session files, 262 of them created in a single day with
one message each, because the Manager dialled per watcher and closed on stop. The
Manager now pools connections: a stopped watcher detaches and returns its
connection, and the next watcher attaches over it. Simultaneous watchers still
need one connection each, since the bridge attaches one session per connection.

Attaching to a session that is **already live in a jcode TUI window** is refused
with `internal: Session '...' is already live but could not be shared safely with
this connection.`, and the bridge then closes the connection. That connection is
discarded rather than pooled, because handing a dead one to the next watcher
would turn one failure into several. A refusal is also remembered for 30
seconds and answered locally, because otherwise each retry dials again and pays
for another session: measured at five refused opens creating four sessions.

**Second, whenever the requested session does not exist.** attach answers with a
newly created session rather than an error, so a stale link or an old bookmark
cost one session per click, measured at five opens creating five sessions. The
Watcher already refused the mismatched reply, so the Manager never drove the
wrong session, but the new session existed on disk by then. The Manager now
confirms the id against `list_sessions` before attaching at all.

All three paths are measured by `backend/cmd/straycheck`, which reports zero
created sessions for each.

### A session open in a jcode window cannot be attached

The bridge refuses to share a session that a jcode TUI window already holds:

```
internal: Session '...' is already live but could not be shared safely with this connection.
```

It then closes the connection, so `attach_session` itself returns EOF and the
explanation arrives separately as an `error` event. Reporting the EOF told the
user "jcode could not complete the request" about a session that was working
perfectly, which is the wrong thing to say and sends them looking for a fault.

The Manager reads the error frame before giving up, maps it to `SESSION_IN_USE`,
and answers 409 rather than 502. `internal` covers unrelated conditions upstream,
so the message is the only signal available and the match is deliberately narrow.

### Telling an artefact session from real work

Sessions created by a bare attach are indistinguishable from real ones in
`list_sessions`: same status, same working directory, no title. Size does not
separate them either. Measured across 1,358 files on this machine, the smallest
genuine session is 1,358 bytes and the largest artefact is 4,577, because an
artefact still carries one system-reminder message whose size depends on how much
context jcode injected that day. Any byte threshold in that range either hides
real work or shows artefacts.

The transcript's shape does separate them. An artefact holds exactly one message,
a `display_role: "system"` reminder, with no user prompt and no assistant reply.
The Manager reads the head of each session file to decide, and caches the verdict
by modification time, so a list costs milliseconds rather than a second. An
unreadable file is reported as unknown and falls back to size, because a file that
cannot be read is not evidence that a session was never used.

Validated against every session file here: 179 real, 1,179 artefacts, with no
real session hidden and no artefact shown.

## `send_message` while a turn is running

jcode refuses it and **drops the message**. It does not queue it.

The refusal is easy to misread, because jcode acknowledges first and refuses
second, on the same connection and within the same millisecond:

```
+9.0s message_accepted
+9.0s error   internal   Already processing a message
```

The prompt never reaches the transcript. Verified repeatedly by sending while
`currentActivity` was `streaming` and finding the text absent from history long
after the turn had finished.

Two further behaviours matter for anything built on this:

- The refused connection stops receiving `turn_done` for that turn. The turn
  does end and the transcript does complete, but the frame never arrives, so
  waiting for it waits forever.
- `currentActivity` stays `streaming` on that connection indefinitely, for the
  same reason. Silence on the socket is the only trustworthy signal that the
  agent has stopped.

The Manager therefore holds a refused prompt and re-sends it once the session
has been quiet for several seconds. See `Watcher.flushQueued`.

## Provider keys (verified 2026-08-31)

`set_api_key` and `clear_api_key` had only a request tag and a reply tag in the
table above. The field names were never observed, so they were guessed at by
every reader. Verified against a live bridge, with `clear_api_key` sent only to
providers `jcode auth status --json` reported as `not_configured`:

```
-> {"req":"clear_api_key","provider":"cursor"}
<- {"ev":"credential_updated","provider":"cursor","configured":false}
```

Four things the mapping row did not say:

1. **The field is `provider`, and the key field is `api_key`.** A wrong name is
   not reported as a wrong name: `clear_api_key` with `provider_id`, or with no
   provider at all, returns the same `invalid_request` as an unsupported
   provider, because the field simply deserializes to an empty string. The key
   field was confirmed from its own validation message, `api_key must be a
   non-empty, trimmed, non-NUL single line`, without sending a key.

2. **The reply echoes `provider` as well as `configured`.** `configured` is the
   state afterwards, so it is the answer to "did the write take" rather than a
   restatement of the request.

3. **Both require a subscribed connection, despite not being session-scoped.**
   They ignore `session_id` entirely, but on a connection that has never
   attached the bridge answers:

   ```
   internal: Client must Subscribe with a working_dir before sending stateful requests
   ```

   There is no standalone subscribe request — `subscribe` and `set_working_dir`
   both answer `unknown_request` — so `create_session` is the only way into that
   state. This puts credential requests in a third category that the attachment
   table above does not have a column for: not session-scoped, yet refused on
   the Manager's never-attached control connection. `Service.withCredentialConn`
   therefore dials a connection of its own, and pays nothing for it: jcode does
   not persist a session that never received content, confirmed by creating one
   and finding it absent from both `list_sessions` and `~/.jcode`.

4. **The provider vocabulary is the bridge's own, and it is not the CLI's.** The
   bridge accepts six ids and names them differently:

   ```
   unsupported API-key provider; supported: claude-api, openai-api,
   openrouter, cursor, gemini, jcode
   ```

   `jcode auth status --json` listed 51 providers on the same machine at the
   same moment, and calls Anthropic's key provider `anthropic-api` where the
   bridge calls it `claude-api`. So a provider in the auth-status list is not
   necessarily one whose key can be set through the harness, and the two id
   spaces must not be joined on equality. Gated by the `api_key_provisioning`
   capability, which this bridge advertises.
