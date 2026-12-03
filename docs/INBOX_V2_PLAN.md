# Inbox v2: replace Gmail, Slack and Teams

Status: **proposed** (2026-10-02). Builds on Inbox v1 (ROADMAP I1, I2).

**Goal:** a person can close Gmail, Outlook, Slack and Teams for the whole day
and miss nothing. Two rules decide every feature below:

1. **It must not make the Inbox harder to use.** Someone who uses today's
   Inbox should not notice anything new until they need it.
2. **Privacy first.** Mail and chats stay on the person's Mac, and only the
   services they connected see them. No new Dispatch server ever sees content.

---

## Part 1. Guardrails (checked on every feature)

### 1.1 Ease of use

| # | Rule | What it means in practice |
|---|---|---|
| U1 | **"Waiting on you" stays the home screen** | Opening Dispatch still lands on the triaged list. Everything new (folders, channels, search) sits one click away in the left bar and never replaces it |
| U2 | **One reply box everywhere** | Mail, Slack and Teams use the same composer, same keys and same buttons. Source-only extras (Cc, subject, threads) appear only for that source |
| U3 | **Show it when it's needed** | Folders, channels and labels are collapsed sections in the left bar. A section only appears once there's something in it. No new top-level areas, tabs or modes |
| U4 | **Same words as the apps people know** | Archive, Star, Snooze, Thread, Channel, Mention. No new terms for familiar actions |
| U5 | **Everything can be undone** | Every action that changes something goes through `lib/undo.ts` (note with Undo, ⌘Z). Send gets a 10-second "Undo send" |
| U6 | **Keyboard and mouse both work** | Every action has a visible button **and** a key shown in its tooltip. The keys follow Gmail where they exist (e, #, s, r, a, f, /, j/k) |
| U7 | **No surprise sends** | Anything sent outside the person's company, a reply-all to more than 10 people, or a message to a channel of more than 50 shows who will receive it before it goes |
| U8 | **Fast** | Opening a thread or channel < 150 ms from the local copy. Typing never waits on the network. Nothing on screen jumps as new mail arrives |
| U9 | **Plain errors that say what to do** | "Slack is offline, your message will send when it's back", never a raw API error |
| U10 | **One new idea per release** | A release adds at most one new place in the UI. Each comes with an empty state that explains it in one sentence |

**How every feature is checked before it ships:**
- Playwright run on demo data: the person can finish the task (for example "archive this", "find the mail from Priya last week") with no instructions, in no more steps than Gmail or Slack needs.
- A screenshot review against the design library (`../equal-work-ui-lib`).
- The existing Inbox tests still pass, and the default view looks the same.
- Behind a setting (Preferences → Labs) for one release, then on for everyone.

### 1.2 Privacy

| # | Rule | What it means in practice |
|---|---|---|
| P1 | **Content never leaves the Mac except to the service it came from** | Live delivery, search and sync all run on the Mac. No relay, webhook or push server of ours |
| P2 | **Only ask for permissions when they're needed** | New permissions are requested the first time a feature needs them, with one sentence saying why ("To accept invites, Dispatch needs your calendar"). Saying no keeps everything else working |
| P3 | **Encrypted on disk** | The local database and message cache are encrypted with a key kept in the keychain. Today's database is plain SQLite; this is fixed first |
| P4 | **The person sets how much is stored** | Preferences → Privacy: how far back to keep (30 days, 1 year, everything), and "Delete everything from this account" for each account |
| P5 | **AI reads are visible and switchable** | Triage, summaries and drafts send message text to the person's AI provider. Each account gets a switch, "Let AI read this account", and each AI feature says which provider read it |
| P6 | **Remote content is blocked by default** | Images in mail stay blocked until the person allows them (already true). Links show their real address on hover. Tracking pixels are stripped |
| P7 | **No content in logs or telemetry** | Logs hold ids and counts, never subjects, names or bodies. A test fails the build if a log line contains message text |
| P8 | **Company policy can only make things stricter** | Once Dispatch sign-in rules exist (ADR 014), a company can turn features off (for example "no AI reads", "no external sends"). It can never see content |

---

## Part 2. The plan, in five phases

Each phase can ship on its own. Sizes: S < 2 days, M ≈ 1 week, L ≈ 2–3 weeks.

### Phase 0. Every action is an MCP tool (M), first

The app's actions live in one place: the Go server's tool registry
(`backend/internal/mcp`), served as an MCP server. The ⌘J assistant, agent
sessions (jcode, Claude Code, Codex) and any other MCP client the person
allows all use the same tools, and each tool calls the same server code as
the app's buttons. No separate action layer in the page.

| ID | What | Detail |
|---|---|---|
| 0.1 | **Tool registry with risk levels** | `read` (list, search, open) runs at once; `change` (done, snooze, read, task) runs and can be undone; `send` (reply, forward, message, react, send to an agent) **always needs the person's yes** |
| 0.2 | **MCP endpoint** | `POST /mcp` (Streamable HTTP, JSON-RPC: initialize, tools/list, tools/call), loopback only, a token per client. A stdio bridge (`equal-work-manager mcp`) for clients that start a command (jcode, Codex) |
| 0.3 | **Clients and limits** | Preferences → AI access: each client (⌘J assistant, agent sessions, others) with its own token, the highest risk it may use (read / change / send-with-approval), revoke, last used |
| 0.4 | **Approval for sends** | A send from an agent is held and shown in the app ("Agent X wants to reply to Priya: …", Approve / Decline). The ⌘J chat's approval card is the same yes. Nothing reaches another person on an AI's say-so alone |
| 0.5 | **Activity log** | Every call: which client, which tool, when, result, how long. Never the arguments or message text (privacy rule P7) |
| 0.6 | **⌘J moves over** | The assistant gets its tool list from the server and runs approved calls through it. Its cards and wording stay exactly as they are |
| 0.7 | **The rule from now on** | Every new feature in Phases A–E adds its tool in the same change, with its risk level and a test |

**Privacy:** loopback only, nothing through a Dispatch server, tokens hashed at rest, no content in the activity log.
**Ease of use:** nothing in the main UI changes; the only new place is Preferences → AI access.

**Status (2026-10-02): built.** 21 tools (`backend/internal/api/mcp_tools.go`); `/mcp` and the `equal-work-manager mcp` stdio bridge; approvals tray; AI access page; ⌘J runs the tools. Agent sessions: Claude Code and Codex turns started by Dispatch get the server through their own flags (`--mcp-config`, `-c mcp_servers.dispatch…`) as the built-in "Agent sessions" client, **read-only by default**. Checked live: a real Codex session called `tasks_list` over MCP (70 tasks), recorded in the activity log. jcode sessions: a `dispatch` entry in `~/.jcode/mcp.json` runs `equal-work-manager mcp --agent` (the token stays in the keychain); a real jcode session called `tasks_list` (75 tasks). Not yet: an approved real send.

### Phase A. Foundation: nothing missed, nothing slow (L)

**Status (2026-10-02):** A1, A2, A5, A6 built and released in 0.1.8.
- A1: content (subjects, previews, bodies, summaries, triage notes, held sends) sealed with AES-256-GCM, key in the keychain; existing rows sealed in place (2,855 values, 66 ms). Column-level, because the pure-Go SQLite driver has no page encryption; ids, senders and times stay plain.
- A2: change checks every 15–20 s per account; a Gmail change was noticed in 17 s. Slack uses search (its DM list lags), Teams the newest message preview.
- A5: Gmail leaves out muted senders at the source (8,335 → 568 threads a week here), lists threads and pages through the window; it now reads it all (complete, 24 s). Old mail found by a wider read is kept as done. Connectors says "some may be missing" when a sync stops short.
- A6: Preferences → Privacy: per-account "Let AI read" (enforced on the server for triage, summaries, drafts, the assistant and MCP), keep 30/90/365 days, delete from this Mac.
- A4 (part): per-account "Archive when done" (Gmail removes INBOX, Outlook moves to Archive; reopening moves back), off by default; Outlook read state mirrored. Checked live on a Gmail notification: done → not in Gmail's inbox, reopen → back. Archiving in Gmail already clears it here (the next complete sync marks it gone).
- Not yet: A3 full mailbox (beyond the waiting window) and labels/star two-way (they arrive with B2/B3, folders and labels).

Without this, no one can close the other apps. Most of it can't be seen; the
one visible change is that new messages show up within seconds.

| ID | Feature | How | Privacy | Ease of use |
|---|---|---|---|---|
| A1 | **Encrypted local store** | SQLCipher (or encrypted file storage) for `manager.db`, key in the keychain, one-time migration | P3 | Nothing changes for the user |
| A2 | **Live delivery** | **Slack:** Socket Mode, a connection straight from the Mac to Slack, no server of ours. **Gmail:** check `history.list` for changes every 20 s while the app is open (cheap, only fetches what changed). **Outlook and Teams:** Graph delta queries every 30 s. Google Pub/Sub and Graph webhooks are left out on purpose: both need a public server of ours | P1 | New items slide in at the top of the list, and the list doesn't jump if you're scrolled |
| A3 | **Full mailbox and channels, kept locally** | Everything you've read and sent too, plus older mail (up to the retention you pick). It downloads in the background, newest first. The "waiting on you" list stays a filtered view of the same data | P4 | Never blocks the app. "Getting older mail… 40%" shows in Preferences only |
| A4 | **Two-way sync** | Reading, archiving, labelling and starring here changes the source too, and the other way round. Changes made while offline are queued and sent later | P1 | It just matches Gmail and Slack |
| A5 | **Nothing missed check** | Each hour, compare our unread and waiting counts with each source's own. A difference shows a quiet "2 items may be missing, Re-sync" note | | Builds trust before people drop the other apps |
| A6 | **Retention and Delete all** | Preferences → Privacy (P4), plus the "Let AI read this account" switch (P5) | P4, P5 | One small new Preferences page |

**Permissions:** Slack needs an app-level token with Socket Mode turned on in the Slack app settings. The other services need nothing new.
**Done when:** a message sent to me arrives in under 10 s (Slack under 3 s), and over a week the counts match Gmail, Slack and Teams with no gaps.

### Phase B. Email essentials (L)

**Status (2026-10-03):** B1, B3, B5, B7, B10 built and released in 0.1.9 (with A4 archive-when-done).
- B1 New email: `c` or New; From is any connected Gmail/Outlook account; Cc/Bcc; the same address fields and editor as replies. Server: `POST /inbox/compose`, MCP `mail_send`.
- B7 Undo send: every email the composer sends waits 10 s in a server-side outbox ("Sending in 9s · Undo", ⌘Z); Undo reopens the composer with the text. Checked live: pressed Send then Undo, nothing reached Gmail's Sent.
- B10: people outside your organisation (your accounts' domains), or more than 10 recipients, are named before sending, with Send anyway / Go back. On a reply only newly added outsiders count.
- B3: archive (y), delete (#), star (*) in Gmail and Outlook, each undoable; small icons by the subject. Checked live: star, archive, unarchive, unstar on a GitHub notification.
- B5: search everything kept on this Mac (done, archived, older): "7 in everything kept on this Mac · show" under the search box; MCP `inbox_search`.
- Done (0.1.10): B4 unsubscribe (List-Unsubscribe: one-click POST, else an email from the same account, else the sender's page; confirm names the sender; MCP `mail_unsubscribe`, risk send). B6 signatures, typed per account in Preferences → Writing (not read from Gmail, so no new permission), put below new emails and replies, editable before sending.
- Done (0.1.11): B9 attachments panel (paperclip with count in the thread header, every file with a thumbnail or icon, open or download each, "Download all" as one zip from `GET /inbox/items/{id}/attachments.zip`, Gmail). B8: neither Gmail nor Microsoft Graph has a snooze API, so snooze stays in Dispatch and the "Back …" tag says so on hover.
- Done (0.1.12): B2 folders and labels. Under each Gmail/Outlook account a collapsed "More folders" lists Starred/Flagged, Sent, Drafts, All mail/Archive, Spam/Junk, Trash/Deleted and the person's own labels or folders (`GET /inbox/sources/{conn}/folders`). Opening one reads it live, 40 conversations a page with "Older" (`.../folders/{box}?page=`); Sent shows "To: …". Rows are kept on this Mac only as `grp='browsed'`, gone=1, so they never enter Waiting or Done; snoozing or reopening one makes it the person's, and a sync that finds it waiting replaces the browsed row (tests in `store/browsed_test.go`). MCP: `mail_folders`, `mail_folder_list` (read; noAI accounts refused).
- A3 deliberately reduced: no background download of the whole mailbox. Browsing reads live and keeps only what was listed, which fits P1 (least data) better; full offline search of old mail stays open.

| ID | Feature | Ease of use | Permissions |
|---|---|---|---|
| B1 | **Compose a new email**: the **c** key or a "New" button at the top of the list. From is picked from your mail accounts. The composer is the same one used for replies | One button, the same composer (U2) | none |
| B2 | **Folders and labels**: a collapsed "Mail" section in the left bar listing Inbox, Starred, Sent, Drafts, Archive, Spam, Trash and your labels. Opening one shows the usual list | Collapsed by default (U3) | gmail.modify (already granted); Outlook Mail.ReadWrite (already granted) |
| B3 | **Archive, delete, star, spam, move and label**: buttons on hover and in the thread header, with keys (e, #, s, !, v, l) | Gmail's keys (U6), every one undoable (U5) | as above |
| B4 | **Unsubscribe**: one click when the mail has a List-Unsubscribe header, with a confirm that shows the sender | | none |
| B5 | **Search**: the **/** key. Gmail-style filters (from:, to:, has:attachment, before:, label:) with chips you can click instead of typing. Searches the local copy, so it works offline | One search box shared with chats (Phase D) | none |
| B6 | **Signatures**: one per account, added below the cursor and editable before sending. Read from Gmail settings when allowed | Set up in Preferences → Writing | gmail.settings.basic (asked when you open Signatures) |
| B7 | **Undo send**: a 10-second hold with an "Undo" note. **Send later**: a clock button next to Send with "Tomorrow 9am / Monday / pick". Stored on the Mac; if the Mac is asleep at that time, it sends on wake and tells you | Matches Gmail's undo send (U5) | none |
| B8 | **Snooze synced** where the service supports it (Gmail has no snooze API, so it stays local and says "Snoozed in Dispatch") | Honest label | none |
| B9 | **Attachments panel**: a paperclip in the thread header lists every file with a preview (PDF, images, docs) and "Download all" | | none |
| B10 | **Outside-company warning** before sending to people outside your domains (U7) | Shows only when it applies | none |

**Done when:** a full day of mail is handled with Gmail and Outlook closed, measured on the user's own day: number of times they opened Gmail or Outlook.

### Phase C. Chat essentials, with Teams as good as Slack (L)

| ID | Feature | Ease of use | Permissions |
|---|---|---|---|
| C1 | **Channels and chats browser**: a collapsed "Chats" section in the left bar listing starred channels, DMs, then channels with unread counts. Opening one shows the full history like Slack, with the same composer at the bottom | Section hidden until a chat account is connected (U3) | Slack: already granted. Teams: Chat.Read (granted); channels need ChannelMessage.Read.All, which **needs the company admin's consent**, so Teams channels stay off until it's granted and the section says so |
| C2 | **Threads view**: "Threads" at the top of Chats, listing every thread you're in that has new replies | Same as Slack | none |
| C3 | **@mention and #channel autocomplete** in the composer, using the same dropdown as contacts | Same pattern as the contacts dropdown | users:read (granted) |
| C4 | **Edit and delete your own messages**: hover, then ⋯ | Slack's own menu | chat:write (granted); Teams ChatMessage.Send (granted) |
| C5 | **Teams catches up with Slack**: files, reactions, formatting, @mentions, new chat | Same buttons as Slack (U2) | Teams: Files.ReadWrite (for uploads), Chat.ReadWrite |
| C6 | **Presence and status**: a dot on avatars, and your own status and Do Not Disturb from the avatar menu | Small, where people expect it | Slack users:write, dnd:write; Teams Presence.Read.All, Presence.ReadWrite |
| C7 | **Saved, pinned and reminders**: "Save" and "Remind me" in the ⋯ menu. Saved items appear in a left bar entry | | Slack stars and reminders:write |
| C8 | **Calls and huddles**: a "Join" button that opens Slack, Teams or Zoom. No calls inside Dispatch | Honest limit | none |
| C9 | **Read state synced**: reading here marks it read in Slack and Teams, and the other way round | | Slack channels:write (mark read), Teams Chat.ReadWrite |

**Done when:** a full day of chat is handled with Slack and Teams closed, apart from joining calls.

Status (0.1.13):
- C1 done for Slack (channels, DMs, group DMs) and Teams chats. Under each chat account: "All conversations" / "All chats". The list is read live (`GET /inbox/sources/{conn}/chats`, cached a minute; Slack ~4.8 s cold for ~700 conversations, Teams <1 s), newest first, 60 shown then "Show more", filtered by the search box. Opening one reads its history live (Slack `conversations.history`, Teams `/me/chats/{id}/messages`, also now used for Teams items in the inbox) with the usual composer ("Message #channel" posts to the channel). Opened conversations are kept like browsed mail (`grp='browsed'`, out of Waiting and Done). Integration posts show their app name and attachment text.
- C2 done for Slack: "Threads" lists threads you wrote in during the last two weeks, marked unread when someone answered after you.
- MCP: `chat_list`, `chat_threads`; `inbox_read` reads a live chat or folder mail when the id is not stored.
- C4 done (0.1.14): Edit and Delete under each of your own Slack/Teams messages in the reader (Delete asks first; nothing to undo at the source). `PATCH/DELETE /inbox/items/{id}/messages/{msg}`; MCP `chat_edit`, `chat_delete` (risk send). Teams uses PATCH and softDelete (ChatMessage.Send).
- C9 done for Slack DMs (0.1.14): opening an unread conversation, or reading an item, moves your read mark in Slack (`conversations.mark`). Channels and group DMs need channels:write, groups:write, mpim:write, asked at the next Slack connect; Teams needs Chat.ReadWrite, asked at the next Microsoft sign-in. Until then the call answers `{"reconnect":true}` and nothing breaks. Slack to Dispatch: unread counts are read live from Slack.
- C5 mostly done (0.1.15): the Teams composer now has the six quick reactions (setReaction on the newest message from someone else), @ suggestions from the chat's members (a picked name is sent as a real Teams mention that notifies), Bold/Italic/Strike/Link/Code (sent as HTML), and ⌘J / MCP `teams_message` starts or reuses a one-to-one chat by work email (POST /chats, needs Chat.ReadWrite at the next sign-in). Files to Teams stay a limit: they live in OneDrive (Files.ReadWrite), not asked for.
- C8 done (0.1.16): a Join button beside the subject when the conversation has a Zoom, Google Meet, Teams, Webex or Slack huddle link (a short menu when several), opening it in its app or the browser. Same patterns in `web/src/lib/callLinks.ts` and `inbox/call_links.go`; MCP `call_links`, ⌘J `call.join`.
- C3: @ autocomplete is in the Slack composer (people, channels) and, since 0.1.15, Teams (chat members); mail has contacts autocomplete.
- C6 partly done (0.1.17): Slack presence (users.getPresence, users:read): a green dot on DM rows that are active, "Active now" in a Slack DM's header (refreshed every 2 min). Not done: your own status and Do Not Disturb (Slack users.profile:write, dnd:write) and Teams presence (Presence.Read.All), all new permissions.
- C7 done (0.1.17): "Saved" under Inbox lists starred mail and saved chats; * (or the star) saves a Slack/Teams conversation for later, kept on this Mac (Slack's and Teams' own saved items are not open to apps). Remind me = Snooze, which already exists. A browsed chat saved then unsaved goes back out of Done.
- Not yet: Teams channels (admin consent), starred channels at the top (Slack's stars API is deprecated for user tokens), unread counts beyond the 40 most recent conversations.

### Phase D. One inbox across everything (M)

Things neither Gmail nor Slack can do.

| ID | Feature | Ease of use |
|---|---|---|
| D1 | **One search across everything** (the same **/** box). Results are grouped Mail / Chats / People, all from the local copy | One box |
| D2 | **Person page**: click any name to see everything with that person across mail, Slack and Teams, newest first, plus "Write to them" choosing their usual channel | A click on a name, which people already try |
| D3 | **Calendar invites**: Accept, Maybe and Decline buttons on an invite thread, with "You're free" or "Clashes with X" under them | Only on invite threads. Needs calendar access (Google calendar.events, Outlook Calendars.ReadWrite), asked the first time you press a button |
| D4 | **Morning digest**: once a day a card at the top of the list: what came in overnight, what's due today, what's waiting on others. Dismiss it or turn it off in Preferences | Off is one click |
| D5 | **Notification controls**: per account and per channel (All / Mentions and DMs / Nothing), VIP people who always notify, quiet hours. The banner opens the exact message, and you can reply right in the banner | In Preferences → Notifications, plus "Mute this channel" in its ⋯ menu |

### Phase E. Polish (M)

- **E1 Remind if no reply**: "Remind me in 3 days if no answer" when sending. Builds on the existing "Sent, awaiting reply" view.
- **E2 Rules synced with Gmail and Outlook filters**: our leave-out rules can also be written as Gmail or Outlook filters, if the person wants (asks for gmail.settings.basic).
- **E3 Shared mailboxes and delegates** (Outlook): added as their own accounts.
- **E4 Full keyboard map** (the **?** key) and every action in the ⌘K palette.
- **E5 Focus mode**: only VIPs and mentions for N hours, everything else saved for later.
- **E6 Phishing hints**: "First time this sender has written", "The link goes somewhere other than it says", and a warning for lookalike domains. All checked on the Mac.

---

## Part 3. Order, size and what each step needs from you

| Order | Phase | Size | Needs from you (yes or an admin step) |
|---|---|---|---|
| 1 | **A Foundation** | L | A yes to encrypting the database (one-time migration, with a backup kept). Socket Mode turned on in the Slack app and an app-level token |
| 2 | **B Email** | L | Signatures (B6) need the Gmail settings permission, asked when used |
| 3 | **C Chat** | L | Microsoft admin consent for Teams channels (ChannelMessage.Read.All), presence and files, for both MoneyOne and OneMoney |
| 4 | **D Across everything** | M | Calendar permissions, asked when used |
| 5 | **E Polish** | M | none |

**Estimate:** about 10–12 weeks for one person working in this order, with each phase released on its own (0.2 = A, 0.3 = B, and so on).

## Part 4. Deliberately left out

- **Calls, huddles and meetings inside Dispatch**: these open the native app.
- **Our own push servers** (Gmail Pub/Sub, Graph webhooks): they would put message metadata on a server of ours (breaks P1). Checking for changes every 20–30 s from the Mac is fast enough.
- **Managing Slack or Teams workspaces** (creating channels, inviting people, admin settings): rare, and done better in the native apps.
- **Sending mail through Dispatch's own servers**: every send goes straight from the Mac to Gmail, Outlook, Slack or Teams.

## Part 5. Open questions

1. **Retention default:** 1 year locally, or everything? A bigger mailbox takes more disk (about 1–3 GB a year for a busy inbox) but gives better search.
2. **AI reads default for new accounts:** on (today's behaviour) or off until turned on?
3. **Microsoft admin consent:** who at MoneyOne and OneMoney can grant the Teams channel, presence and file permissions?
4. **Encryption:** SQLCipher adds a C dependency to the build. The alternative is encrypting message bodies only, which is simpler but leaves subjects and senders readable on disk.
