# Inbox: scoping (ROADMAP I1)

Status: **v1 built** (Gmail, Slack). Decisions, 2026-09-28:

1. Reuse equal-focus's connector logic (auth, pull APIs, local storage), ported
   into the Go backend; redesign the view.
2. Just me: desktop app only.
3. Start with Gmail and Slack.
4. Quick actions plus "start an agent from this".
5. Offer "make it a task".
6. No sources are off-limits to agents for now.

## What equal-focus already does (read from its code and docs)

equal-focus (`../equal-focus`) is a Next.js + Hono + DynamoDB app whose
"Unified Inbox" is its core surface:

- **Sources live today:** Slack (DMs + @-mentions via `search.messages`, needs a
  user token), Gmail (inbox threads awaiting your reply), GitHub (review
  requests, your open PRs, mentions), Jira (assigned/mentioned tickets via
  `/search/jql`), Freshdesk. **Outlook** mail is wired through Microsoft Graph;
  **Teams**, Calendar and OneDrive are stubs.
- **One item shape** (`InboxItem` in `packages/shared/src/types.ts`): source,
  title, summary, externalId, priority, action group ("Needs Reply", "Review
  Required", "In Progress"...), status `pending | snoozed | done`, snooze time,
  user overrides, and lazily computed AI fields (summary, next steps, timeline).
- **Sync:** per-source fetchers run in parallel, dedupe by `externalId`,
  rule-classify, upsert while preserving user fields. A new `externalId` (new
  reply) reactivates a done/snoozed item. Incremental by `lastSyncAt`.
- **The rule that makes it useful:** it is "things I have not replied to", not
  "all messages". Each source has a replied-last / reacted check.
- **AI on open, not on sync:** analysis runs when an item's drawer opens, and is
  cached by content hash, so cost follows what you read.
- **Already reachable from outside:** a REST API (`GET/PATCH /api/items`,
  `GET /api/items/:id`) and an MCP server (`/api/mcp`, tools/list + tools/call,
  "inbox / standup / roadmap tools") authenticated by per-user MCP bearer
  tokens (`routes/mcp-tokens.ts`). So option A below needs no change to
  equal-focus to start.

## What an Inbox in Work Manager would be

Work Manager's job is agents. Its "needs you" today is sessions waiting on you
and open tasks. An Inbox widens "needs you" to the rest of your work, and the
distinctive part is the bridge between the two: **turn an inbox item into an
agent session** ("fix this Jira bug", "review this PR", "draft a reply to this
thread") with the item as context, and link the session back to the item.

## Options

| | A. Reuse equal-focus | B. Port the fetchers into Work Manager | C. MCP-first |
|---|---|---|---|
| How | Work Manager reads equal-focus's inbox API (it already syncs, triages, AI-summarises) | Rewrite fetchers in Go inside the Manager, own store | Ask connected MCP servers (Gmail, Slack, GitHub, Jira, Outlook) for items |
| Effort | S–M: an API client, a page, "start session from item" | L: 5+ integrations, OAuth apps, sync, dedupe, reply detection | M: one adapter shape, but reply-detection quality varies by server |
| Works offline / single user | Needs equal-focus running (cloud or local) | Yes | Yes, if the MCP servers are configured |
| Keeps one source of truth | Yes | No, two inboxes drift | Partly |
| Teams / Outlook | Outlook yes, Teams not yet (equal-focus stub) | We build them | Depends on available MCP servers |

**Proposed:** A first. equal-focus has months of source-specific rules (Slack
reply detection, Gmail replied-last, bot filtering) that are the hard part;
re-deriving them is the expensive, low-value route. Work Manager adds what
equal-focus lacks: agents acting on items. Fall back to C for users without
equal-focus.

## v1 scope (if A)

1. **Connect:** Preferences → Inbox → equal-focus URL + token (or SSO). Status
   line: connected, last sync, per-source counts.
2. **Inbox area** in the dock (it was deferred in D17 for exactly this): list
   grouped by source or action group, filters (source, priority, status),
   snooze / done that write back to equal-focus.
3. **Item drawer:** the item, equal-focus's AI summary and next steps, "Open in
   Gmail/Slack/…" link.
4. **Start a session from an item:** pick runtime + folder (repo guessed from a
   GitHub/Jira link), the item text and link go in as the first prompt. The
   session and item link to each other; finishing the session offers to mark
   the item done.
5. **Needs you badge** counts inbox items separately from tasks, never merged
   into one number.

Out of v1: replying from Work Manager, composing email, calendar, our own AI
triage.

## Questions to settle before building

1. **Source of truth:** reuse equal-focus (A), or does Work Manager need to
   stand alone (B/C)? This decides everything else.
2. **Who is it for:** only you, or everyone on a shared Manager? equal-focus is
   single-tenant with per-user OAuth; a shared server needs per-user tokens.
3. **Teams and Outlook:** how important for v1? equal-focus has Outlook mail
   only; Teams chat is a stub there too.
4. **Actions:** is "start an agent from an item" the core, or do you also want
   triage actions (reply, assign, transition) from here?
5. **Tasks vs Inbox:** should an inbox item you accept become a Work Manager
   task, or stay separate?
6. **Privacy:** agents would see email/Slack text as prompt context. Any
   sources that must never be sent to a model?
