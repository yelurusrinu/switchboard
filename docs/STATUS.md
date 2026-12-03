# Status

**Date:** 2026-08-18
**Verified against:** jcode v0.77.1, `jcode-harness-api-bridge/0.1.0`, protocol v1

This file records what actually works, tested against a live jcode, and what is
deliberately not built. It is the honest version of the PRD's scope table.

---

## Verified working

Every item below was exercised end to end by `backend/cmd/e2e` against the real
jcode on this machine, not against a mock.

### Startup and connection
- Manager starts, serves the web UI from a single 24 MB executable, no Node
  needed at runtime.
- Detects jcode, reads its version, discovers the harness socket.
- Starts `jcode api-bridge` when absent; leaves a pre-existing bridge running on
  shutdown.
- Reports server identity, protocol version, and the 8 advertised capabilities.

### Sessions
- Lists sessions (415 on this machine), with cursor pagination, filtering by
  status, project, and free text, and sorting.
- Opens a session, attaching a dedicated harness connection.
- Reads full persisted history (656 messages on the largest session tested).
- Creates a session in a validated working directory, confirmed by the agent's
  own `pwd`.
- Sends prompts and receives live streaming: `text_delta`, `tool_start`,
  `tool_done`, `token_usage`, `turn_done`.
- Interrupts a turn, archives and restores a session, renames, lists and switches
  models (505 available, never hardcoded).

### Correctness guards
- Session-mismatch detection: an unknown id returns a clean 404 instead of
  silently operating on whatever the connection had attached.
- Duplicate-create guard returns 429 on a double submission.
- Unknown event kinds are logged and ignored, never fatal. `connection_phase`,
  which the published SDK does not list, is decoded and surfaced.
- The polymorphic `output` field decodes correctly as both a string and a number.

### Organization and metadata
- Favorites, tags, notes, display names, and projects in SQLite, with a patch
  that leaves unmentioned fields alone.
- Tag normalization and deduplication.
- Projects keyed by (server, path), so the same directory on two servers stays
  distinct.

### Security
- 401 on missing and invalid tokens, for both HTTP and WebSocket.
- 403 when a role lacks the permission.
- 409 on a second bootstrap claim.
- Tokens stored only as SHA-256 hashes; verified absent from logs and the DB.
- Unknown origins refused and not echoed in CORS headers.
- Diagnostics contain no tokens, prompts, or tool output.
- Error details suppressed outside dev mode.

### Tests

**Backend:** `go test -race ./...` passes: harness protocol and client against a
mock bridge, watcher event translation and the mismatch guard, event bus fan-out
and backpressure, store migrations and metadata, and the API layer's auth,
validation, and CORS.

**Frontend:** `pnpm test` runs the frontend suite. Every web module is executed, and each
requirement is mapped to a named check with its observed result in
[WEB_TRACEABILITY.md](WEB_TRACEABILITY.md).

This took two corrections. First, an earlier version of this file claimed the
frontend was verified when nothing had ever executed it. Second, the tests written
after that covered the bugs found rather than the requirements promised, leaving
five modules (`api.ts`, `useEventSocket.ts`, `StateBadge.tsx`, `SessionList.tsx`,
`VirtualTranscript.tsx`) with no direct tests. Mapping requirements to checks
found an eighth defect.

---

## Deliberately absent, because protocol v1 does not expose it

Documented rather than worked around, per the PRD's "fail explicitly" rule.

| Feature | Why not |
| --- | --- |
| Delete a jcode session | No such operation. Archive is the only removal. |
| "Stop session" distinct from interrupt | Only `cancel` exists; offering both would be a lie. |
| Context-usage percentage | No context limit is exposed, so there is no denominator. |
| Cost | No authoritative cost data; inventing it would mislead. |
| Event replay after a gap | No event ids. The Manager refetches history instead. |
| Approval / permission prompts | This bridge does not advertise `permissions`. |
| MCP, swarm, memory, browser panels | Not exposed by the harness. |
| Server-wide event subscription | One attachment per connection; N sessions need N connections. |

## Verified in a real browser

`web/scripts/browser-check.mjs` drives headless Chromium against a running
Manager and live jcode, which is the only way to prove the things jsdom cannot:

- the app boots with no page or console errors;
- the theme stylesheet applied (a computed background colour, not the unstyled
  default that every DOM assertion would still pass);
- the sidebar has real dimensions (300x854), so the layout is not collapsed;
- the live WebSocket connects, with no lingering "Connecting" indicator;
- the New Session modal opens, which is the exact path that crashed when two
  copies of React were loaded;
- the transcript is virtualized: 15 rows mounted from a 52,427px scroll area,
  549 DOM nodes total;
- markdown renders rather than printing raw `##` and `**`;
- a real prompt streams into the DOM, and appears exactly once in history rather
  than being duplicated by the optimistic echo.

```
node scripts/browser-check.mjs            # read-only
node scripts/browser-check.mjs --write    # sends a real prompt
```

Screenshots land in `web/browser-check/`.

## Not yet built (next, in priority order)

1. **Reasoning stream display.** The backend forwards `reasoning_delta` and the
   transcript model handles it; the detail view renders it collapsed but it has
   not been exercised against a reasoning model.
2. **Session-content search** via `search_text`, and the read-only file viewer via
   `read_file`.
3. **ADRs and the remaining PRD documents.**

Done since this list was last written: the CI workflow
(`.github/workflows/ci.yml`, blocking), Codex as a third runtime, the People
screen (Settings > People) — which closed the last thing in the product that
could only be done from a terminal — and the Changes section, which reports
what a session altered on disk.

Building People turned up a lockout the API had always allowed: the last
administrator could be deleted, and an install with no administrator cannot be
repaired from inside the product, because MANAGE_USERS is admin-only and
creating an admin needs it. The rule now lives in `store.DeleteUser` inside a
transaction, so the count and the delete cannot race.

## Built since: palette, notifications, model, steer

Four items above moved from "next" to done, each with jsdom tests and a real
browser run (`web/scripts/browser-check-ux.mjs`, all checks passing against live
jcode on this machine).

- **Command palette (⌘K).** Every listed session by name, project, state, and
  model, plus the filters and actions. ⌘/ now focuses the sidebar filter, and ⌘N
  still creates a session. Verified in Chromium: the portal renders with real
  dimensions, filtering narrows the list, Escape closes it, and picking a row
  routes to `/s/<id>`.
- **Desktop notifications.** Off until the user turns them on, because a
  permission prompt on load is both rude and usually refused. Only
  `turn_completed`, `error`, and `attention` notify; the session on screen in a
  focused tab never does; a burst for one session collapses to one banner via a
  per-session tag; clicking one opens that session. A blocked or unsupported
  browser says so rather than leaving a toggle that does nothing.

  In the macOS app the browser API does not exist at all: WKWebView ships no
  Web Notification implementation, so the feature check failed and the UI could
  only ever report that notifications were blocked. The native shell supplies a
  small shim and forwards each banner to macOS.

  Two constraints are worth knowing before debugging this again, both found by
  tracing the whole path:

  - `UNUserNotificationCenter`, the modern API, refuses an ad-hoc signed bundle.
    `requestAuthorization` returns "Notifications are not allowed for this
    application" with no prompt the user could accept, and
    `getNotificationSettings` has been seen never calling back at all. The app
    therefore falls back to the deprecated `NSUserNotification`, which has no
    such requirement. A Developer ID build should use the modern path, which is
    why it is still tried first.
  - Focus and Do Not Disturb suppress banners silently, and macOS suppresses
    them anyway while the app is frontmost. Both look exactly like a broken
    integration. **View → Test Notification** exists to tell these apart.
- **Model switcher.** The model in the session header is now a control. The list
  is fetched only when the picker opens (505 models on this machine), and is
  filtered by every typed word in any order, so "sonnet 5" finds
  `anthropic/claude-sonnet-5`.
- **Steer.** `steer` had a client method and no control, so redirecting a running
  agent meant the CLI. The button appears only while a turn is in flight, since
  steering an idle session is just a message.

## Concurrency, measured

The PRD asks for 20+ concurrently active sessions. `cmd/check-concurrency`
verified 25 sessions with 4 browser clients (opened in 907ms) and 60 sessions with
8 clients (2.06s). In both runs every `open` returned the session that was asked
for, no events were dropped, and closing every session released every watcher, so
there is no connection leak per dashboard visit.

## Coverage of the Manager API

All 29 endpoints are exercised against live jcode by `cmd/e2e` (24 steps). This is
worth stating precisely because an audit found nine of them had never been called:
`steer`, `interrupt`, `acknowledge`, `close`, `restore`, `models`, `model`,
`projects`, `users`, and `diagnostics`. All nine worked, but none of them was
evidence until it ran.

Reliability and security claims are checked the same way: `cmd/check-restart`
proves a Manager restart preserves metadata and that sessions outlive it, and the
origin and loopback-bind checks in TESTING.md were run against a live server
rather than inferred from unit tests.

## Bugs found while building groups

1. **`SQLITE_BUSY` under a read-then-write transaction.** The group depth and cycle
   checks read before writing, which deadlocked against another pooled connection.
   `busy_timeout` cannot break a real deadlock, so it surfaced as an error no
   matter how long it waited. Fixed with `_txlock=immediate`, which takes the write
   lock up front. This would have hit any concurrent write, not just groups.
2. **`limit=200` silently returned 50.** The guard was
   `if limit <= 0 || limit > 200`, so a request at the documented maximum fell
   through to the default. It hid most of the folder arrangement: the sidebar showed
   1 project folder where there were 11. Limits are now clamped to a `MaxPageSize`
   of 500 rather than reset.

## Bugs found by rechecking claims rather than trusting them

Three defects survived every earlier pass because the checks that would have
caught them did not exist. Each is now covered.

1. **The bridge auto-launch path had never run.** Nine consecutive verification
   runs reused the already-running bridge (`bridgeOwned=false`), so the user's
   headline requirement was unexercised. Testing it on an isolated socket showed
   the launch works, and exposed the next two bugs.
2. **Shutdown leaked the bridge process.** `Shutdown` called
   `cmd.Process.Wait()` while the reaper goroutine also called `cmd.Wait()`. Two
   waiters on one process is a race, the second returns immediately, so Shutdown
   reported success and its kill escalation never fired. It now waits on a single
   signal from the reaper and escalates for real. Separately, the released bridge
   ignores SIGINT, so every shutdown burned the full grace period; SIGTERM stops
   it immediately.
3. **`rename_session` was broken twice over.** The client asserted a
   `session_renamed` reply, which the SDK types imply but the live bridge does not
   send (it replies `ok`), and the service routed the request over the
   never-attached control connection, so it returned `unknown_session`. Every
   rename failed with a 404. `cmd/check-scoping` then confirmed rename was the
   only operation misrouted this way.

The tool that found the last one, `cmd/verify-mapping`, exists because parts of
HARNESS_API_MAPPING.md were taken from SDK type definitions while the document
claimed to be observed evidence.

## Bugs that only rendering could find

Typechecking, the Go tests, and the API-level e2e check all passed while these
were live. They are recorded because they show what compilation does not prove.

1. **Live events never rendered.** The effect that loaded history listed `events`
   in its dependencies, so every incoming event re-ran it, replaced the transcript
   with history, and marked those events as already applied. Streaming was
   silently swallowed. Fixed by deriving the transcript from
   (history + events) instead of accumulating it, which makes the whole class of
   bookkeeping error unexpressible.
2. **Connection state was invisible.** `Badge` from `@equal-work/ui` returns
   `null` unless given `count` or `dot`, so both the "RECONNECTING" label and the
   header's socket indicator rendered nothing. The one thing that must never be
   silent was silent. Now `StatusPill`.
3. **Two copies of React.** Because `@equal-work/ui` is a local link, its
   framer-motion dependency resolved React from the library's own pnpm store.
   Any library component using a hook failed with
   `Cannot read properties of null (reading 'useContext')`, which would have
   crashed the New Session modal on first click in a real browser. Fixed by
   pinning react, react-dom, and framer-motion to one resolved path.
4. **An empty assistant bubble.** `turn_started` eagerly opened an assistant
   entry, so any turn beginning with reasoning or a tool call rendered an empty
   bubble first. Entries are now created lazily by the first delta with content.

A screenshot from the first successful browser run then showed three more, none
of which any assertion had been written for:

5. **Raw markdown.** Agents emit markdown constantly, and the transcript printed
   the literal `##` and `**`. Settled text now renders through the library's
   sanitizing `MarkdownView`; streaming text stays plain, because reformatting
   half-written markdown on every delta makes the output jump.
6. **Invented tool names.** Persisted tool messages carry output only, with no
   name (confirmed with `backend/cmd/inspect-history`), so every historical call
   was labelled "tool" as though jcode had said so. They now read "Tool result".
7. **A useless detail header.** The harness leaves `working_dir` empty in the
   attach reply, so the header showed an opaque session id and "Working directory
   not reported" while the session list already knew both. It now falls back to
   the listed values.

And one more, found only by writing a check for a requirement rather than for a
symptom:

8. **Tool-output truncation was decorative.** The output rendered only when
   expanded, and the expanded branch passed the entire string, so §103 ("do not
   render megabytes of command output") was violated precisely when it mattered: a
   200,000-character result put all 200,000 characters in the DOM. It now reveals
   4,000 characters at a time, while Copy still takes the whole body.

## Known limitations

- The vendor JS chunk is 8.6 MB because `@equal-work/ui` inlines an 8.5 MB Solar
  icon set as a side effect that consumer-side tree shaking cannot remove. It is
  split into its own cacheable chunk, so app code is 24 KB and first paint does
  not wait on it. Fixing it properly means a change in the UI library.
- `jcode version` output is captured verbatim, including its tab-separated form,
  rather than parsed into fields.
- Session "last activity" ordering uses transcript size as a proxy, because the
  harness exposes no timestamp for it.
- The web app is a single view; there is no router yet, so a session is not
  addressable by URL.
- The transcript is re-derived from the bounded event window on each render.
  Measured cost is negligible at 400 events, but it is a fold per render rather
  than an incremental update.
