# Roadmap

The product is **Dispatch** (B2B2C first, B2C later, no personal data on our
servers): see [`docs/PRODUCT.md`](PRODUCT.md) for who it is for, the data
boundary, roles, policy, plans and the build order this roadmap now follows.

What we want to add to Work Manager, in the order we intend to build it, with
the decisions already made and the questions still open. Written before
building, so the design can be argued about on paper first.

Each item has an **ID** (for commits and discussion), a **size** (S = under a
day, M = 1–3 days, L = a week or more), and a **status**:
`proposed` → `agreed` → `in progress` → `shipped`.

Last updated: 2026-09-29 (I1 v1.2 shipped; I2 triage agent proposed).

---

## Already shipped (for context)

Recent work that the items below build on, so they are not proposed again:

| Shipped | Commit |
|---|---|
| Typing performance: memoised transcript/icons, uncontrolled composer, no per-frame repaint (CSS spinners, solid sidebar) | `165bd3a`, `87d62ac`, `cca63ad`, `104de3a` |
| Prev/next session buttons beside the traffic lights, ⌘[ / ⌘] | `1ba338f` |
| AGENTS.md / CLAUDE.md in the side panel | `7689ec5` |
| Transcript export (Markdown, JSON); long paste attached as a file | `ff76f26` |
| Terminal runtime, kernel-confined to the user's workspace (ADR 013) | `4e89e41` |

---

## Phase 0 — The dock and areas

### N1. A dock at the bottom of the left bar, switching areas — M — `shipped`

The app becomes a few **areas**, and a dock at the bottom of the left bar
switches between them. Each area owns both the left bar and the main panel,
and keeps its own state while you are elsewhere (Slack's rail, VS Code's
activity bar). Switching to Tasks and back leaves your session tabs exactly
as they were.

**Look (decided):** the macOS-style dock from `@equal-work/ui`
(`Dock`, `DockSlot`, `DockSeparator`): rounded glass bar, icon slots, a
glowing active dot that slides between slots, and a tooltip label on hover.
The library's `Dock` is vertical today; it needs a **horizontal variant**
for the bottom of the sidebar (`orientation="horizontal"`: row layout, dot
under the active slot, tooltip above). Added in the library, not forked here,
so the other Equal apps get it too.

**Areas (decided):**

| Dock item | Who | Left bar | Main panel |
|---|---|---|---|
| **Sessions** | everyone | today's session list, groups, projects | session tabs (T1) and Home |
| **Tasks** | everyone | projects → sessions, saved filters | the task list (X1) |
| **Library** | everyone | Templates · Skills · Memory | the selected item, editable |
| **Admin** | admin, super admin | Runtimes · Workspace · Sandbox · Server | the chosen section |
| **People** | super admin only | Users · Teams | the selected user or team |

A `DockSeparator` sits between the everyday areas and the admin ones.

**Behaviour:**

- Tooltips carry the name; slots carry **badges**: open-task count on Tasks.
- Keyboard: **⌘⌥1–5** switch areas, distinct from ⌘1–9 for tabs within
  Sessions.
- The **last area** is restored on launch. URLs are area-scoped:
  `/s/<id>`, `/tasks`, `/library/templates/<id>`, `/admin/<section>`,
  `/people/<id>`, so deep links still land in the right place.
- The **top row** keeps the traffic lights, prev/next, search (⌘K), the bell,
  and the avatar. The bell stays until Inbox is designed (see below).
- **Phone:** the dock becomes a bottom tab bar across the screen.
- An area whose data is not loaded yet is simply
  absent from the dock, not disabled.

**Deferred:** an **Inbox** area (notifications, needs-you, assignments) was
discussed; the owner has further thoughts on it, so it is not in this cut.
Other candidates discussed and not added: Projects, Automations, Activity,
Usage, System. Revisit as the related features land.

**Open questions:**

34. Does the dock stay visible when the left bar is **collapsed**? *Proposed:*
    yes, collapsing turns the left bar into just the dock, vertical (the
    library's current orientation).
35. Should **Sessions' Home** (overview) remain the landing page, or should the
    app open in the last area? *Proposed:* last area; Home is the first tab
    within Sessions.

### N2. Preferences for everyone; Admin for admins — S — `shipped`

Settings is split by who it is for, replacing the single Settings modal:

- **Preferences** (every user), from the **avatar menu**, opening as a panel
  in the current area: Account (name, email, tokens, sign out), Appearance,
  Notifications, Composer (dictation, Enter behaviour). This is where the
  old "Preferences" and "Account settings" merge (was T6).
- **Admin** (admin and super admin), a dock area: Runtimes (jcode, Claude
  Code, Codex, Terminal: install/login state), Workspace root, Sandbox status,
  Server (version, origins, logs).
- **People** (super admin only), a dock area: users and roles, teams and
  their projects. Moves out of Settings > People.
- The Settings modal is removed. Confirmations stay as dialogs.

**Open question:**

36. Preferences as a **panel over the current area** or as its own page?
    *Proposed:* a right-side sheet over the current area, since it is quick
    changes; nothing in it needs to sit beside other work.

### N3. Library — M — `in progress` (Skills and Memory shipped; Templates with S4)

Skills and Memory are grouped by folder and paginated per folder (20 a page,
server-side filter): skills by install folder (yours first, then plugins),
memory by the project folder each store belongs to. Store folders are named
exactly by reproducing jcode's `DefaultHasher` over the path
(`insights/rusthash.go`, pinned to rustc output).

Reusable things an agent or a person draws on, in one place:

- **Templates**: saved prompts, personal and team (the S4 feature lives here).
- **Skills**: every SKILL.md the runtimes can see (user, project, plugin),
  readable in full, with where it lives. Read-only; edit on disk.
- **Memory**: the memory review screen that exists today moves here from the
  side panel's "review" action, with search and filters by project.

**Open question:**

37. Should **instruction files** (AGENTS.md / CLAUDE.md) also be browsable in
    the Library across projects, or only per session in the panel?
    *Proposed:* per session only for now.

---

## Phase 1 — Tabs in the Sessions area

Within the Sessions area, the main panel shows one session at a time today.
Tabs keep several in view. (Settings and Tasks are areas, not tabs; see N1.)

### T1. Tab strip with preview and pinned tabs — M — `shipped`

**Shipped.** `lib/tabs.ts` (pure model, tested), `lib/useTabs.ts` (follows the
URL, persists pinned tabs + active in localStorage), `components/TabStrip.tsx`.
Home fixed first; one italic preview slot; pin by the pin icon, double-click
or ⌘P; auto-pin on sending, steering or typing in a terminal; live state and
runtime per tab; drag to reorder; right-click menu (pin, close, close others,
rename, share, archive); archiving closes the tab. Keys: ⌘1-9, ⌘W, ⌘⇧T,
⌃Tab/⌃⇧Tab, ⌘P (in the Mac app, Close Window moved to ⇧⌘W). Only the active
tab is mounted; typing measured the same (WebKit 2-3ms median script per key).
Not yet: per-tab prev/next (question 6: prev/next still walk the window's
history), the overflow "›" menu past ~8 tabs (the strip scrolls), and the
mobile switcher sheet (phones keep the list/detail flip).

**Model (decided):**

- **Preview tab.** Opening anything (a session from the sidebar, the palette,
  a notification) puts it in the single preview slot, replacing what was
  there. This is today's behaviour, so casual browsing does not change.
  Shown with an italic title.
- **Pinned tab.** Stays until closed; nothing replaces it. Pin by the pin
  icon on the tab, double-clicking the tab, or ⌘P.
- **Auto-pin on engagement.** Sending a message, typing into a terminal, or
  editing a setting in a preview tab pins it. Otherwise the tab you were
  working in vanishes when you click the next session.
- **Home is a fixed first tab** (the overview), not closable.

**Behaviour:**

- Each tab shows the runtime icon, the name, and the same live state as the
  sidebar (spinner while running, dot when it needs you, red when errored).
  This is what makes monitoring work: several pinned tabs, and you see which
  one needs you without opening it.
- Only the **active tab is mounted**. Background tabs are kept current by the
  event socket the app already has, and are rendered on activation. This keeps
  the typing performance work intact; ten mounted transcripts would undo it.
- Opening a session that is already pinned **focuses that tab** rather than
  also putting it in the preview slot.
- The URL reflects the active tab (`/s/<id>`, `/settings/people`, …), so deep
  links and reload keep working.
- Middle-click or ⌘W closes; closing the active tab activates its neighbour.

**Keyboard:** ⌘1–⌘9 jump to a tab, ⌘W close, ⌘⇧T reopen the last closed
tab, ⌃Tab / ⌃⇧Tab cycle, ⌘P pin/unpin.

**Persistence:** the pinned tabs, their order, and the active one are saved
per user (localStorage in the browser; the same for the desktop app, which
also keeps its own origin stable). Restored on launch. The preview tab is not
restored.

**Open questions:**

1. Does pinning a tab also **pin the session in the sidebar** (a "Pinned"
   group at the top), or are the two independent?
   *Proposed:* independent. A tab is about what you are looking at now; the
   sidebar is about what exists. We can add "pin to sidebar" separately.
2. When a session in a pinned tab is **archived** (by you or elsewhere):
   close the tab, or keep it open read-only?
   *Proposed:* close it with a toast that has Undo.
3. **Maximum pinned tabs?** *Proposed:* no hard limit, but past ~8 the strip
   scrolls and a "›" overflow menu lists the rest; tabs do not shrink below a
   readable width.
4. Should **drag to reorder** be in the first cut? *Proposed:* yes, it is small
   and people expect it.
5. Should pinned tabs be **synced across devices** (stored on the server per
   user) or local to each browser/app? *Proposed:* local first; server sync
   later if people ask.

**Interaction with shipped work:** the prev/next buttons beside the traffic
lights currently walk the browser history of sessions. With tabs, they walk
*the active tab's own history* (Safari's model), and switching tabs does not
count as a step. See open question 6.

6. Prev/next: per-tab history (Safari) or global history across tabs
   (current behaviour)? *Proposed:* per-tab.

**Mobile:** no strip. A "3 open" button in the header opens a switcher sheet
with the same list, pin toggles, and close buttons.

**Done when:** you can pin four sessions, watch their states from the strip,
restart the app, and find the same four tabs; typing in any of them measures
the same as today (`scripts/typing-perf.mjs`).

### T2. ~~Settings as a tab~~ — `superseded by N2`

Settings becomes Preferences (avatar menu) plus the Admin and People areas.
Questions 7 and 8 are answered there: no Settings tab; only confirmations
stay as dialogs.

### T3. Pages from the side panel as tabs — S — `shipped`

The side panel's long-form sections (Instructions, Changes/diff, Memory, Plan)
are cramped at 19rem. Each gets an "Open in tab" button that opens a full-width
page for that session in a tab.

- Tab title names both: "Instructions · jcode-manager".
- A page tab follows its session: archiving the session closes it.
- The side panel stays as the at-a-glance summary.

**Open question:**

9. Should a page tab be **tied to one session** or follow whatever session is
   active? *Proposed:* tied. A tab that changes content when you click
   elsewhere is exactly what pinning exists to prevent.

**Shipped:** Instructions, Changes, Files and Memory carry an "Open in a tab"
button. The tab opens pinned beside the conversation, titled "Changes ·
session", tied to that session (answer to 9: tied), and closes with it on
archive. Deep link: `/s/<id>/<page>`. Plan no longer exists as a section (it
moved into Tasks), so it has no page.

### T4. Split view — M — `later`

Drag a tab to the right half to see two side by side. The natural next step for
monitoring, but it needs T1 to exist first and adds real layout complexity
(two composers, two panels). Deferred until T1 has been used for a while.

### T5. Terminals are sessions everywhere — S — `shipped`

Terminal already lists and opens like a session, but is special-cased in
places. Make it a first-class session in every surface:

- Rename, group, share, pin in a tab, archive (archive ends the shell) exactly
  like the agent runtimes, from the same row menu and header menu.
- Appears in the palette (⌘K), Home's Working/Recent, notifications
  ("terminal exited"), and project grouping in the sidebar.
- Counts toward "Working" only while producing output (already the rule).
- Pending tasks (X1) apply: a terminal can carry tasks you add by hand.

**Open question:**

23. Should a terminal whose shell has exited stay in the list (read-only
    scrollback) until closed, or disappear? *Proposed:* stay, shown as
    "Exited", so the output of a finished command can still be read.


**Shipped:** measured each surface against a live terminal first. Already
working: listing, grouping, sharing, tabs, archive (ends the shell), palette,
Home, "Working" while producing output, and tasks via the API. Fixed:

- Rename failed ("no longer available on the jcode server"); terminals, and
  Claude Code and Codex which had the same bug, now keep the name in the
  Manager's metadata, and it wins over the runtime's title everywhere.
- Project was empty for every non-jcode session (24 on this machine), so they
  sat outside project grouping; now derived from the folder like jcode's.
- No notifications at all: a shell that exits on its own now sends
  `terminal.exited` with its exit code ("terminal exited with code 4").
  Closing it from the app is not announced.
- The terminal page gained click-to-rename and a Tasks button with the count.

Question 23 answered as proposed: an exited shell stays, readable, until
removed.

### T6. ~~Preferences and Account settings merged~~ — `folded into N2`

The merge happens in N2's Preferences sheet.

### T7. The session header goes; context moves around the message box — M — `shipped`

**Shipped.** Header removed (a phone keeps a slim back bar); a stale
connection shows as a thin warning bar. Model is a chip beside Send; token
counts removed. The context strip above the box shows folder (click opens
Finder in the app, copies in a browser), branch with ahead/behind and a dirty
dot (click opens the side panel), and the PR via `gh` with state and checks
(`GET /api/v1/sessions/{id}/pr`, cached 60s); the session menu sits at its
right. Refreshes on focus, after each turn, and every 60s.

With tabs, the tab already names the session and shows its state, so the
header bar repeats it and costs vertical space.

**Decided:**

- **Remove the session header bar.** Its title, state and runtime move to the
  tab (T1). Its overflow menu (rename, share, export, compact, clear, archive,
  interrupt) moves to the tab's context menu and a "⋯" at the right end of
  the context strip below.
- **Remove the in / out / cached token counts entirely.** Usage stays in the
  side panel's Context section, where it has room to be explained.
- **Model picker moves into the message box**, left of the send button, as a
  compact chip showing the model's short name ("opus-5", "gpt-5.1"). Same
  dialog as today when clicked.

**Folder, branch, PR: placement proposal.** One slim *context strip* directly
above the message box, inside the same footer, reading left to right:

```
📁 idg-integration-hub  ⎇ feat/bgv-retry ↑2  ⟲ PR #350 open ✓   … ⋯
┌──────────────────────────────────────────────────────────┐
│ Message the agent…                                      │
│                                           [opus-5 ▾] [↑] │
└──────────────────────────────────────────────────────────┘
```

- **Folder**: last segment, full path on hover; click opens it (Finder /
  editor in the desktop app, copies the path in a browser).
- **Branch**: current branch, with ahead/behind and a dot when the tree is
  dirty. Click opens the Changes page (T3).
- **PR**: number and state (open / draft / merged, checks ✓ ✗ ●), linking to
  the PR in the browser. Found from the branch via `gh` or the GitHub API.
- Why above the box and not in it: the box's own row is for things you act on
  *while writing* (attach, model, send); the strip is *where this message will
  land*, read just before sending. Why not the tab: tabs must stay narrow.
- On a phone the strip collapses to the folder name, with the rest behind a tap.

**Open questions:**

24. PR lookup: `gh` CLI on the host, or GitHub API with a token in Settings?
    *Proposed:* `gh` if it is installed and signed in, otherwise hidden. No
    new credential to store.
25. Non-GitHub remotes (GitLab, Bitbucket): support now or later?
    *Proposed:* later; show branch only.
26. How often to refresh branch/PR? *Proposed:* on focus, after each turn
    ends, and every 60s while visible.

---

## Phase 1b — Pending tasks

### X1. A pending-task list across every session — L — `shipped`

**Shipped.** Migration 11 `tasks` table; a 20s sync from jcode todos and
pending pages (`internal/api/tasks.go`); `GET/POST /api/v1/tasks`,
`PATCH /api/v1/tasks/{id}`; attention reason `tasks` drives "Needs you";
closed tasks are announced to the agent on its next turn. Web: the Tasks area
(⌘⌥2, dock badge = tasks that need you; left bar projects → sessions; state,
source, age, runtime and text filters; bulk complete/close/reopen) and a Tasks
section first in the session side panel with "Add task". Not yet: saved
filters, and tasks for Claude Code / Codex plans (only manual tasks there).

One place that answers "what is still open, everywhere", grouped by
**project → session**, with each session's open tasks also shown in its own
side panel, and "Needs you" driven by whether anything is open.

**What exists today, and what changes.** Tasks already come from two places:
the agent's todo list (`~/.jcode/todos/<session>.json`, shown as "Plan") and
Pending pages (markdown checklists the agent keeps in
`~/.jcode/side_panel/`, see `PENDING_PAGE_FORMAT.md`). Both are read-only in
the app today, *deliberately*: those files belong to the agent and are
rewritten each turn, so a tick in the UI would be silently undone. This
feature reverses that, so the design has to solve the overwrite problem
rather than ignore it.

**Proposed design:**

- **The Manager owns a task store** (SQLite, per server): id, project,
  session, title, detail, state (`open`, `waiting`, `blocked`, `done`,
  `closed`), owner, source, created/updated, and who closed it.
- **Sources feed it:**
  1. The agent's todo list: every non-completed item becomes an open task;
     when the agent marks it completed, the task moves to `done`.
  2. Pending pages: every unchecked item becomes an open task; checked → `done`.
  3. Added by hand, from the task list or a session's panel ("+ Add task"),
     for anything not in the agent's head. Terminals get tasks this way.
  Tasks are matched to their source item by a stable key (source + item id,
  or a hash of the text for pages), so re-reads update rather than duplicate.
- **Closing wins over the agent.** When you mark a task complete or close it
  in the UI, the Manager records a *user override*. A later re-read that still
  shows the item open does not reopen it. Optionally the Manager also tells
  the agent ("Task X was closed by the user") on its next turn so the agent's
  own list converges (see question 29).
- **Complete vs close:** *complete* = done, and it happened. *Close* = no
  longer relevant (won't do, duplicate). Both clear it from the open list;
  they are kept separate so history is honest.

**"Needs you" becomes task-driven:**

- A session **needs you if it has at least one open task** assigned to you
  (or unassigned), in addition to today's reasons (error, waiting on input).
- Closing or completing the last open task clears "Needs you" immediately,
  everywhere: sidebar dot, tab dot (T1), Home, notifications.
- `waiting` and `blocked` tasks are shown but do **not** count toward Needs
  you by default, since they are with someone else (question 28).

**The Tasks area (dock, N1):**

- Opened from the **Tasks** slot in the dock (with an open-count badge) and
  ⌘⌥2. The left bar lists projects → sessions with counts and saved filters;
  the main panel is the list.
- Grouped **Project → Session → tasks**, collapsible, with counts at each
  level. Clicking a session name opens it (in the preview tab).
- Each task row: checkbox (complete), title, state chip, owner, age, source
  icon (agent plan / pending page / manual), "⋯" with Close, Reassign,
  Edit, Open session.
- **Filters** (combinable, remembered): state (open / waiting / blocked /
  done / closed), project, session, owner (me / anyone / unassigned),
  source, age (today / 7 days / older), runtime, and a text search.
  Default view: *Open, assigned to me or unassigned, any project*.
- Bulk select → complete / close.

**The session's side panel:**

- A **Tasks** section at the top, replacing "Plan" as the first thing shown:
  that session's open tasks with checkboxes to complete, "⋯" to close, and
  "+ Add task". Completed tasks collapse under "Done (n)".
- The agent's plan text (intention/understanding) stays, below.

**Open questions:**

27. Should the agent's **in-progress** item count as open (and so "Needs
    you")? It is the agent's work, not yours. *Proposed:* agent todos create
    tasks, but only items the agent marks as needing the user, or that remain
    open after the turn ends, count toward Needs you. Otherwise every running
    session would always "need you".
28. Do `waiting` / `blocked` tasks count toward Needs you? *Proposed:* no.
29. When you close a task, **tell the agent** on its next turn? *Proposed:*
    yes, as a short system note, so its own list stops re-listing it. Off
    for terminals.
30. Should **ticking in the Manager write back** to the Pending page markdown?
    *Proposed:* no. The override lives in the Manager; writing into files the
    agent is also editing risks conflicts. Revisit if the note in 29 is not
    enough.
31. Owners: single-user desktop has one owner; on a shared server, can tasks
    be **assigned to other people**, and do they see them in their own list?
    *Proposed:* yes, owner is a user; shared sessions show tasks to everyone
    with access, "Needs you" only for the owner.
32. What happens to tasks when a session is **archived**? *Proposed:* open
    tasks stay in the list under the archived session, marked as such, until
    closed. Archiving is not a reason to lose track of work.
33. Notifications for new tasks? *Proposed:* only when a task is assigned to
    you by someone else, not for every agent todo.

**Done when:** every session's open work is visible in one filtered list;
completing or closing the last task clears Needs you everywhere within a
second; an agent re-listing a task you closed does not reopen it.

---

## Phase 2 — Session power features

From `docs/TERMINAL_PARITY.md`, ranked by value against effort.

### S1. Fork a session — S — `shipped`

**Shipped.** "Fork session" in the session menu (jcode only).
`POST /api/v1/sessions/{id}/fork` sends the bridge's `fork_session`; the copy
is named "<original> (fork)", owned by the caller, grouped with the original,
and opens in a pinned tab beside it. Answers: question 10, jcode forks the
whole session as last saved (its "split"), not from a chosen message, and it
works mid-turn; question 11, the Claude Code and Codex CLIs cannot copy a
session, so the item is hidden for them. Verified live on a throwaway session:
the fork carries the full transcript.

"Branch from here" so a wrong turn does not mean starting over. The jcode
bridge advertises `session_fork`, and nothing uses it, so this is a menu item
and an endpoint.

- Menu item in the session header; opens the fork in a new pinned tab (T1).
- Name: "<original> (fork)".

**Open questions:**

10. Fork from the latest message only, or from any message in the transcript?
    Depends on what `session_fork` accepts; to verify against the bridge
    before building.
11. Claude Code and Codex: do their CLIs support forking (`--resume` with a new
    id)? If not, the item is hidden for those runtimes, like Compact.

### S2. Cost per session — M — `shipped`

**Shipped, via ccusage.** Claude Code and Codex sessions are priced by
[ccusage](https://github.com/ryoppippi/ccusage) (run as a subprocess, cached 3
minutes; an installed binary first, else `npx` pinned to the public npm
registry). jcode is not a CLI ccusage reads, so a jcode session shows
"Included in plan" when its route (jcode's `model-usage-v1.sqlite3`) is a
subscription (`*-oauth`), and otherwise an estimate from its own token totals
at the LiteLLM prices ccusage downloads. Shown as a Cost row in the panel's
Context section (`GET /api/v1/sessions/{id}/cost`) and as Today / 7 days with
a 14-day bar on Home (`GET /api/v1/costs/daily`, Claude Code + Codex). No
ccusage means no figure, never an error. Answers: question 12, prices come
from LiteLLM via ccusage rather than a hand-kept file; question 13, yes,
subscriptions read "Included in plan". Not done: editable custom prices.

Tokens are shown, money is not.

- A price table per model (input, output, cached), in the repo with a date,
  editable in Settings for custom deals.
- Shown in the session header and the panel; totals per day on Home.

**Open questions:**

12. Where do prices come from: hand-maintained file, or fetched? *Proposed:*
    hand-maintained with a "prices as of" date shown, because a wrong number
    stated confidently is worse than none.
13. Subscription plans (Claude Max, ChatGPT Pro) have no per-token cost. Show
    "included in plan" rather than a dollar figure?

### S3. Context warning — S — `shipped`

**Shipped.** The context window now comes from the LiteLLM table ccusage
caches (e.g. 1M for claude-opus-5-5), used only when it is at least the
session's observed peak (a hand-kept table once claimed 200K for models
running at 800K; none of 264 local sessions exceed the LiteLLM figure).
The panel shows "63% of 1.0M window." against a published limit, and keeps
the old measured wording otherwise. At 80% a warning sits above the message
box with Compact inline (red at 90%); dismissing hides it until it grows 5
more points. Warn only, never auto-compact (question 14).

"You are close to the context limit, consider Compact." Only honest once we
know the model's window.

- Needs a per-model context window table (same file as S2).
- Warn at ~80% in the header; offer Compact inline.

**Open question:**

14. Auto-compact at a threshold, or only warn? *Proposed:* only warn.

### S7. Import a session from an export — S — `shipped`

A third tab beside New session and Resume existing: "Import from export".
Pick or drop a `.md` / `.json` file written by the session menu's Export;
the preview shows the title, message and tool counts, model and original
folder, then the usual composer chooses runtime, folder (defaulting to the
original) and group, with the prompt optional. The parser
(`internal/importer`) accepts only this app's exports, is tested against
fixtures written by the real exporter, and keeps "---" inside prompts, replies
and tool output intact. jcode receives the history as context with no turn
(`send_message` with `no_reply`), so the session opens with it and costs
nothing until you write; Claude Code and Codex cannot add context without a
turn, so for them the history leads the first message. Reasoning is dropped
and long tool output trimmed to 2,000 characters. Verified live: an imported
conversation's fact was recalled by the new jcode session.

### S4. Prompt templates / saved prompts — M — `shipped (v1)`

**v1 (shipped 2026-10-02):** Library → Templates; yours or shared with
everyone on the Manager (stored on the server, migration 23); listed first in
the composer's `/` menu beside skills; `{{blanks}}` asked for in a small form
before the text goes in; most used first. Not yet: team-scoped sharing.


One click for prompts you type often ("review this PR", "fix failing tests").

- Personal templates, plus team templates (visible to a team).
- Insert from the composer (a button and `/` in the slash menu, next to skills).
- Created and managed in the **Library** area (N3).
- Variables: `{{branch}}`, `{{file}}`, prompted on insert.

**Open questions:**

15. Stored on the server (shareable, synced) or locally? *Proposed:* server.
16. How do templates differ from skills (SKILL.md files the agent runs)?
    *Proposed:* a template is text you send; a skill is a playbook the agent
    follows. Keep both, list them separately in the slash menu.

### S5. `#` to remember — S — `shipped`

**Shipped.** A one-line draft starting "# " turns Send into "Remember" with a
This project / All projects toggle (project by default, remembered). Saved by
jcode itself (`jcode memory import`, high trust, category preference) via
`POST /api/v1/sessions/{id}/memories`, never by editing the store, so it
cannot race jcode. A heading like "## Plan" or a multi-line draft is still a
message. Verified live: the memory lands in the session folder's store and
appears in the panel.

Typing `# always use pnpm` in the composer saves it to memory instead of
sending it, like Claude Code.

**Open question:**

17. Project memory or user memory by default? *Proposed:* project, with a
    toggle in the confirmation chip.

### S6. Open the session's folder elsewhere — S — `shipped`

**Shipped.** "Open in Finder / VS Code / Cursor / Zed / Terminal / iTerm /
Ghostty / Warp" in the session menu, listing only apps that are installed.
Desktop app only: the shell launches a fixed list by bundle id with the
session's folder, so the page cannot start arbitrary programs. A browser shows
no items.

"Open in VS Code / Cursor / Terminal / Finder" from the session menu. Desktop
app only; a browser cannot launch local apps.

---

## Phase 3 — Automation

### A1. Scheduled and recurring prompts — L — `shipped (v1, desktop)`

**v1 (shipped):** Library → Schedules. A rule is weekdays at a time, or every
1 to 12 hours. Each run starts a session in the folder with the prompt (jcode,
Claude Code or Codex), named "<schedule> · <time>" and filed in a group named
after the schedule, or sends the prompt to one existing session. Run now, on
and off, last run and last error on the row. `schedules` table (migration
18); a 30-second ticker in the Manager. Answers: 18, a run missed by under an
hour still runs (the Mac woke), over an hour is skipped and the row says so;
19, desktop only for now (local trust); 20, runs are serial. Verified live:
a run created a session that answered.

**Not yet:** notification when a run needs you (the session's usual
attention covers it), shared-server schedules, cron syntax.

The original proposal:

"Every weekday at 9, triage new issues in repo X." A schedule creates a
session (or sends to an existing one) at a time.

- Cron-like schedule with a friendly editor; runs in the Manager process.
- Each run is a session, filed in a group named after the schedule.
- Notification when a run needs attention or fails.

**Open questions:**

18. Missed runs (Manager was off): skip, or run once on start?
19. Who can create schedules on a shared server, and whose workspace do they
    run in? *Proposed:* the creator's, confined like any session.
20. Limit concurrent scheduled runs per user?

### A2. Fleet view — M — `shipped (v1)`

**v1 (shipped 2026-10-02):** Home → Working → **See all**: every working
agent side by side, with what it was asked, its last six steps (tool, a few
words, how long ago, failed ones marked), its last words, and a warning when
it has written nothing for ten minutes. Read from each transcript's tail
(`/api/v1/fleet`), so agents in a terminal show too without being attached.


**First step (shipped):** Home's Working list shows, under each running
agent, what it is doing now (the tool, for how long, or "writing"), the last
tool it finished (and whether it failed), tools run this turn and the turn's
age, from live events. Only for sessions whose events reach the window
(opened or created here); others show the listed activity. **Next:** a
dedicated side-by-side view, and watching every running session so all of
them report.

Every running agent's current step side by side: what it is doing, for how
long, last tool call. For when many are working at once. Could be a Home
section or its own tab (T1).

---

## Phase 4 — Platform and operations

### P1. Terminal hardening — M — `proposed`

Follow-ups from ADR 013.

- CPU and memory limits per terminal (cgroups via `systemd-run --scope` or
  `bwrap` + `prlimit`).
- Optional network egress restriction for terminals on stage.
- Idle timeout: **shipped (0.1.25)**: a terminal with no output and no viewer for 12 hours is closed (checked every 10 minutes).
- Terminal sessions survive a Manager restart (tmux inside the sandbox)?

**Open questions:**

21. Is outbound network from stage terminals acceptable? If not, what must
    still work (package installs, git)?
22. Default idle timeout? *Proposed:* 12 hours.

### P2. Orphaned bridge cleanup on launch — S — `shipped`

**Shipped.** The bridge the Manager starts is recorded in
`<socket>.manager.pid` (pid + process start time) and runs in its own process
group. On launch, a recorded bridge that is still alive with the same start
time and command line is stopped (group SIGTERM, then SIGKILL) and replaced by
a fresh one this run owns. A clean shutdown removes the record. Bridges the
user started, or a pid reused by another process, are never touched. Verified
live: SIGKILL the server, relaunch, the orphan is stopped and one bridge runs.

After a crash, a leftover `jcode api-bridge` can hold the socket and the app
starts with "jcode server is not reachable". Detect a stale bridge we started
(pid file) and replace it on launch.

### P3. Per-user unix accounts (ADR 011 phase 2) — L — `proposed`

The sandbox separates users today; separate unix accounts would add a second,
independent boundary. Large, and needs deployment work.

### P4. Code signing and notarisation (ADR 008) — S once bought — `blocked`

The desktop build is ad-hoc signed, so a downloaded copy is blocked by
Gatekeeper. Needs an Apple Developer ID ($99/year). Decision for the project
owner; the scripts already exist.

### P5. Reasoning stream display — S — `proposed`

From `STATUS.md`: reasoning is handled but not exercised against a reasoning
model. Verify and polish.

---

## Phase 5 — Beyond the desktop

### M1. Mobile app (Android, iOS) — L — `proposed`

Watch and steer agents from a phone: see what is running, answer "needs
you", approve or close tasks, send a follow-up, get push notifications.

- **Shape:** a thin native shell around the same web app, as the Mac app is
  (WKWebView on iOS, WebView on Android), so every screen already built is
  reused. The web app already has a compact layout (`compact` in App.tsx).
- **Reaching the Manager:** the Manager runs on your Mac or a server, not on
  the phone. Needs a reachable URL: the shared server, or a tunnel (Tailscale
  or similar) to the desktop app. Sign-in is the existing token/SSO.
- **Push:** APNs / FCM from the Manager for the notifications we already
  raise (finished, needs you, error, terminal exited).
- **Out of scope for v1:** terminals (a PTY on a phone keyboard is poor),
  file browsing, Library editing.

**Open questions:**

27. Native shells (Capacitor / Swift + Kotlin) or a PWA first? *Proposed:*
    PWA first (installable, push on both platforms now), native only if the
    PWA falls short on push or background.
28. How does a phone reach a desktop-only Manager? *Proposed:* document
    Tailscale; do not build our own relay.

### M2. Native app: automatic update check with an update prompt — S — `shipped`

**Shipped**, the design of equal-focus's Tauri updater. `mac/release-update.sh
[version] ["notes"]` builds the app, packs `Work.Manager_<v>_aarch64.app.tar.gz`,
signs it (Ed25519, key in `~/.config/work-manager/update-signing.key`, public
key built into `internal/update`) and publishes it with a `latest.json`
manifest as GitHub release `v<version>` on this repo (question 29: GitHub
Releases; private repo, so the app reads it with the `gh` login or
`GH_TOKEN`). The server checks on launch and every 6 hours; a card at the
bottom left says "Update available · v<x>" with the notes, **Restart &
install** (download, verify signature, swap the .app in place, restart via
the shell's `relaunch` bridge) and **Later**. Preferences → General → App
updates shows the version with Check for updates. Verified live: 0.1.0
installed, 0.1.1 published, detected, installed in place, restarted as 0.1.1.

The original proposal:

The Mac app checks for a newer build on launch and every few hours, and shows
a prompt ("Work Manager 1.4 is available: what changed · Update now · Later").
Update now downloads, verifies the signature, replaces the app and relaunches.

- The server side exists: `appVersions` / `/app-version` already tell a client
  whether it is behind (UpdateBanner). Missing: a release feed, the native
  download-and-replace step, and the prompt in the Swift shell.
- Candidate: Sparkle (standard macOS updater, appcast + EdDSA signatures).
- Depends on P4 (code signing and notarisation) for a clean replace.
- "Later" snoozes that version for a day; skipping a version is remembered.

**Open question:**

29. Where do builds live: GitHub Releases on this repo, or an S3 bucket with
    an appcast? *Proposed:* GitHub Releases, appcast generated in CI.

### I1. Inbox: one list of what needs you across connected sources — L — `in progress` (v1 shipped: Gmail, Slack)

Scoping and decisions in [`docs/INBOX_SCOPE.md`](INBOX_SCOPE.md).

**v1 (shipped):** single-user (desktop app only). Connector logic ported
from equal-focus into `backend/internal/inbox`: same Google and Slack OAuth
apps (imported from its `.env` into the keychain), same scopes, same pull
rules (Gmail `in:inbox` awaiting reply, skip replied-last, invites,
auto-replies, GitHub mail; Slack DMs + @mentions, replied/reacted checks,
bot filter) and the same reactivation rule on new activity. Items in the
Manager's SQLite, tokens in the macOS keychain. New UI: Inbox area in the
dock (own badge), list + reading pane, j/k, e done, s snooze, t make a task,
a start agent (conversation as context, session linked back), o open.

**v1.1 (shipped):** only connected connectors in the rail, each with its
sub-folders (Gmail labels; Slack Direct messages, Mentions, watched
channels) and unread counts; Preferences → Connectors to connect and choose
what syncs (Gmail labels; Slack DMs and mentions on or off, watched channels
where any unanswered message counts; look-back 1 to 30 days; muted senders
and channels); per-item Mute; Unread only; Mark all done.

**v1.2 (shipped):** Gmail-style filters and leave-out rules; hand over to
an agent (new or existing session) with live status; multi-select; reply
(threaded reply-all) and forward for Gmail; Summary and Generate (reply or
forward note in the user's voice) on every thread; Slack replies with
@people, #channels, @here/@channel/@everyone; @here from any channel;
**Mentions / Other** split (rules: in To, named; Other by kind: client, team,
automated, calendar, newsletter, announcement); an **activity log** of every
action (what, how, how fast, which session); the pet asks "why?" after
notable actions (hand-over, instant done, mute, client snooze, task), at most
one per 10 minutes, and saves the answer as a global memory.

**v1.3 (shipped 2026-10-01/02):** Outlook (reply-all, forward; Graph's
replyAll/forward, files via a draft once Mail.ReadWrite is granted) and Teams
(chat replies; needs ChatMessage.Send, asked at sign-in) answered from the
Inbox; drafts (edit, send as is, discard); **Sent, awaiting reply** (you wrote
last, oldest wait first); rich editors; contacts autocomplete; Mentions per
account.

**GitHub (0.1.26):** notifications (review requests, mentions, assignments,
comments) as items; token from the `gh` CLI or pasted; reading marks read on
GitHub, done marks done there (opt-in); replies are PR/issue comments; bots'
comments do not make a thread wait on you.

**Next:** Jira; Outlook contacts and files once their permissions are
added.

### I2. Inbox triage agent — L — `shipped (v1)`

**v1 (shipped):** while the Inbox is open, waiting items with no current read
are sent to a one-shot model call (up to 10 per call, in the assistant's
folder for its memory; never the assistant's conversation) with your agents
and habits. Each gets: the ask in one line, urgency (high/normal/low),
for-you or FYI, a suggestion (done, reply, hand to a named agent, task,
wait) and why. Kept per message (`inbox_triage`, migration 17): a new
message makes it stale and it is read again. Shown as the row's second line
(with Urgent / FYI tags) and a card above the thread whose button does the
suggestion; Dismiss hides it. Accept/dismiss is kept and the recent ones go
into the next prompt. Switch in Preferences → General. Measured: 4 real
items in 33 s.

**Not yet:** acting on its own for approved patterns; triage while the app
is closed (it runs only when the Inbox is open); cost display.

The original proposal:

A general AI session that reads each new item as it arrives and:

1. **Categorises** it properly (replacing the rules): the ask, the client or
   system, urgency, whether it is really for the user.
2. **States the request** in one line ("HDFC: candidate RH304679 cannot
   submit Pre-offer kit; asks us to check status").
3. **Routes it**: using the activity log and the "why" answers (which
   sessions took which kinds of mail, what gets done at once), proposes or
   performs the hand-over to the specific agent, or marks FYI mail done.
   Starts as suggestions the user confirms; routes on its own only for
   patterns the user has approved ("always send PAN failures to Issue
   Debug").

Built on: the activity table (`inbox_activity`), habits summary (already in
the assistant's context), memories from "why" answers, and the existing
hand-over path. Open questions: cost per email (batch small ones), and
where it runs (a persistent jcode session in its own folder, like the
assistant).

### I4. Freshdesk and the team Inbox on the hosted Manager — M — `shipped (v1, 0.1.124)`

Freshdesk as a source: open tickets where the customer wrote last (Pending,
or an agent answered after them, is "with the customer"), by who has them.
Connect with the helpdesk address and an agent's API key; reply (emailed by
Freshdesk) or private note; done resolves when asked. MCP `connect_freshdesk`,
`inbox_reply` with `note`.

Shared sources (`inbox.SharedSources`) also run on the hosted Manager when
`JCM_CONTENT_KEY` is set: keys sealed in the DB (`server_secret`, migration
35), only administrators connect, everyone signed in reads and answers.
Personal sources are refused there. Next shared sources: Jira, Zendesk,
a shared support mailbox.

### I3. Spaces: the Inbox by client, project and issue, as a map — M — `shipped (v1, 0.1.111)`

Asked 11 Oct: group mail automatically by what it is about, the way a busy
startup exec thinks (client → issue → what is waiting), with a List | Map
switch. No setup: triage (and a cheap filing pass after each sync, for done
items and older mail) names a **space** (client, partner, team, project,
or "Other") and a broad **issue** (a workstream, not one per case ID). The
names in use go into every prompt, so new mail joins existing branches.

- `GET /inbox/spaces`: space → issue → items (30 days of done, all waiting),
  urgent first, catch-alls last. `PUT /inbox/items/{id}/space` moves an item
  (the person's filing wins over later reads); `PUT /inbox/spaces/rename`;
  `POST /inbox/spaces/sort` files what is not sorted yet. Stored sealed in
  `inbox_space`; AI-off accounts are never sent.
- MCP: `inbox_spaces`, `inbox_spaces_sort`, `inbox_file`,
  `inbox_space_rename`; ⌘J: the same plus `inbox.layout`.
- Map (`MindMap` in the UI library): pan, pinch/⌘-scroll zoom, fold/unfold,
  Fit; opens on spaces and issues, an issue unfolds to its messages; click a
  message to read it beside the map. `m` toggles. Remembered.
- Items stay in the main Inbox (the map is a view, not a folder).

0.1.112: drag a message onto a space or issue to move it there; double-click
a space or issue to rename it everywhere (Esc cancels).

Next: issues that go quiet fold into "Done"; a space page (everything with HDFC,
with a summary); share a space with a teammate.

### J1. Jev (TypeSafe) as a cheap fast scorer — S each — `proposed`

Jev answers yes/no and 0–1 questions about text in ~0.5 s for about $0.04
per 1,000 items. Benchmarked on 289 real Inbox items (`tools/jev-bench/`,
README has the numbers): it does **not** beat the current Claude triage
(Claude 72% accuracy / 38% precision / 73% recall; best Jev setup 34.5%
precision at matched recall, AUC 0.77), so it should not replace triage.
Where it fits, as small proofs of concept:

1. **Notification gating:** before raising a desktop/pet notification for
   a new item, ask Jev "does this need me now?" and stay quiet below a
   threshold. High recall matters more than precision here, which suits
   Jev. Measure: notifications per day vs missed items the user later
   acted on.
2. **Copilot question detection:** in meeting notes / live transcripts,
   flag lines that are questions to the user or action items, cheaply,
   per line, instead of a full model call per chunk.
3. **Pre-filter before Claude triage:** drop clear-ignore items (Jev very
   low score) before the expensive triage call, only if recall on "act"
   stays at or above 98% on the benchmark set.
4. **Memory recall (jcode):** configured on this Mac on 6 Oct
   (`memory_jev_provider = "typesafe"` in `~/.jcode/config.toml`, key in
   `~/Library/Application Support/jcode/typesafe.env`). Not yet proven
   that searches go through Jev (log does not show the provider; one test
   search found nothing in 36 s). Next: confirm and compare recall
   quality against the default.

Privacy: every use sends the text to TypeSafe. Off by default, opt-in per
use in Preferences, never for items from sources marked private.
Open question: which POC first? *Proposed:* notification gating (smallest
change, easiest to measure).

---

## Not planned (blocked by the harness)

Building UI for these would be controls that cannot work. Revisit if the
jcode bridge adds the capability.

- Permission / approval prompts
- Plan mode
- Tool allowlists per session
- MCP server panels
- Rewind to a message (needs history truncation)

---

## Decisions log

Decisions made so far, so they are not re-litigated:

| # | Decision | Why |
|---|---|---|
| D1 | Tabs use a single **preview** slot plus **pinned** tabs, not a new tab per click | Keeps today's browsing behaviour; pinning is the explicit "keep this" |
| D2 | Only the **active tab is mounted** | Preserves the typing-performance work |
| D3 | Engaging with a preview tab (send, type, edit) **auto-pins** it | Prevents losing a tab you were working in |
| D4 | Confirmations stay as dialogs; everything else moves to tabs | Dialogs are for yes/no, not for places |
| D5 | Terminals on a shared server are **refused** without a sandbox, never unconfined | ADR 013 |
| D6 | Terminals are **sessions** in every surface (T5) | One mental model for everything in the list |
| D7 | ~~One Settings tab~~ Superseded by D16 | |
| D8 | The session **header bar is removed**; title/state live on the tab (T7) | Tabs make it redundant |
| D9 | **Token in/out/cached counts are removed** from the session view | Noise at the point of work; usage lives in the panel |
| D10 | **Model picker lives in the message box**, beside send | It is chosen while writing |
| D11 | Folder / branch / PR shown in a **context strip above the message box** | Where the message will land, read just before sending |
| D12 | **"Needs you" = at least one open task** (plus errors / waiting for input) | Needs you should mean there is something for you to do |
| D13 | A **user's close/complete overrides** the agent's list | Otherwise the next turn silently reopens it |
| D14 | The app is organised into **areas** switched by a **dock** at the bottom of the left bar; each area owns the left bar and main panel (N1) | Keeps tabs for sessions only; Tasks/Admin are places, not documents |
| D15 | The dock is the **`@equal-work/ui` Dock**, with a horizontal variant added in the library | One dock across Equal apps |
| D16 | Settings splits into **Preferences** (everyone, avatar menu), **Admin** (admins, dock) and **People** (super admin only, dock) (N2) | Personal settings are not admin settings |
| D17 | Dock areas now: **Sessions, Tasks, Library, Admin, People**. Inbox deferred pending owner's design | Keep the dock short; add areas as features land |

## Open questions summary

For quick review; details are under each item.

| # | Question | Proposed answer |
|---|---|---|
| 1 | Tab pin also pins in sidebar? | Independent |
| 2 | Archived session's tab | Close, with Undo toast |
| 3 | Max pinned tabs | No limit; overflow menu past ~8 |
| 4 | Drag to reorder in first cut | Yes |
| 5 | Sync tabs across devices | Local first |
| 6 | Prev/next with tabs | Per-tab history |
| 7 | Settings: one tab or per section | One tab |
| 8 | Keep any modals | Only confirmations |
| 9 | Page tabs tied to a session | Tied |
| 10 | Fork from any message? | Verify `session_fork` first |
| 11 | Fork for Claude Code / Codex | Hide if unsupported |
| 12 | Price source | Hand-maintained, dated |
| 13 | Subscription plans' cost | "Included in plan" |
| 14 | Auto-compact | Warn only |
| 15 | Templates storage | Server |
| 16 | Templates vs skills | Both, listed separately |
| 17 | `#` memory scope | Project, with toggle |
| 18 | Missed scheduled runs | Open |
| 19 | Schedule ownership on shared server | Creator's workspace, confined |
| 20 | Concurrent scheduled run limit | Open |
| 21 | Stage terminal network egress | Open |
| 22 | Terminal idle timeout | 12 hours |
| 23 | Exited terminal stays in the list? | Stays, read-only, "Exited" |
| 24 | PR lookup mechanism | `gh` if installed, else hidden |
| 25 | Non-GitHub remotes | Later; branch only |
| 26 | Branch/PR refresh | Focus, turn end, 60s while visible |
| 27 | Agent's own todos count toward Needs you? | Only items left open after the turn, or flagged for the user |
| 28 | Waiting/blocked count toward Needs you? | No |
| 29 | Tell the agent when you close a task? | Yes, short note next turn |
| 30 | Write ticks back to pending-page markdown? | No, override in Manager |
| 31 | Assign tasks to other people? | Yes; Needs you only for the owner |
| 32 | Tasks of archived sessions | Stay listed until closed |
| 33 | Notify on new tasks? | Only when assigned by someone else |
| 34 | Dock when left bar collapsed | Stays, vertical |
| 35 | Launch into last area or Home? | Last area |
| 36 | Preferences: sheet or page? | Right-side sheet |
| 37 | Instruction files in the Library? | Per session only, for now |

## Suggested order

1. **N1** dock + areas (with the library's horizontal Dock), **N2**
   Preferences / Admin / People
2. **T1** tabs in Sessions, with **T5** terminals-as-sessions folded in
3. **T7** header removal, model picker in the box, context strip; **T3**
   panel pages as tabs
4. **X1** pending tasks (store, sources, Tasks area, panel section, Needs you)
5. **N3** Library (skills + memory first; templates with **S4**)
6. **S1** fork, **S6** open folder, **S5** `#` memory, **P2** bridge cleanup
7. **S2/S3** cost and context warning
8. **A2** fleet view, **A1** schedules
9. **P1** terminal hardening, **T4** split view
10. **P3**, **P4** when the project needs them
11. **J1** Jev proofs of concept, one at a time, each kept only if it
    measurably helps

N1 comes first because every later area (Tasks, Library, Admin, People) hangs
off it. T7 depends on T1 (the tab replaces the header). X1's side-panel
section and Needs-you rule do not depend on the dock and could ship earlier.
