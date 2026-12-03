# Architecture

## The one constraint that shapes everything

The harness bridge holds **at most one attached session per connection**, and
every session-scoped request is answered only for that attachment. This is not a
design preference; it was verified against the live bridge, which rejects a
mismatched request with:

```
unknown_session: this connection is attached to `session_mouse_...`,
not `definitely-not-a-session-xyz`; attach to it first or use another connection
```

Almost every structural decision below follows from it.

## Layers

```
Browser
  │  HTTP + WebSocket, Manager domain model only
  ▼
internal/api          routing, auth, validation, CORS, event fan-out to sockets
  ▼
internal/sessions     Service (registry) + Watcher (one per open session)
  ▼
internal/harness      the only package that speaks protocol v1
  ▼
jcode api-bridge      Unix socket, NDJSON
```

`internal/store` (SQLite) and `internal/events` (bus) sit beside these and are
used by both the API and the session layer.

Nothing above `internal/harness` knows about NDJSON, socket paths, or harness
event names. Nothing below `internal/api` knows about HTTP.

## Connection topology

```
                  ┌─────────────────────┐
                  │  Service            │
                  │                     │
control ──────────┤ one connection,     │  list_sessions, peek_session,
connection        │ never attached      │  archive, restore, rename
                  └─────────────────────┘

Watcher(s1) ───── one connection, attached to s1 ──▶ events, history, send, cancel
Watcher(s2) ───── one connection, attached to s2 ──▶ ...
creator(s3) ───── one connection, owns s3's creation
```

Three kinds of connection, for three different reasons:

**Control connection.** Deliberately never attached, so its connection-independent
requests cannot be answered for the wrong session. If it drops, it is reopened
lazily on next use.

**Watcher connections.** One per opened session, because that is the only way to
receive events for more than one session at a time. A Watcher owns its
connection's lifecycle, translates harness events into normalized Manager events,
and reconnects with bounded exponential backoff capped at 30s.

**Creator connections.** `create_session` is per-connection: calling it twice on
one connection re-homes that same session to the new directory rather than
creating a second one. So each creation dials its own connection, which is then
retained for the session's lifetime.

## Why a Watcher verifies the attached id

`attach_session` with an unknown id returns `attached` describing the session
already on that connection, rather than an error. A client that trusts the reply
would stream one session's output while believing it was another's, and would
send prompts to the wrong agent. `Watcher.connect` therefore compares the
returned id to the requested one and fails with `ErrSessionMismatch`, which the
API maps to `SESSION_NOT_FOUND`.

## Event pipeline and backpressure

```
harness frame
  ▼  internal/harness: NDJSON decode, reply correlation by reply_to
Watcher.handle: translate to a Manager event type
  ▼
events.Bus.Publish: assign a sequence number, fan out
  ▼  bounded per-subscriber queue (2048), drops counted
WebSocket writer: batch on a 40ms tick, or immediately at 256 pending
  ▼
Browser: fold events into the transcript
```

Three separate bounded stages, because the failure mode to avoid is one slow
consumer stalling the whole system:

1. The harness client's event channel drops its oldest frame when full, keeping
   recency over completeness and never blocking the socket reader.
2. Each bus subscriber has its own queue and its own drop counter. A stuck
   browser tab degrades only itself.
3. The WebSocket writer batches, so a fast agent cannot force one render per
   token, while ordering within a batch is preserved.

When drops occur, the count is sent to the browser, which refetches history
rather than displaying a transcript with a gap. Protocol v1 has no replay, so
this is the only honest recovery.

## Sequence numbers are Manager-assigned

The harness supplies no event ids or sequence numbers. `events.Bus` assigns a
monotonic `seq` on publish, which gives the browser a way to apply only events it
has not already folded in, and gives the Manager a way to report gaps. These
numbers are Manager-owned and must not be mistaken for upstream ids.

## State: who owns what

| Owned by jcode | Owned by the Manager |
| --- | --- |
| Conversations and transcripts | Display names, favorites, tags, notes |
| Session and agent state | Projects, UI preferences |
| Providers, models, credentials | Users, tokens, roles |
| Tools, MCP, memory, browser | Normalized states and event names |
| Session lifetime | Session-list filtering and sorting |

The Manager stores **no transcript**. `get_history` is re-read whenever the
transcript is needed, which is what makes reconnect recovery correct by
construction rather than by careful bookkeeping.

Cached harness data is labelled `LIVE`, `CACHED`, `STALE`, or `UNKNOWN`, and the
UI shows a non-live label rather than presenting stale data as current.

## State normalization

Harness status strings are mapped to Manager states, with anything unrecognized
becoming `UNKNOWN` and displayed verbatim rather than guessed. `attached` maps to
`IDLE`, because attachment is a fact about a connection, not about agent activity.

Live activity is inferred from events (`message_accepted` → `RUNNING`,
`turn_done` → `IDLE`) because status frames alone are too coarse to drive a UI.

## Error mapping

Raw harness codes and provider strings never reach the browser as the primary
message. `sessions.MapHarnessError` maps to stable Manager codes, and
`friendlyError` produces the sentence a user reads. The raw text is kept as
`detail`, shown only in dev mode.

This matters because provider errors leak JSON into the harness `message` field:

```
error internal: Retryable stream error: {"type":"overloaded_error", ...}
```

## Process ownership

The Manager starts `jcode api-bridge` only when the socket is not accepting
connections, and tracks whether it did. On shutdown it stops only a bridge it
started. A pre-existing bridge is left running, and jcode sessions always
outlive the Manager.

## Remote support later

`Server` is a first-class entity with an id (`local` today), projects are keyed
by (server, path) rather than path alone, and every privileged endpoint is
already authenticated with role checks. Remote support will need TLS, server
registration, and secure credential storage, and must never be enabled merely by
changing the bind address.
