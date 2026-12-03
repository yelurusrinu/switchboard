# Terminal-agent features, and where the Manager stands

What a developer expects from a terminal coding agent (Claude Code and its
neighbours), measured against what this Manager does today. Written to answer
"what else is missing", so the emphasis is on the gaps and on which of them are
actually reachable over protocol v1.

Status is one of: **have** it, **partial**, **missing**, or **blocked** by the
harness. Blocked matters as much as missing: building UI for something the
bridge never sends produces a control that can only ever fail, which is worse
than its absence. See `HARNESS_API_MAPPING.md` for what the protocol exposes.

The blocked and missing rows were checked against the capability list this
machine's bridge actually advertises, read from `/api/v1/servers`:

```
sessions, streaming, persisted_session_discovery, runtime_info,
api_key_provisioning, session_archive, session_retention, session_files,
session_fork
```

`permissions`, MCP, and plan mode are absent from it, which is what makes those
rows blocked rather than merely undone.

## Composing a prompt

| Feature | Status | Notes |
| --- | --- | --- |
| Send, multi-line entry | have | Enter sends, Shift+Enter newlines. |
| Draft kept per session | have | Survives switching away and reloading. |
| Prompt history recall | have | Up/Down at the text boundary, shell-style. |
| `/` skills | have | Typed inline or from the toolbar; ranked. |
| `@` file mentions | have | Added here. Ranked walk of the project. |
| Image paste and drop | have | Written to disk; the protocol cannot carry bytes. |
| Voice dictation | have | Local speech server; nothing leaves the machine. |
| `#` memory shorthand | missing | jcode has a memory tool; the composer has no shorthand for "remember this". |
| Paste-as-attachment for long text | missing | A 2,000-line paste goes inline and costs context that a file reference would not. |
| Queue ahead while running | have | Held client-side, released when the turn ends. |
| Force-push a queued prompt | have | Interrupts, sends, dequeues, as one unit. |

## Steering a running agent

| Feature | Status | Notes |
| --- | --- | --- |
| Interrupt the turn | have | Escape or the session menu, both confirmed first. |
| Steer without interrupting | have | "Steer now" redirects mid-turn. |
| Live tool-call stream | have | Streaming deltas, rendered per tool. |
| Progress and elapsed time | have | Only when a turn was actually observed. |
| Plan mode / read-only mode | blocked | No capability for it. |
| Permission prompts before edits | blocked | `permissions` is absent; the bridge never emits `permission_request`. Approval is TUI-side. |
| Tool allowlist and denylist | blocked | Same reason. Belongs to jcode's own config. |
| Auto-accept toggle | blocked | Nothing to accept without permission events. |

## Context and cost

| Feature | Status | Notes |
| --- | --- | --- |
| Token usage for the turn | have | Read from the session file, so a finished session still shows it. |
| Context occupancy | partial | Measured against the session's own peak, because no limit is reported. A published per-model window would make this a real percentage. |
| `/compact` | have | In the composer and the menu. |
| `/clear` | have | Confirmed; keeps the session. |
| Provider usage limits | have | Rate-limited, cached, degrades to "unavailable". |
| Per-session cost in currency | missing | Tokens are shown, money is not. Needs a price table per model. |
| Context warning before the wall | missing | Nothing says "you are close"; compaction is a decision the user has to reach unaided. |

## Sessions

| Feature | Status | Notes |
| --- | --- | --- |
| Resume a past session | have | Deep-linkable by URL, past the list cap. |
| List, search, filter | have | By state, recency, project, group, tag. |
| Groups and favourites | have | Manager-owned metadata. |
| Archive and restore | have | jcode has no deletion, so nothing pretends to delete. |
| Rename | have | |
| Fork a session | missing | No "branch from here": a wrong turn means starting over or clearing. The bridge advertises `session_fork`, so this is unbuilt UI rather than a protocol limit, which makes it far cheaper than first assumed. |
| Rewind to a message | missing | Would need history truncation the protocol does not offer. |
| Export a transcript | missing | No markdown or JSON download. |
| Sub-agent nesting | have | Read from swarm rosters, with the borrowed-entry guard. |

## Project awareness

| Feature | Status | Notes |
| --- | --- | --- |
| Skills discovery | have | User, project, and plugin, nearest wins. |
| Project memories | have | Scoped by group hints and content, not just cwd. |
| Todo plan | have | Read from jcode's own state. |
| `CLAUDE.md` / `AGENTS.md` visibility | missing | The agent reads them; the panel never shows what instructions are in force. |
| MCP server status | blocked | No MCP visibility in protocol v1. |
| Hooks | missing | jcode supports them in config; the Manager neither lists nor edits them. |
| Git status and diff | missing | The most common question after a turn ("what changed?") has no answer here. |
| Slash commands beyond skills | partial | Skills are covered; `/model` is a dialog; there is no general command surface. |

## Beyond the terminal

Things the Manager has that a terminal does not, worth keeping in view when
judging parity, because parity is not the goal:

- Many sessions watched at once, with attention and error states surfaced.
- Desktop notifications when a session needs a human.
- Works from a phone; a terminal does not.
- Multi-user with roles and permissions.
- A side panel of plan, memory, context, and limits that a TUI has no room for.

## What I would do next

Ranked by value against effort, and only things the protocol allows:

1. **Git status and diff for the working directory.** Highest value of anything
   on this list. After a turn the user wants to know what changed, and today
   they leave the Manager to find out. Pure local read, no protocol dependency.
2. **Transcript export.** Cheap, and the data is already in the client.
3. **`CLAUDE.md` / `AGENTS.md` in the panel.** Same shape as skills discovery,
   which already exists; it explains behaviour that otherwise looks arbitrary.
4. **Paste-as-attachment above a size threshold.** Directly saves context, and
   the attachment path already exists for images.
5. **Fork a session.** Promoted after reading the live capability list: the
   bridge already advertises `session_fork`, and nothing in the Manager
   references it, so the work is a button and an endpoint rather than a protocol
   negotiation. An earlier draft of this document ranked it last on the
   assumption that forking needed new protocol support.
6. **Cost estimate per session.** Needs a maintained price table, which is the
   real cost of it; the token counts are already there.
7. **Context warning.** Only honest once a real window figure exists, so it is
   ranked below the rest.

Not worth attempting until the bridge grows the capability: permissions, plan
mode, tool allowlists, MCP panels. Each would be a control that cannot work.

## A note on `find_files`

The harness advertises `session_files` (`read_file`, `find_files`,
`search_text`, `file_status`), so `@` mentions could have used `find_files`
rather than walking the directory. The walk was chosen because file listing is
session-scoped in the protocol and would need an attached connection per
request, while the Manager keeps one unattached control connection; the same
reasoning already applies to skills and memory. If the picker ever needs
content search rather than path matching, `search_text` is the right tool and
does justify the attachment.
