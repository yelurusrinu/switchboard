# Security

Jcode Manager is a privileged local developer tool. It can read prompts,
responses, tool output, and source code, and it can drive agents that modify
files and run commands. The controls below are therefore requirements, not
suggestions, and each one is covered by a test in
`backend/internal/api/server_test.go` or `backend/internal/store/store_test.go`.

## Network exposure

- Binds to `127.0.0.1:7777` by default. Never `0.0.0.0`.
- Remote access is not supported. Changing the bind address alone must not be
  treated as enabling it: that would need TLS, server registration, and secure
  credential storage first.
- The web app is served from the same origin as the API, so cross-origin requests
  are not part of normal operation.

## Authentication

Multi-user from the first commit, so no privileged endpoint is ever designed as
permanently unauthenticated.

- Bearer tokens, 32 bytes from `crypto/rand`, base64url encoded.
- **Only a SHA-256 hash is stored.** A database leak does not yield working
  credentials. Verified by a test that asserts the plaintext is absent from the
  `users` table.
- Comparison uses `crypto/subtle.ConstantTimeCompare`.
- The token is displayed once, at creation, and cannot be recovered afterwards.
- `POST /bootstrap` creates the first administrator and then refuses with `409`,
  so it cannot be used to mint an account later.

Only `/health`, `GET /bootstrap`, and `POST /bootstrap` are unauthenticated, and
only so the UI can distinguish "needs setup" from "needs login" before it holds a
token.

## Authorization

Role permissions are checked at the API boundary, not inside handlers, so a new
route cannot accidentally ship without a check. A viewer cannot send a prompt or
interrupt an agent; an operator cannot create users. See
[API.md](API.md#authentication) for the matrix.

## Browser-facing controls

- **Origin allowlist.** An unknown `Origin` is refused with `403` and is never
  echoed back in `Access-Control-Allow-Origin`. `Vary: Origin` is always set.
- **WebSocket upgrades** validate both the token and the origin *before*
  upgrading, so an unauthenticated socket can never subscribe to session content.
- **Bodies are bounded** at 2 MB, and unknown JSON fields are rejected.
- `X-Content-Type-Options: nosniff` on API responses, because agent output can
  contain anything.
- No `dangerouslySetInnerHTML` anywhere in the web app: all agent text and tool
  output renders as text nodes, so a prompt cannot inject script.
- Only the Manager's own bearer token is kept in `localStorage`. It is a Manager
  credential, not a provider credential.

## Secrets

Never stored by the Manager, in any form:

- provider API keys, OAuth tokens, passwords, cookies, credentials.

jcode owns provider credentials. The harness offers
`set_api_key` / `clear_api_key`, and if the Manager ever surfaces those it will
pass the value straight through to jcode's owner-only store without persisting it.

## Logging and diagnostics

Structured logs carry `timestamp`, `level`, `component`, `requestId`, `sessionId`,
`operation`, and `duration`. They never carry:

- prompts, responses, tool arguments, tool output, file contents, or tokens.

Verified directly: after a full session open and history read, `grep` for the
active token in the log returns nothing, and no prompt text appears.

`GET /diagnostics` is sanitized by construction. It reports versions, OS,
architecture, connection state, capabilities, and counters. It contains no
transcript content and no credentials.

Raw upstream error text is returned as `details` **only in dev mode**, because
provider errors leak JSON payloads into harness error messages. In production the
response carries a stable code and a human sentence.

## Filesystem

- Working directories are resolved to an absolute path and must exist and be a
  directory before being passed to jcode.
- The Manager never writes to a project directory.
- Read-only file access, when built, will use the harness `session_files`
  capability rather than the Manager's own filesystem access, so it stays scoped
  to what jcode already permits for that session.

## Destructive operations

The Manager deliberately cannot delete a jcode session, because protocol v1 has
no such operation. What exists is clearly distinguished:

| Action | Effect |
| --- | --- |
| Close session | Releases the Manager's connection only |
| Archive session | Hides it from the default list; transcript retained |
| Remove project | Deletes a Manager grouping; no directory, no session |
| Interrupt | Cancels the current turn; session stays available |
| Sign out | Clears the token from this browser |

`cmd/unarchive` exists so an accidental archive has a one-command undo.

## Process safety

- Closing the Manager never stops jcode.
- Closing a browser tab never stops a session.
- The Manager stops `jcode api-bridge` only if it started it.

## Telemetry

None. No external network calls are made by the Manager at all.

## Installing runtimes from the setup screen

`POST /api/v1/jcode/install/{runtime}` runs an installer on the host. That is a
real capability, so the shape of it matters more than the feature:

- The request names a runtime, never a command. The argv comes from a fixed
  table of three entries; anything else is refused before any process starts.
  No part of the request is interpolated into a command or reaches a shell.
- MANAGE_SERVER only, which is the admin role, the same gate as provider
  credentials and the harness connection.
- One install per runtime at a time, and bounded at ten minutes, so a wedged
  installer cannot hold the lock forever.
- Success is observed rather than inferred: the binary must be on PATH
  afterwards, because an installer can exit 0 having placed nothing.

There is deliberately no general "run this command" endpoint. The Manager does
run agents that execute arbitrary commands, but those are a session a user
drove; an HTTP endpoint that shells out to its own request body is a different
thing, and on a cloud instance it is the instance role that pays for it.
