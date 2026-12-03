# Manager API

Base path `/api/v1`. JSON throughout. Served from the same origin as the web app
in production.

## Authentication

Bearer token in the `Authorization` header:

```
Authorization: Bearer <token>
```

The WebSocket endpoint accepts `?token=` instead, because a browser cannot set
headers on a WebSocket upgrade. That is the only place a token appears in a URL.

Roles and permissions:

| Permission | admin | operator | viewer |
| --- | :-: | :-: | :-: |
| `READ_SERVER`, `READ_SESSION` | ✓ | ✓ | ✓ |
| `SEND_MESSAGE`, `INTERRUPT_SESSION` | ✓ | ✓ | |
| `ARCHIVE_SESSION`, `MANAGE_PROJECT`, `MANAGE_METADATA` | ✓ | ✓ | |
| `MANAGE_SERVER`, `MANAGE_SETTINGS`, `MANAGE_USERS` | ✓ | | |

## Errors

Every failure returns the same envelope:

```json
{
  "error": {
    "code": "SESSION_NOT_FOUND",
    "message": "This session is no longer available on the jcode server.",
    "requestId": "req_hy_CnGxRa-oS",
    "retryable": false
  }
}
```

`code` is stable and safe to branch on. `message` is user-facing prose. `details`
appears only in dev mode and carries the raw upstream text. `X-Request-Id` is set
on every response, including successes.

Codes: `JCODE_NOT_INSTALLED`, `HARNESS_API_UNSUPPORTED`, `SERVER_NOT_FOUND`,
`SERVER_CONNECTION_FAILED`, `SESSION_NOT_FOUND`, `SESSION_BUSY`,
`OPERATION_REJECTED`, `PERMISSION_DENIED`, `INVALID_INPUT`, `TIMEOUT`,
`PROTOCOL_ERROR`, `FILESYSTEM_ERROR`, `DATABASE_ERROR`,
`UNSUPPORTED_CAPABILITY`, `UNKNOWN`.

## Unauthenticated endpoints

Three, and only three, so onboarding can run before a token exists.

### `GET /health`
```json
{ "status": "ok", "version": "0.1.0-dev" }
```

### `GET /bootstrap`
Whether an account exists, so the UI can tell "needs setup" from "needs login".
```json
{ "initialized": false, "version": "0.1.0-dev" }
```

### `POST /bootstrap`
Creates the first administrator. Works only while no user exists; returns `409`
afterwards, so it cannot be used to add accounts later. The token is returned
once and only its hash is stored.

```json
{ "name": "your name" }
→ 201 { "user": { "id": "usr_…", "name": "…", "role": "admin" }, "token": "…" }
```

## Server

### `GET /servers` → `READ_SERVER`
```json
{ "items": [{
  "id": "local",
  "server": "jcode-harness-api-bridge/0.1.0",
  "jcodeVersion": "…",
  "socketPath": "/…/jcode-api.sock",
  "protocolVersion": 1,
  "capabilities": ["sessions", "streaming", "…"],
  "connectionState": "CONNECTED",
  "bridgeOwned": false,
  "sessionCount": 415
}] }
```

`bridgeOwned` is whether the Manager started the bridge, and therefore whether it
will stop it on shutdown.

### `GET /diagnostics` → `READ_SERVER`
Manager build and runtime info, server state, and harness capabilities.
Sanitized: no tokens, prompts, or tool output.

## Sessions

### `GET /sessions` → `READ_SESSION`

Query parameters: `status` (a Manager state, or `ATTENTION`), `project`, `q`,
`tag`, `favorite=true`, `sort` (`name`, `project`, `status`, `size`; default is
recent activity), `includeArchived=true`, `includeHidden=true`, `limit`
(default 50, max 200), `cursor`.

```json
{
  "items": [{
    "sessionId": "session_turkey_…",
    "serverId": "local",
    "title": "",
    "displayName": "My rename",
    "workingDir": "/Users/…/project",
    "project": "project",
  "groupId": "grp_…",
    "state": "IDLE",
    "rawStatus": "idle",
    "transcriptBytes": 11049534,
    "archived": false,
    "watched": false,
    "provider": "Claude",
    "model": "claude-sonnet-5",
    "currentActivity": "bash",
    "attention": ["completed"],
    "usage": { "input": 222, "output": 13, "cacheReadInput": 34380 },
    "freshness": "LIVE"
  }],
  "nextCursor": 50,
  "hasMore": true,
  "total": 415
}
```

`rawStatus` is the upstream string, kept so an unmapped jcode status is visible
rather than hidden behind `UNKNOWN`. `freshness` is `LIVE` only while the
watcher's connection is up.

### `POST /sessions` → `SEND_MESSAGE`

```json
{ "workingDir": "/absolute/path", "prompt": "optional first prompt" }
→ 201 <session summary>
```

The directory must exist and be a directory. A repeat within 3 seconds for the
same directory returns `429`, because protocol v1 has no idempotency keys and a
double-clicked button must not create two sessions.

### `GET /sessions/{id}` → `READ_SESSION`
Returns `{ "snapshot": …, "watched": true }` for an open session, or
`{ "summary": …, "watched": false }` otherwise. Reading does not force an attach.

### `POST /sessions/{id}/open` → `READ_SESSION`
Attaches a connection and starts streaming. Returns a snapshot. Idempotent.

### `POST /sessions/{id}/close` → `READ_SESSION`
Releases the Manager's connection. **Does not stop the jcode session.**

### `GET /sessions/{id}/history` → `READ_SESSION`
The authoritative transcript, re-read from jcode. Opens the session if needed,
since history requires an attachment.

```json
{ "sessionId": "…", "messages": [{ "role": "user", "content": "…" }], "freshness": "LIVE" }
```

Roles are `user`, `assistant`, `tool`, and `system`.

### `POST /sessions/{id}/message` → `SEND_MESSAGE`
```json
{ "content": "your prompt" }
→ 202 { "accepted": true, "sessionId": "…" }
```

`202`, not `200`: the harness does not reply to `send_message` at the request
level. It acknowledges with a `message_accepted` event, so the caller watches the
WebSocket for `session.turn_started`.

### `POST /sessions/{id}/steer` → `SEND_MESSAGE`
```json
{ "content": "…", "urgent": false }
```
A soft interrupt that steers a running turn. Deliberately distinct from
`/message`: jcode's queue semantics are not the same as a chat queue.

### `POST /sessions/{id}/interrupt` → `INTERRUPT_SESSION`
Cancels the current turn. The session stays available. There is no separate
"stop session" operation in protocol v1, so none is offered.

### `POST /sessions/{id}/compact` → `SEND_MESSAGE`
Asks jcode to summarise the transcript so far, freeing context without losing
the thread. Acceptance only: the reply is `{"accepted": true}` and the summary
arrives later as a `session.compacted` event.

jcode refuses when there is too little to compact, and the reason it gives is
forwarded verbatim rather than flattened into "invalid request", because the
reason is what tells the user what to do:

```json
{ "error": { "code": "OPERATION_REJECTED",
  "message": "jcode cannot compact this session yet: Not enough messages to compact (need more than 10, have 7)." } }
```

Observed refusals include too few messages and context usage below jcode's
threshold. Both are normal states, not faults.

### `POST /sessions/{id}/clear` → `ARCHIVE_SESSION`
Discards the transcript and keeps the session. Destructive and not undoable, so
it takes the archive permission rather than the ordinary send permission, and
the UI confirms first. Distinct from archive: this throws away the conversation
and keeps the session, archive keeps the conversation and hides the session.

### `POST /sessions/{id}/acknowledge` → `READ_SESSION`
Clears attention flags, which otherwise persist until resolved.

### `POST /sessions/{id}/archive` and `/restore` → `ARCHIVE_SESSION`
Archive hides a session from the default list. **No transcript is deleted, and
protocol v1 exposes no session deletion at all.**

### `POST /sessions/{id}/rename` → `MANAGE_METADATA`
Sets the jcode-side title. An empty title restores the generated one.

### `GET /sessions/{id}/models` and `POST /sessions/{id}/model`
The live catalog from jcode, never a hardcoded list.

### `GET /sessions/{id}/git` → `READ_SESSION`
What the session changed on disk. A directory that is not a repository answers
`{"repository": false}` rather than failing: sessions run in `/tmp` as often as
in a checkout.

### `GET /sessions/{id}/git/diff?path=&staged=` → `READ_SESSION`
The diff for one file, fetched only when asked for. A status is small and a
diff is not.

### `GET /sessions/{id}/search?q=&path=&limit=` → `READ_SESSION`
Find text in the session's working directory. `q` is required; `path` scopes
the walk to a subdirectory and defaults to the whole directory; `limit`
defaults to 200 and is capped there.

jcode only. Claude Code and Codex run as subprocesses with no bridge to ask,
and answer `501 UNSUPPORTED_CAPABILITY` rather than an empty result, which
would claim their directories hold no matches rather than that nobody looked.

An empty `q` is refused here as `400 INVALID_INPUT` rather than forwarded: the
bridge answers it with "query must not be empty", which surfaces as "jcode
rejected the request as invalid" and reads like a Manager bug rather than an
empty search box.

```json
{ "matches": [{
    "path": "web/src/components/SessionDetail.tsx",
    "line": 1435, "column": 21,
    "preview": "    const ordered = orderReasoningBeforeAnswers(["
  }],
  "query": "orderReasoningBeforeAnswers" }
```

### `GET /sessions/{id}/file?path=` → `READ_SESSION`
Read one file from the session's working directory, read-only. Capped at 512
KiB, because the viewer renders one row per line and a large file is not
merely a large response but tens of thousands of DOM nodes.

`truncated` reports whether the cap applied, and `size` is the file's real
size regardless, so a partial read is visibly partial rather than a quietly
incomplete file.

A path containing `..` is refused by the bridge itself (`400`); the Manager
does not re-check it, so there is one rule rather than two that can disagree.
A file that is simply absent is `404 FILESYSTEM_ERROR` rather than `400`: the
request was well formed, and it is not `SESSION_NOT_FOUND` because the session
is fine.

```json
{ "path": "README.md", "content": "# Work Manager\n…", "size": 18072, "truncated": false }
```

### `GET /sessions/{id}/skills` → `READ_SESSION`
The skills this session can be asked to run, for the composer's picker and its
`/` autocomplete.

Protocol v1 does not list skills, so the Manager reads them from disk in the
same order jcode resolves them, nearest first: the session's project
(`.claude/skills`, `.jcode/skills`), then the user (`~/.jcode/skills`,
`~/.claude/skills`), then installed plugins. A name defined twice is reported
once, from the nearest source, because that is the one that will actually run.

```json
{ "items": [{
  "name": "daily-standup",
  "description": "Generate a standup summary…",
  "source": "user",
  "path": "/Users/…/.claude/skills/daily-standup/SKILL.md"
}] }
```

Read-only and best effort, like todos and memory: no skills is an empty list,
never an error.

## Metadata

`GET` and `PATCH /sessions/{id}/metadata`. Manager-owned and never authoritative
over jcode state. A `PATCH` changes only the fields present:

```json
{ "displayName": "…", "favorite": true, "hidden": false,
  "notes": "…", "tags": ["backend"], "viewed": true }
```

Tags are lowercased, trimmed, and deduplicated. Supplying `tags` replaces the set.

## Groups

A user-arranged hierarchy for organizing sessions. Groups nest to any depth, a
session belongs to at most one group, and everything here is Manager-owned: no
endpoint touches a jcode session.

### `GET /groups` → `READ_SERVER`

The full tree. Each group carries its children and the ids of its sessions.

```json
{ "items": [{
  "id": "grp_…",
  "serverId": "local",
  "parentId": null,
  "name": "Work",
  "position": 0,
  "collapsed": false,
  "createdAt": "…",
  "updatedAt": "…",
  "children": [{ "id": "grp_…", "parentId": "grp_…", "name": "Backend", "children": [] }],
  "sessionIds": ["session_…"]
}] }
```

### `POST /groups` → `MANAGE_METADATA`
```json
{ "name": "Backend", "parentId": "grp_… or null" }
```
A null or empty `parentId` creates a top-level group. Nesting is capped at 10
levels, and exceeding it returns `OPERATION_REJECTED`.

### `PATCH /groups/{id}` → `MANAGE_METADATA`
`{ "name": "…", "color": "…", "collapsed": true }`. Only supplied fields change,
so collapsing a group does not clear its name.

### `POST /groups/{id}/move` → `MANAGE_METADATA`
```json
{ "parentId": "grp_… or null", "position": 0 }
```
Renests a group; a null parent moves it to the top level. **A move that would make
a group its own ancestor is refused** with `OPERATION_REJECTED` and the message
"A group cannot be moved inside itself", because the resulting cycle would detach
the subtree and make it unreachable. A move whose subtree would exceed the depth
limit is refused the same way.

### `POST /groups/reorder` → `MANAGE_METADATA`
`{ "orderedIds": ["grp_a", "grp_b"] }`. Sets sibling order in one transaction.

### `DELETE /groups/{id}` → `MANAGE_METADATA`

Deletes the group and, by cascade, its whole subtree and their memberships.
Sessions in those groups become ungrouped. **No jcode session is deleted**, and the
response says so.

### `POST /sessions/{id}/group` → `MANAGE_METADATA`
```json
{ "groupId": "grp_… or empty string" }
```
Moves a session into a group. An empty `groupId` removes it from every group. A
session belongs to at most one group, so this replaces rather than adds.

Session summaries carry `groupId`, and `GET /sessions` accepts `groupId=` and
`ungrouped=true` filters.

## Projects

`GET /projects`, `POST /projects` (`{ "path": "…", "name": "…" }`),
`DELETE /projects/{id}`. Deleting removes only the Manager grouping: no directory
and no jcode session is touched.

## Users

`GET /users`, `POST /users` (`{ "name": "…", "role": "operator" }`),
`DELETE /users/{id}`, all requiring `MANAGE_USERS`. Creating returns the token
once. You cannot delete your own account.

## WebSocket `/ws`

Connect with `?token=…`. Origin is validated against the allowlist.

First frame:
```json
{ "type": "ready", "user": "…", "role": "admin", "capabilities": ["sessions", "…"] }
```

Client commands: `{"type":"subscribe_all"}`,
`{"type":"subscribe_sessions","sessions":["id"]}`, `{"type":"ping"}`.

Server frames are batched:
```json
{ "type": "events", "dropped": 0, "events": [{
  "type": "session.text_delta",
  "seq": 41,
  "timestamp": "2026-08-18T07:47:20Z",
  "sessionId": "session_…",
  "payload": { "text": "Hel" }
}] }
```

`seq` is Manager-assigned; the harness has no event ids. A non-zero `dropped`
means events were lost for this client and **the client must refetch history**,
because protocol v1 cannot replay.

### Event types

| Type | Payload |
| --- | --- |
| `server.connected` | `{ server, capabilities }` or `{ rehydrateRequired }` |
| `server.disconnected` | — |
| `server.reconnecting` | `{ retryInMs }` |
| `session.created` | session summary |
| `session.updated` | snapshot |
| `session.status_changed` | `{ state, rawStatus }` |
| `session.turn_started` | — |
| `session.text_delta` | `{ text }` (append) |
| `session.reasoning_delta` | `{ text }` (append) |
| `session.reasoning_done` | `{ durationSecs }` |
| `session.turn_completed` | — |
| `tool.started` / `tool.execution` | `{ callId, name }` |
| `tool.input` | `{ callId, delta }` |
| `tool.completed` | `{ callId, name, output }` |
| `tool.failed` | `{ callId, name, output, error }` |
| `usage.updated` | `{ input, output, cacheReadInput }` |
| `session.connection_phase` | `{ phase }` |
| `session.background_progress` | `{ taskId, label, percent, summary, done }` |
| `session.compacted` | `{ message }` |
| `session.attention` | `{ reason }` |
| `session.error` | `{ code, message, detail }` |

`session.connection_phase` carries provider-level progress such as
`"retrying (2/3)"`. It is the only signal distinguishing a retrying provider from
a thinking agent, so a text-less period must not be treated as a dead agent.

Clients must tolerate unknown event types: the harness may add events at any time
within protocol v1.
