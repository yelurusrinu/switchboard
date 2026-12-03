# Testing

## Layers, and what each is for

| Command | Needs jcode? | What it proves |
| --- | :-: | --- |
| `pnpm test` (in `web/`) | no | Every web module executed, mapped to requirements in WEB_TRACEABILITY.md |
| `node scripts/browser-check.mjs` | yes | Real Chromium: boot, styling, layout, live WebSocket, virtualization, markdown |
| `node scripts/groups-check.mjs` | yes | Real Chromium with genuine mouse drags: nesting, session and group drags, cycle refusal, collapse persistence |
| `node scripts/backdrop-check.mjs` | yes | The page backdrop is painted, sits behind the app, swaps with the theme, and never reaches the transcript. Samples pixels, because every interesting failure here is "the rule exists but nothing is visible" |
| `node scripts/deeplink-check.mjs` | yes | A pasted `/s/<id>` URL resolves for a session outside the first page. Needs a database with more than `MaxPageSize` sessions, and says so rather than passing when it cannot find one |
| `node scripts/session-fields-check.mjs` | yes | `stateSource`, `updatedAt`, `coordinator` and `agentLabel` survive the HTTP boundary and reach the browser. The Go and jsdom suites both assert on these and neither crosses that boundary: renaming the wire tag leaves both green and the field arrives undefined |
| `go test ./...` | no | Protocol decoding, event translation, state and error mapping, storage, auth, validation |
| `go test -race ./...` | no | The bus and watchers are safe under concurrent browsers and events |
| `go run ./cmd/probe` | yes | The harness still behaves as `HARNESS_API_MAPPING.md` claims |
| `go run ./cmd/e2e` | yes | The real HTTP and WebSocket API works end to end, read-only |
| `go run ./cmd/e2e -write` | yes | A full turn streams: create, prompt, deltas, usage, history |

## Unit tests run without jcode

This is deliberate and required: the Manager must be testable on a machine with
no agent running. `internal/harness/client_test.go` and
`internal/sessions/watcher_test.go` each start a mock bridge over a real Unix
socket that speaks NDJSON with `reply_to` correlation, so the full client path,
including handshake, correlation, and event streaming, is exercised for real
rather than stubbed.

The mock lets a test simulate what a live jcode cannot be asked to do on demand:

- a server that attaches the wrong session,
- a tool that fails,
- a provider error containing raw JSON,
- a request that never gets a reply,
- a socket that is not there.

## The tests that matter most

**`TestWatcherRejectsAttachToADifferentSession`.** The harness answers
`attach_session` for an unknown id by describing whatever is already attached. If
the Manager trusted that, it would stream one agent's output while labelling it
another's, and send prompts to the wrong agent. This test is the guard.

**`TestOutputFieldIsPolymorphic`.** `output` is a string in `tool_done` and a
number in `token_usage`. A single struct field cannot hold both, and the failure
is silent: one decodes as a zero value.

**`TestSlowSubscriberIsDroppedNotBlocking`** and
**`TestCloseIsIdempotentAndRemovesSubscriber`.** One stuck browser tab must not
stall the harness reader or crash the process. The second of these found a real
panic: `Publish` could send on a channel that `Close` had already closed, which
would take down every session when a tab closed mid-burst.

**`TestPatchOnlyChangesSuppliedFields`.** The UI sends only what the user edited,
so a notes edit must not silently clear their tags.

**`TestPrivilegedEndpointsRequireAToken`** and
**`TestRolePermissionsAreEnforcedAtTheBoundary`.** Every route that reads or drives
agents is authenticated and role-checked.

## Endpoint coverage

`cmd/e2e` covers all 29 Manager endpoints in 24 steps. It grew from 16 steps after
an audit found nine endpoints that had never been called against live jcode:
`steer`, `interrupt`, `acknowledge`, `close`, `restore`, `models`, `model`,
`projects` (create/list/delete), `users` (create/delete), and `diagnostics`.

Notable results from that first real run: 504 models reported by the live server,
a model switch and restore both accepted, a viewer account confirmed able to read
but not send (403), and diagnostics confirmed to contain neither the bearer token
nor any transcript content.

## Concurrency

The PRD asks for 20+ concurrently active sessions, and the Manager opens one
harness connection per watched session, so this is the claim most likely to break
quietly. `cmd/check-concurrency` opens N sessions at once, verifies each `open`
returned the session that was asked for (the cross-wiring failure mode), confirms
the backend really holds N watchers, attaches several browser clients, polls while
they stream, and then checks that closing every session releases every watcher.

Observed against live jcode:

| Sessions | Browser clients | Result |
| --- | --- | --- |
| 25 | 4 | all opened in 907ms, 0 wrong session, 0 dropped events, 0 watchers leaked |
| 60 | 8 | all opened in 2.06s, 0 wrong session, 0 dropped events, 0 watchers leaked |

60 is three times the stated requirement. It opens existing sessions read-only and
sends no prompts, so it costs no provider quota.

## Drag-and-drop

jsdom dispatches drag events but performs no real drag, so it cannot prove a row is
actually draggable, that Chromium's own DataTransfer carries the payload, or that a
drop lands on the element under the pointer. `scripts/groups-check.mjs` moves the
mouse through CDP in steps, because a single jump is often not recognized as a drag.

It is idempotent: it deletes the groups it created previously and expands whatever
it left collapsed, so a second run does not fail on its own leftovers. That
mattered immediately, the first re-run failed for exactly that reason.

**The Go binary embeds the web assets.** `pnpm build` alone changes nothing a
running server serves, so the binary must be rebuilt and restarted or this check
silently tests a stale frontend. That cost a long debugging detour: a fix was
verified as broken several times while the server kept serving the previous bundle.
Compare the served asset hash against `backend/internal/web/dist/` when a change
appears to have no effect.

## Reliability

`cmd/check-restart` starts its own Manager on a scratch database, writes metadata,
creates a session, sends a prompt, stops the Manager, restarts it against the same
database, and verifies that the pre-restart token still authenticates, the metadata
survived, and the transcript is unchanged. That last point is the architecture
working as intended: jcode owned the transcript all along, so the Manager has
nothing to lose.

## Security, checked against a running server

Unit tests cover origin and auth logic, but the live checks matter too:

| Check | Observed |
| --- | --- |
| Hostile `Origin` on an API request | 403, and no `Access-Control-Allow-Origin` echoed |
| Allowed origin | 200 |
| No origin (curl, same-origin) | 200 |
| Hostile `Origin` on a WebSocket upgrade | 403, before the upgrade completes |
| Reachable from the LAN address | Connection refused: the bind is genuinely loopback-only |

## Running the acceptance check

Start a Manager on a scratch database so bootstrap can run from zero:

```bash
go build -o /tmp/jcode-manager ./cmd/server
/tmp/jcode-manager -addr 127.0.0.1:7788 -db /tmp/jcm-test.db &

go run ./cmd/e2e -base http://127.0.0.1:7788           # read-only
go run ./cmd/e2e -base http://127.0.0.1:7788 -write    # includes a live turn
```

If the database already has an account, pass an existing token:

```bash
JCM_TOKEN=<token> go run ./cmd/e2e
```

`-write` creates a session in a temporary directory, sends one prompt, watches
the stream to `turn_completed`, reads the persisted history back, then archives
the scratch session. It never touches an existing session.

### What a passing `-write` run looks like

```
created session_spider_… in /…/jcm-e2e-2938177001
immediate duplicate create returned 429 (429 means the guard works)
prompt accepted with 202
  connection_phase {"phase":"sending request"}
  connection_phase {"phase":"waiting for response"}
  connection_phase {"phase":"streaming"}
  usage.updated {"input":222,"output":13,"cacheReadInput":34380}
event types seen: map[session.text_delta:2 session.turn_completed:1 …]
assistant text: "E2E_STREAM_OK"
history: 2 messages
```

## Verification tools

| Command | What it settles |
| --- | --- |
| `cmd/probe`, `probe2`, `probe3` | transport, capabilities, attachment and create semantics |
| `cmd/verify-mapping` | that every reply tag in HARNESS_API_MAPPING.md matches the live bridge |
| `cmd/check-scoping` | which requests need an attached connection |
| `cmd/inspect-history` | the shape of persisted tool messages |
| `cmd/check-restart` | that a Manager restart preserves metadata and that jcode sessions outlive it |
| `cmd/check-concurrency` | many sessions open at once, each with its own harness connection, plus several browser clients |
| `cmd/unarchive` | undo for an accidental archive |

`verify-mapping` and `check-scoping` were written after a recheck found that parts
of the mapping came from SDK types rather than observation. Between them they found
that `rename_session` replies `ok` rather than `session_renamed`, and that it needs
an attached connection, which together meant the rename endpoint returned 404 for
every session.

Both create a scratch session in a temporary directory and archive it afterwards.
Neither touches an existing session.

## Probes are for verification, not for CI

`cmd/probe` is read-only and safe. `cmd/probe -write`, `probe2`, and `probe3`
create sessions and should be run deliberately, not automatically.

A caution learned the hard way: an early probe assumed `create_session` made a new
session, when it is per-connection, so it wrote into and archived two of the
user's real sessions. `cmd/unarchive` restored them, and the probes now check
whether a session pre-existed before touching it. Anything that mutates must
prove it owns the thing it is mutating.

## Failure cases covered

Missing socket, missing jcode binary, unknown request, unknown session, attach
mismatch, undecodable frame, unknown event kind, request timeout, connection loss
mid-request, dropped events, huge tool output, invalid working directory, file
supplied where a directory is required, malformed JSON, unknown JSON fields,
missing token, invalid token, insufficient role, unknown origin, double bootstrap,
duplicate create, and deleting your own account.

## Frontend tests: why they render rather than typecheck

`pnpm test` renders the app in jsdom. These tests exist because typechecking proved
nothing about behaviour: the frontend compiled cleanly, the backend e2e check
passed, and the UI was still broken in four separate ways. See
[STATUS.md](STATUS.md#bugs-that-only-rendering-could-find) for the list.

Every requirement and public interface is mapped to a named check in
[WEB_TRACEABILITY.md](WEB_TRACEABILITY.md), with the observed result. That mapping
exists because the first round of frontend tests was written to cover the bugs
found rather than the requirements promised, which left `lib/api.ts`,
`lib/useEventSocket.ts`, `components/StateBadge.tsx`, `components/SessionList.tsx`,
and `components/VirtualTranscript.tsx` with no direct tests at all. Filling those
gaps found another real defect (see below).

The layers are:

- `src/lib/transcript.test.ts` (26): the pure reducer. Streaming folds, tool
  lifecycle including concurrent calls, interleaving of text and tools, unknown
  event types, and missing payloads.
- `src/components/SessionDetail.test.tsx` (12): the detail pane rendered for real.
  History display, sending a prompt, Enter versus Shift+Enter, collapsed tool
  output, the interrupt control appearing only while running, a labelled stale
  connection, and a failure state with a retry.
- `src/components/transcript-regressions.test.tsx` (5): one test per bug found by
  rendering, so none can return quietly.
- `src/App.test.tsx` (12): the shell. First-run bootstrap, sign-in, a rejected
  token, an unreachable backend, the attention counter, an unmapped upstream
  status shown verbatim, and socket subscription.
- `src/lib/api.test.ts` (34): the API client as a contract. Every method's verb,
  path, and body checked against docs/API.md, plus error-envelope decoding, query
  serialization, opaque-id encoding, and that only the Manager token is persisted.
- `src/lib/useEventSocket.test.ts` (14): live behaviour against a controllable
  fake socket. Subscription on open, ordered batches, gap reporting, malformed
  frames, bounded backoff measured rather than assumed, and no retry after unmount.
- `src/components/StateBadge.test.tsx` (14): every state produces a distinct word,
  and an unmapped upstream status is shown verbatim.
- `src/components/SessionList.test.tsx` (9): row content, attention marking,
  keyboard reachability, 60 rows, load-more, loading and empty states.
- `src/components/VirtualTranscript.test.tsx` (8): a bounded window of mounted
  rows, a full-length scroll area, and `aria-live="off"`.

### An eighth bug, found by mapping requirements to checks

Tool output truncation was decorative. The output only rendered when expanded, and
the expanded branch passed the *entire* string, so `§103` ("do not render megabytes
of command output") was violated exactly when it mattered. A 200,000-character
result put all 200,000 characters in the DOM. It now reveals 4,000 characters at a
time with a Show more control, while Copy still takes the whole body.

## The real-browser check

jsdom does no layout and has no WebSocket, so it cannot see an unstyled page, a
collapsed pane, a virtualizer that mounts nothing, or a socket that never
connects. `web/scripts/browser-check.mjs` drives headless Chromium against a
running Manager and live jcode to cover exactly that gap.

```bash
# with a Manager running on :7788 and a fresh database
node scripts/browser-check.mjs --write
```

It asserts a computed background colour (an unstyled page still passes every DOM
query), real element dimensions, a bounded number of mounted transcript rows, no
raw markdown markers, a streamed reply reaching the DOM, and zero page or console
errors. Screenshots land in `web/browser-check/`, and reading one is what
revealed the raw-markdown, invented-tool-name, and empty-header defects that no
assertion had been written for.

Two test-harness notes, both of which would otherwise produce false passes:

- jsdom's `localStorage` has no working methods, and the app guards storage in
  `try/catch`, so every test would silently take the "no token" path.
- jsdom reports every element as zero-sized, so the virtualizer would mount no
  rows and every transcript assertion would fail for a reason that does not exist
  in a browser. `src/test/setup.ts` supplies plausible geometry.

## Not yet covered
- The bridge supervisor is covered by `internal/harness/supervisor_test.go`, which
  starts a fake bridge over a real Unix socket: launch when absent, no launch when
  present, shutdown that confirms exit, kill escalation for a process that ignores
  SIGTERM, and never stopping a bridge the Manager did not start.
- No test asserts behaviour across a mid-turn jcode restart. The reconnect path is
  unit-tested via a closed mock connection, not against a real restart.
- Sustained multi-hour load is untested; `cmd/check-concurrency` holds for seconds,
  not hours.
- The browser check runs in Chromium only, and is not part of CI because it needs
  both a Manager and a live jcode.
