# Pending list

Everything asked for or paused, in one place. Ask "pending list" to see it.
Updated as items move. Newest requests first.

## 21 Nov 2026 (0.1.279)

- **Microsoft sign-in says "only an admin can access it" for one person.** Not the permissions this time: Microsoft refuses by WHO
  signs in when the app is set to need an assigned user (AADSTS50105), or the account is not in the organisation (AADSTS50020 and
  others). Dispatch used to treat both as "needs admin approval", retried with fewer permissions (which cannot help) and told the
  person to ask for a consent grant. Now it does not retry, and says the real fix: add the person under Entra, Enterprise
  applications, the app, Users and groups (or add them as a guest). Dispatch cannot add anyone itself: that is Entra, with an admin.
  Checked by a Go test of the messages. NOT checked against a real refusal.

## 21 Nov 2026 (0.1.278)

- **Outlook invites: Accept, Maybe, Decline** on a meeting-request message in an Outlook thread, showing your answer so far. Each tells
  the organizer (Graph `sendResponse`). Checked: Go tests against a fake Graph and web tests, both mutation-checked. NOT checked
  against a real Outlook account. An account connected before the calendar write scope needs a reconnect (the bar says so).
- **Outlook signature:** nothing to build. A typed signature per account already exists (Toolkit, Writing, Signatures) and Outlook
  replies and new emails use it. Graph has no API to read the one set in Outlook.

## 21 Nov 2026 (0.1.277)

- **Agent hand-over failed ("could not complete the request").** Cause: the app inherited `TMPDIR=~/.jcode/scratch` from the
  session that launched it, so its jcode helper waited at `~/.jcode/scratch/jcode.sock` while jcode listened under the user's own
  temp folder: every request failed with "handshake: EOF". Fixed for good: the app now gives its server (and so the helper) the
  system's per-user temp folder and drops the launching session's own `JCODE_*` variables (`ChildEnvironment.swift`,
  `mac/test-child-environment.sh`, mutation-checked). A restart from a clean environment also cured it on 20 Nov.
- **Agents pane: Limits, Context and Session facts are back**, as one Info tab (Tasks, Docs, Files, Info). The old code and its tests
  are reused (`SessionInfo.tsx`). Instructions and Notes are still not in the pane.
- **WhatsApp agent: plan written, parked** (`docs/PLAN-whatsapp.md`, last section). Not built.
- **Outlook, what is left** (answered 21 Nov): signature (Graph has no API for it, so it cannot be read; a typed signature in
  settings is the only way), invite Accept, Maybe and Decline (not built; Graph has `accept`, `tentativelyAccept`, `decline` on an
  event and they need `Calendars.ReadWrite`), and the calendar write scope itself (asked at sign-in, so an account that signed in
  before needs a reconnect in Preferences → Connectors).

## Asked for, not started or in progress

-203. **Load 10 messages scrolled to the top of the chat (asked 19 Nov, 0.1.267, released, not installed)**: the cause was mine. On today's WhatsApp Web the chat's title and its "Group info" button sit OUTSIDE the container that holds the messages and the message box, and the reader looked for the name only inside it, so no open chat was ever stored. With nothing stored the loader thought it never had enough and scrolled all the way to the top, then said "start of the chat". Fixed both: the name is now found across the whole page except the chat list (a "Group info <name>" button, the selected list row, or a title that is one of the list's chat names), and the loader now reads once after opening and stops at once if it reads nothing ("could not read its messages, nothing was scrolled") or if it already has what you asked for. A chat is never kept under a guessed name. Tests now put the header outside the conversation as the live page does; one fails if the lookup goes back to searching only inside. NOT checked on the real page end to end.
-202. **WhatsApp: read open chats on today's page, load by message count, in the background (asked 19 Nov, 0.1.266, released, not installed)**: I looked at the live WhatsApp window through the macOS accessibility tree (read only) and found today's WhatsApp Web has no `#main` and no `<header>` at all, which is why Dispatch had never read an open chat and why Load older said the chat did not open. The conversation is now found from its message box, the chat name from a "Group info <name>" button or the chat list, and each message from `role="row"` elements with the time as their last text, with date separators and "Open chat details for <name>" sender buttons between them. This applies to the always-on reader too, so chats you open yourself now fill in history. Load older messages now asks for the last 5, 10 or 30 messages (default 10), works in the background without bringing the WhatsApp window forward, reads the messages that open chat already draws, and scrolls up only if that is not enough (at most 40 steps or 3 minutes). A one-to-one message with no name above it is attributed to the chat. Checked: web 96 tests, Go store and api, Swift, a mutation check on the new layout reading, and the layout was taken from the real page's accessibility tree. NOT checked end to end on the real page: the rows are read from the structure but their exact class names are obfuscated, so the first try tells whether the time text and sender button reading hold. A failure shows a "Page:" line.
-201. **Load older messages: "pressed the chat but WhatsApp did not open it" (asked 19 Nov, 0.1.265, released, not installed)**: the database copy shows no open-chat message was ever read, only list lines, so the open-chat detection (a `span[title]` in the conversation header) has probably never matched on the real page. Fixed the guess both ways: the loader and the reader now read the header from any titled element, the contact-name span, or its first line, and the loader also takes a selected row in the list as "this chat is open". A failure now shows what the page looked like (counts and header names only, never message text) under the message, so a wrong guess can be fixed from that line and not guessed at. Checked: 94 web tests, Swift. NOT checked on the real WhatsApp page, which is why the failure line exists: if it still fails, send me the "Page:" line.
-200. **Load older messages said "could not find this chat" (asked 19 Nov, 0.1.264, released, not installed)**: the window was signed in (19 rows) so the message was wrong about the cause. The likely cause is that the loader opened a chat with a bare click on the title text, and WhatsApp Web opens a chat on the mouse press. It now sends a real press (pointer down, mouse down, up, click) to the chat's row, matches names ignoring case and spacing, and finds the scrolling box from a message upward. Failures now say which step failed: no chat list, chat not in the visible list (scroll the list to it), pressed but did not open, or opened but could not scroll. Choices are now 1 day, 3 days, 1 week, 1 month, and the server and app cap at 31 days. Checked: web 88 tests, Swift checks, Go. NOT checked on the real WhatsApp page, so the first try on a chat tells which step fails if it still does.
-199. **WhatsApp: signed-out notice, and Load older messages (asked 19 Nov, 0.1.263, released, not installed)**: found that the window had been on the QR page (signed out) with 0 rows, and no picked chat had changed since 7 Nov, with nothing in the Inbox saying so. Now a WhatsApp chat says "signed out" with a Show the code button, and "Load older messages" is on each chat: a panel with a plain warning (it marks the chat read, WhatsApp may dislike automated scrolling), 1 week / 1 month / 3 months / 1 year, then it opens the chat in the window and scrolls it up every 2 to 4 s until the date, the start of the chat, 120 steps or 10 min, with Stop and a result line. The thread keeps up to 5000 messages per chat. Separate script `loader.js` so the reader stays look-only; a test fails if it does more than click a chat title and scroll up. Requests are audited. Checked: Go tests, 87 web tests, Swift decision checks, mutation checks (loader writes, asking acts on the window). NOT checked: against the real WhatsApp Web page (it needs a signed-in window, and the chat-open and scroller selectors are written from the page's layout, not tested live). The Mac window must be signed in again first (scan the code). If WhatsApp changes its page, Load reports it could not find the chat or reaches no further back.
-198. **Reader header and message toolbar spacing (asked 19 Nov, 0.1.262, released, not installed)**: Close is now the same 32px box and right edge as More below it, so the two share one axis, and the top row clears it. The agent chip, its Reassign icon and More form one cluster with one 4px gap. Message toolbars (Load HTML, Full screen) no longer pull up by 4px, so the space above and below is the same 8px. Checked: tests that pin the sizes. NOT checked: the real Mac window or a screenshot.
-197. **AI panel on Done, Drafts, Waiting on others (asked 19 Nov, 0.1.262)**: no new read is made there. The read made earlier is shown read-only (`PastAiRead`), with a note when a newer message came after it. The Drafts list now carries each thread's read (`inbox_drafts.go` calls `inboxDecorate`). A draft whose read is current still shows the normal card. Tests on both sides, mutation-checked.
-196. **Refresh moved to the message header, Full screen lined up, drawer closes on the title row (asked 19 Nov, 0.1.261, released, not installed)**: Refresh is now one icon in the reader header beside "Open in ..." and re-reads the whole conversation. Full screen sits at the right end of each message's own toolbar row. The Inbox list title row is marked `data-passthrough` while the drawer is open and the Mac shell's drag strip lets clicks through on such rows, so a click there closes the drawer. Checked: typecheck, targeted tests with a mutation check on the marker, Swift typecheck. NOT checked: the real Mac window (the drag strip is native and can't be run here), so the title-row close is unproven until it is installed and clicked.
-195. **Updates failing with "context deadline exceeded" (19 Nov, 0.1.261)**: the hub client and updater had a flat 20 s and 60 s timeout that also covers reading the body, so a slow download was cut off. Downloads now get 15 minutes. Tests with a slow body, mutation-checked.
-194. **Drafts not refreshing, and wide emails: a Refresh and a Full screen button on every message (asked 19 Nov, committed, NOT released)**
  (1) Cause of stale drafts: the reader keeps a thread for 10 minutes when nothing new arrived, and Gmail gives a draft a NEW message id each time it changes, which that check cannot see, so an agent's rewritten draft showed its old text (and Edit, Send, Discard failed on the dead id). A thread with a draft is now read from Gmail every time it is opened. (2) Every open message has a small Refresh (reads the thread from the source now, with `?fresh=1`; says so if it fails) and a Full screen button (the message over the whole window at the window's width; Esc or Close returns). Refresh covers Gmail; for Outlook, Slack and others it re-reads the thread as before (they have no kept copy). Seen in a browser preview with a faked wide email and draft: the draft changed from old to new, the frame went from 900px to 1831px of a 1861px window. NOT seen in the real Mac window. Windows session's files were not touched.

-194. **Recording noise: "Thank you." / "*gunshot*" lines (asked 19 Nov, committed, NOT released)**
  Checked the five latest recordings through the app's own API (2,256 lines): 23 to 39% of each recording's lines were junk Whisper writes for silence, room noise or music ("Thank you." 192 times from the mic and 65 from one speaker, "-", ".", "*outro music*", "*gunshot*", "you you you", "I'm going to go to the next video."). Cause: the speech engine was started with no voice-activity filter, so every quiet 12 s piece was still transcribed. Fix, two layers. (1) The engine now starts with Silero voice detection and `--suppress-nst` (model `ggml-silero-v6.2.0.bin`, 0.9 MB, sha256-checked, fetched at setup into the speech folder; if it cannot be fetched the engine starts without it). Measured on this Mac with the real model: silence, pink noise, brown noise and two tones returned `Thank you.` / `.` before and nothing after; ordinary speech, quiet speech under noise and one-word answers ("Yes.", "No.", "Stop.", "Send it.") were unchanged. (2) A text filter on recording pieces (`api/speech_noise.go`) drops sound labels, stray punctuation, "you you you" and video-caption endings always, and a lone "Thank you." / "Okay." / "Bye." only when the engine has no voice model. Run over the real lines it would drop 13% with the voice model and 29% without. Old transcripts are not changed. Needs the Mac app rebuilt, released and restarted to take effect (the running engine was started with the old flags). Not tried live on a recording yet. Not done: the Mac shell already skips quiet 12 s pieces (rms < 0.004), but room noise above that level still gets through, which is what the voice model is for.

-193. **A session launched from the Projects folder was filed under one repo (asked 18 Nov, committed, NOT released)**
  The "IDG - Knowledge" session runs from `/Users/bhargava/Data/Projects` but showed `equal-kb`. The folder is inferred from the session's `cd` commands, and `cd ~/Projects` (the folder itself) was not counted, so the three `cd` into equal-kb were all the evidence. Now moves to the Projects folder itself count too. Checked on the real session file: it now gives `/Users/bhargava/Data/Projects`. A session that really lived in one repo keeps that repo. Other sessions may also change label where they mostly worked from Projects. Windows session's files were not touched.
  Batch 3 (committed, installer rebuilt, NOT run on Windows): (1) Setup popup: "Or add an API key" is folded away (opens itself if a key is already set). (2) jcode is launched by its own path (%LOCALAPPDATA%\Dispatch\jcode\bin\jcode.exe) for sign-in, update, the assistant, usage and auth status, so Claude sign-in no longer needs PATH. (3) The setup screen asks the server what each install button runs, so Windows never shows curl. (4) Claude Code and Codex install with their own PowerShell scripts (`irm https://claude.ai/install.ps1 | iex`, `irm https://chatgpt.com/codex/install.ps1 | iex` with CODEX_NON_INTERACTIVE=1), and the Codex folder is added to the app PATH. (5) Reopening: the first "is a sign-in needed" question is retried for ~20 s in the Windows app only, with a "Starting Dispatch" spinner, so a slow server start no longer shows "backend is not reachable". (6) New-session folder: the placeholder `/tmp` counts as no folder on Windows, so the default-agent folder is used. Also found and fixed: the whole-machine root `\` refused every `C:\...` path in the folder picker. Data stays in `AppData\Roaming\jcode-manager` for this user (legacy folder wins when it exists).
  Batch 4 (committed, installer rebuilt, NOT run on Windows): the Dispatch home on Windows is now `C:\Users\you\.dispatch` like the Mac (it was `%LOCALAPPDATA%\Dispatch`), so default agents run in `~\.dispatch\workspaces\default-agent` as the screen says. Nothing is moved from the old folder. The managed jcode still lives in `%LOCALAPPDATA%\Dispatch\jcode\bin`.
  Batch 5 (committed, installer rebuilt, NOT run on Windows): (1) "New folder" with no folder open was made in the machine root, which on Windows is `C:\`: it now goes in the folder the picker shows (your home). (2) A new session showed "No folder reported" until its first turn, because jcode lists no folder for it yet: the page now uses the folder the session was created in until jcode reports one. Both have a test that fails without the fix.
  Batch 6 (committed, NOT run on Windows): (1) Windows auto-update. The app reads the public `https://manager.dev.equal.in/get/latest-windows.json`, offers the existing "Update available" card, downloads the versioned installer it names, checks its Ed25519 signature against the same built-in key the Mac uses, then a detached script stops the app, server and bridge, runs the installer quietly in update mode (`/P /UPDATE /R`, data untouched) and starts the app. `scripts/release-windows.sh` builds, signs, uploads and copies to `/var/www/dispatch-get/`. The app now reports its real version (web/package.json), not `0.1.0-dev`. A copy installed BEFORE this build cannot update itself: it needs one manual install of the new `Dispatch-Setup.exe`. Smart App Control may still block the installer when it runs by itself (unsigned). (2) Folder names: a Windows path (`C:\Users\you\...\default-agent`) was split on `/` only, so the whole path showed as the name (likeliest cause of "default-agent shows my home folder"); fixed in the web UI and server. The server now logs `new session folder` (asked / using) and `session created` (asked / jcode reports) so a wrong folder can be traced from `server.log`.

-193. **Windows app (asked 18 Nov, built and published, run on one real Windows PC by the user, several fixes since)**
  Installer: `https://manager.dev.equal.in/get/Dispatch-Setup.exe` (the old `WorkManager-Setup.exe` link serves the same file) (20 MB, sha256 9ab7c773...cd1, UNSIGNED: on a PC with Windows 11 Smart App Control on it is blocked outright with no Run anyway (seen 18 Nov on a real PC), so it only installs after Smart App Control is turned off there. Fix is code signing every shipped exe (installer, app, bundled server) with a trusted-CA certificate: needs a purchase, and Azure Artifact Signing is not open to organisations in India). Cross-built on the Mac with `scripts/build-app.sh windows` (needs `brew install nsis llvm lld`, `cargo install cargo-xwin --locked`, the `x86_64-pc-windows-msvc` rust target). Backend split by platform: harness process control and named-pipe dial, ConPTY PowerShell terminal (runs unconfined, there is no Windows per-folder sandbox), DPAPI secrets file in place of the keychain, Windows system folders refused for agents. App name lives in ONE place, `backend/internal/brand` (Name = "Dispatch"; a release can override it with -ldflags -X); Windows folders (%LOCALAPPDATA%\\<name>, %APPDATA%\\<name>), installer product name, window title and id follow it. macOS and Linux keep their old folders (jcode-manager, .jcode-manager) so no existing data is orphaned. Windows jcode: the app downloads the pinned release (jcodeinstall.Tag = v1.0.1, SHA256-checked) into %LOCALAPPDATA%\\<name>\\jcode\\bin and puts that on PATH; the bridge is jcode's own jcode-harness-api-bridge.exe built from the same tag (the Windows CLI has no api-bridge command). Links open in the default browser through the shell's open_external command (the webview swallows window.open). Icon is the owl pet. Tauri shell has `tauri.windows.conf.json`, starts the server hidden with `-local-trust`. NOT in it: the pet (Bluetooth), WhatsApp window, menu bar (all Swift). Likeliest first-run problems: ConPTY terminal, jcode's Windows pipe name, taskkill stop. Published through the hub publish key; the `/get/` copy was made by hand over SSM (instance i-01df47b27d69646f5, ap-south-1, `/var/www/dispatch-get/`), so a new Windows build must be copied there again. Auto-update on Windows: see Batch 6 below.

-192. **Pet: same card with its actions in the chat, nothing left behind when the chat closes (asked 18 Nov, committed, NOT released)**
  (1) A card the pet would show (new mail, a routine that ended, a draft, an agent question, an approval) is now drawn in the chat as that same card with its buttons, while it still waits for you. Once you act on it or close it, it stays as plain words. (2) With the chat open no card or bubble is drawn beside the pet, and an agent's question is put away on the server once the chat has it, so closing the chat no longer brings it back as a bubble. (3) An approval still waits for you and shows beside the pet when the chat closes (it is blocked on your yes). Seen in the browser preview with a faked question and approval. NOT seen in the real Mac pet panel. Not covered: a card kept in the chat is lost on a restart (the words stay, the buttons do not), and the Mac shell's own bubbles were only tested through `__petState`.

-191. **Install by curl from the hub (asked 18 Nov, live on manager.dev.equal.in)**
  `curl -fsSL https://manager.dev.equal.in/get/install.sh | bash` downloads `https://manager.dev.equal.in/get/Dispatch.dmg` (0.1.257) and installs it. No sign-in needed to download: anyone with the link can get the app (the app still needs a work sign-in to do anything). nginx got a `/get/` block on the hub (backup `/etc/nginx/sites-available/work-manager.before-get-*`), files in `/var/www/dispatch-get/` (root owned, copied from the hub's releases folder). The DMG there is a COPY of 0.1.257: a new release does not refresh it, so it has to be re-copied after each release. Not yet run end to end on a clean Mac.

-190. **Undo on every reply, not only email (asked 18 Nov, committed, NOT released)**
  Slack, Teams, GitHub and Freshdesk replies were sent at once. They now wait 10 seconds like email, with the Undo note, and Undo puts your words back in the box. Not held: the assistant and tools (already approved), and Slack reactions. Tested in jsdom and a server test, and the web test fails when the flag is removed. Not tried against a real Slack or Teams account.

-189. **Shorter dock (asked 18 Nov, committed, NOT released)**
  Selected tab pill is 46px (was 52px), the dock's top padding is 4px and bottom 6px (was 8px each), and the active dot sits 2px closer. Seen in the browser preview only, not the real Mac window.

-188. **Active nav tab has room above and below (asked 18 Nov, released 0.1.255)**
  The selected tab pill is 52px tall (was 38px), so the dock is 88px (was 73px). Measured in a live preview. Not yet seen in the real Mac window.

-187. **Agents made simple: one default folder, no popup, a message box on the first page, a three-tab right pane (asked 17 Nov, built and committed on main, NOT released)**
  Asked: (1) choosing a folder when creating an agent is not smooth; (2) use ~/.dispatch/workspaces/default-agent for all default agents, not local-trust; (3) no popup, open the session directly; (4) the first page shows the message box with the default location and no group; (5) the right pane has only Tasks, Docs and Files, with settings to turn on Memory and Changes, nothing else, and Files is not an accordion.
  Built: (2) Every agent Dispatch starts without a folder named (a new session, a hand-over, the pet, a routine, a Codex or Claude Code session) runs in the one folder ~/.dispatch/workspaces/default-agent. It is created on first use. No more one folder per task under local-trust (old folders are left alone). A default location you set in Preferences still wins. The "same task twice in 3 seconds" guard now looks at the task as well as the folder, since all default agents share one folder (two different tasks started together both go through). (3) New session (the sidebar button, a group row's "+ session", the palette, Cmd+N) opens no dialog. It goes to the first page and puts the cursor in the message box. Type, Enter, and the session opens. A group row's "+ session" still files the new session into that group: the page says "Filed into <group>" under the box, with "don't file it". (4) The first page has the message box in place of the two door cards. It shows "default-agent" on the folder chip (it was "Folder") and has no group chip. Under it: Continue a project, Resume a session, Import one (Resume and Import are still a small dialog, nothing removed). (1) Choosing another folder: in the Mac app the chip opens the Mac's own folder dialog (a new chooseFolder handler in the native shell); in a browser it opens the in-app folder list as before. (5) The pane is three tabs: Tasks, Docs, Files. A gear turns on Memory and Changes as extra tabs (off by default, kept on this Mac). Limits, Context, Session facts, Instructions and the agent's Notes are gone from the pane. Files is the session's folder as a list (folders first, size on files, a path across the top to go back up, a file opens in place), with the old text search one tap away behind the magnifier.
  Checked: Go dispatchhome and agent-folder tests changed to the one folder (plus a guard-key test); full Go suite passes; web: new tests for the first-page box (default named, no group chip, no door cards, Filed-into note, links), App (New session opens no popup and focuses the box; Resume opens the picker), the pane (tabs, count, switches, kept, falls back to Tasks), Files (list, go in, breadcrumb, open a file, search, empty) and breadcrumbs; 10 mutation checks, all caught. Full web suite: the 3 failures seen were my own (a renamed chip label that two Handover tests looked for, and a new-email test that did not wait for the swap), both fixed; the two left under full load are known flakes that pass alone. Real page: opened the build on a database copy: first page shows the box with "default-agent" and no group chip; New session opened no dialog and focused the box; Resume opened the small picker; the right pane (with the session API faked in the page, since the preview has no jcode) showed Tasks, Docs, Files, the gear, the folder list, and turning Memory on added its tab and stored the choice.
  Not checked: the Mac folder dialog in the real Mac window (the Swift typechecks with the build's target, but I have not run the app with it); a real new agent started from the box and opened (the preview has no jcode to start one); the migration of older local-trust folders (not done, by design); Instructions is now only reachable as a full-width page tab, not from the pane. Known: the old pane's Limits (provider usage), Context (token use) and Session facts (including the copy-session-id button) are no longer shown anywhere in the app; if you want any of them back, say which and where.

-186. **The signature is Gmail's own, shown as Gmail has it, outside the editor (asked 17 Nov: "I want the signature to be exactly same as Gmail") (built and committed on main, NOT released; replaces the capping rule of 185)**
  Cause, found by measuring the real 0.1.252 reply box: the editor rewrites any HTML it holds. It dropped the logo's width and height (402 by 202 on screen where Gmail's signature says 200 by 100), split the signature into paragraphs, and turned spaces into &nbsp;. Every fix so far patched what the editor made of the signature; none could make it the same, because the editor is what changes it.
  Built: where the account's provider has a signature (Gmail), the editor holds none. The signature is shown under the editor as its own block, as the provider has it: a "-- " line, then Gmail's own markup untouched, the logo at its 200 by 100, on a light background so a dark logo reads. A small x on it (shown on hover) takes it off this message. It is on replies and on new email, and a new email follows "Send with". What is sent is the words you typed plus that same block (the server puts Gmail's own copy in, as in 183). An account with no provider signature (Outlook) is as before: the app's own text signature, in the editor. The capping rule of 185 is removed (nothing needs it now).
  Checked: measured in the real app's styles with Gmail's markup: logo 200 by 100 (the old way: 402 by 202); 8 page tests on the reply box and 3 on new email (the block is shown with the "-- " line and the logo's width and height; it is not in the editor; it is preferred to the own text one; Outlook keeps its own; arriving late leaves what you typed; what is sent carries the block byte for byte; the x sends none); 5 mutation checks, all caught; full web suite (3 load-only flakes, all pass alone) and the Go inbox and api tests pass. Not checked: the rebuilt app (not released yet), a real send, the Mac window. Known: the block is not editable in this box (to change a signature, change it in Gmail); a draft opened for editing and the forward box are unchanged.

-185. **The signature logo is drawn at Gmail's size in the editor (asked 17 Nov, after 0.1.252) (built and committed on main, NOT released)**
  Asked: "still my signature image is too big".
  Found: in the real 0.1.252 reply box the logo measured 402 by 202 on screen (the picture's own size is 400 by 200; Gmail's signature says 200 by 100). The editor drops the width and height the signature carries and draws the picture at full size, so what you see while writing is twice Gmail's. The last mail I could read from Dispatch (the Senthil reply) was sent before 0.1.251/0.1.252 were installed, so it says nothing about what a send now looks like.
  Built: a rule in index.css: a hosted signature logo (address has /mail-sig/) in the mail editor is at most 200 by 100. Tried on the live box first: 402 by 202 before, 198 by 100 with the rule.
  Checked: a test that the rule is in index.css with those limits; measured in the real reply box with the rule injected. Not checked: the rebuilt app (not released), a real send, the Mac window. If a mail you send from 0.1.252 still shows a big logo in Gmail or at the recipient, that is the send path and I need that message.

-184. **Gmail's signature in the new-email box, and the logo at Gmail's size (asked 17 Nov, after 183 was released as 0.1.251) (built and committed on main, NOT released)**
  Asked: "while writing email" the signature should come from the mail provider too; and "still the image is too big from Dispatch".
  Found: (1) The new-email box still showed the app's own text signature (I had left it, 183 said so). (2) On the real 0.1.251 reply box the Gmail signature does appear, but the editor holds its picture without the width and height Gmail gives it (`<img class="rounded-md ..." src=...>`), so the picture went out at full size whenever the page's copy of the signature did not match exactly at the end of the message; the swap in 183 only sized the logo when that match worked.
  Built: (1) New route GET /inbox/signature?conn=, and the new-email box reads it for each Gmail account in it. It starts with Gmail's signature and its logo, follows "Send with" when you change account (until you have written something), keeps what you typed when the signature arrives late, and sends the signature block like a reply does, so the server puts Gmail's own back. Outlook and an account without a signature keep the app's own. (2) On every send from a Gmail account, a picture that the account's own signature also has goes out with that signature's width and height (200 by 100 for yours), and the editor's own attributes (class, contenteditable, draggable) come off, whether or not the signature block was swapped.
  Checked: Go test that fails without the size fix and passes with it (mutation check run, it first passed by mistake and I tightened it); 2 page tests (the box shows Gmail's signature and not the app's own; the send carries the signature block and html); 2 page mutation checks caught; full Go suite passes; full web suite passes except 3 known load-only flakes which pass alone (21 of 21). Read the real 0.1.251 reply box in the browser: the signature shows, with the editor's picture lacking a size, which is what this fixes. Not checked: a real send, and the new-email box in the Mac window.

-183. **A reply starts with the mail provider's signature, and what Dispatch sends is what Gmail would send (asked 17 Nov) (built and committed on main, NOT released)**
  Asked: when replying, the default signature should come from the mail provider (Gmail). Then, comparing a mail sent from Gmail with one sent from Dispatch: the name was missing, the logo was too big, line spacing was too large; make the email sent from Dispatch exact.
  Found, by reading both real messages from Gmail: (1) From was the bare address (`bhargava@equal.in`), Gmail sends `Bhargava Chinthoju <bhargava@equal.in>`. (2) The editor writes a paragraph per line, which mail clients space far apart, where Gmail writes `<div>` lines with `<br>` for a blank line. (3) The editor rewrote the signature: it lost Gmail's signature wrapper, the "-- " line before it, the picture's width and height (so the logo came out full size) and the link colour.
  Built: (1) The reply box starts with the signature Gmail has for the account, with its logo, below an empty first line. It is read from the account's send-as settings through a new route, GET /inbox/items/{id}/signature, and replaces the app's own text signature, which stays the fallback (Outlook has none to give). If it arrives after you started typing, it takes the place of the starting signature and leaves what you typed. (2) On send, the server puts Gmail's own signature block back in place of the editor's copy, and turns the editor's markup into Gmail's: `<div dir="ltr">`, `<div>` per line, `<div><br></div>` for a blank line, no `&nbsp;`, the "-- " line before the signature, the logo with its width and height. The plain-text part is the words, then "-- " and the signature once. (3) From carries the account's display name from the same send-as entry, on replies, forwards, new email and drafts; a name is quoted only when it needs to be, as Gmail does. Replies, forwards and drafts all go through the same shaping; a draft saved by the pet or an agent got its signature in 182 and now the same name. If the signature is taken out of the box, nothing is added.
  Checked: a test builds the message from the same inputs through the real send path against a fake Gmail and compares its HTML to the HTML of the real "Test from gmail" message, character for character (From, multipart/alternative, signature block, "-- " line, logo size, text part); 6 Go mutation checks and 5 page mutation checks, all caught; the page's real output captured and used as the test's input; full Go and web suites pass (web 2,275). Not checked: sending a real email (I will not send mail to test), and the Mac window, so I have not seen the signature appear in a real reply box or your recipient's mail client. The new-email box is unchanged: it still shows the app's own text signature, and what it shows is what it sends.

-182. **Drafts carry your Gmail signature as HTML, and a draft shows as it will be sent (asked 17 Nov) (built and committed on main, NOT released)**
  Asked: drafts are not HTML enabled, so the signature images are not visible.
  Found: the drafts the pet and agents save were built from plain text alone, so they had no HTML part and no signature (a signature's logo is a picture, which needs HTML). I read five of your real drafts: every one had no HTML and no images, while your own sent mail and the mail you receive carry HTML and inline pictures. Separately, with "plain text" as your mail view, the reader also showed any draft as text, with its pictures blocked, until you pressed Load HTML and Load images.
  Built: (1) A draft saved for a new email or a reply now gets your own Gmail signature under the text, as HTML, the way Gmail does when it starts a draft: the signature and its hosted logo, and a plain-text copy of it for the text part. The signature is read from Gmail's send-as settings for the account the draft is from (the address's own entry, else the account's default), kept for 10 minutes, and added once. Your gmail.readonly and gmail.modify permissions already allow reading it (Google's documentation), so nothing to reconnect. The message text is escaped, never treated as markup. If the signature cannot be read the draft is saved as before. (2) A draft is shown in the reader formatted, with its pictures, whatever your mail view is; a message from someone else still follows your choice, and its pictures stay blocked until you allow them.
  Not covered: Outlook (its API has no signature, so an Outlook draft is unchanged), and drafts that already exist (they stay as they were: open one with Edit draft and it keeps what it has). The app's own Toolkit, Writing signature (plain text, kept in the app) is separate and is still used when you write a reply yourself.
  Checked: Go tests with a fake Gmail (the right account's signature, the default fallback, no doubling, escaping, kept 10 minutes, unreadable gives the old draft) and the real pet and agent tools end to end, 8 mutation checks all caught; web tests for the reader and 3 mutation checks; full Go and web suites pass. An older draft test said "never sends" by looking for the word "send" in any call, which the settings read now trips: I made it exact, and checked it still fails on a real send. Not checked: a real draft in your real Gmail (I will not write to your mailbox to test), so I have not seen your actual signature come through. The logo is Gmail-hosted, so it may be blocked in the Mac window if the app's image policy blocks Google's image host: tell me if a signature logo still does not show.

-181. **Choose what may interrupt you: a switch for each kind (asked 17 Nov) (built and committed on main, NOT released)**
  Asked: the pet is too noisy, with a lot of notifications: let the person switch off what they want to switch off.
  Found (from the Mac's own notification log, about 2,600 banners over 6 days): 480 "an agent is done", 363 "an agent has a question", 232 "a step failed", 1,303 new messages. The pet and the banners each had one on/off switch, so there was no way to keep agent questions and drop every finished turn.
  Built: Preferences, Notifications, "What may interrupt you": a switch for each kind, kept on this Mac. Nine kinds: a new message arrives, an agent asks you something, an agent finishes, an agent hits a problem, a draft is ready, a routine finishes, the morning briefing, a meeting is about to start, you join a call. Plus "Quiet mode: all off" and "Turn everything back on". Each is on until switched off, so nothing changes by itself. A kind switched off makes no pet card, no hop, no system banner and no in-app toast; the pet stops even looking for it. A card already up goes at once when you switch it off. The thing itself is untouched: the message is in the Inbox, the answer is in its agent, the draft is in the drafts list. The same switches govern the pet and the macOS banners (a finished turn, a question and a problem are classified once, so a turn that finished with failed steps counts as a problem). A send an agent is waiting for you to approve has NO switch and always shows, because the agent is stuck until you answer.
  Checked: 26 new tests driving the real pet window, the Inbox banner and toast and the real Preferences screen; mutation checks on every gate (14, all caught after I added tests for three gaps the first run showed); the real page: the switches list and save, Quiet mode flips all, a meeting card disappears and stops being looked for when its switch is off. That run found a real bug (switching meetings off and back on lost the reminder, because it is shown once per meeting): fixed and pinned by a test. Text is 12px or more (the group headings were 11.5px and are fixed, with a test). Full web suite 2,266 pass.
  Not checked: the Mac's floating panel itself (same page, but I cannot drive that window), the macOS banner for an agent on a real Mac, and the phone. Not built: a limit on how many cards per hour, a digest instead of cards, and a per-agent "is done" choice. Say if you want those.

-180. **A curl installer for Dispatch, with no "developer cannot be verified" dialog (asked 17 Nov) (built and committed on main, NOT released)**
  Asked: a fresh install asks for Mac security permissions: how to avoid that, as a script run with curl.
  Built: `scripts/install-dispatch.sh <dmg-url-or-path>`. It downloads the disk image with curl (which does not set the quarantine flag that triggers Gatekeeper), checks it, copies Dispatch.app to /Applications through a staging folder, clears the quarantine flag on the app, verifies its signature, swaps it in, and opens it. It refuses to replace a running Dispatch, an Intel Mac, a bad link (a 404, or a login page instead of a file) and a damaged download, and it leaves nothing half-installed.
  Does not remove: the permissions the app asks for when you use a feature (microphone, speech, Keychain, Bluetooth, screen). Those are asked on first use by design. Only a paid Apple Developer ID and notarisation removes Gatekeeper for a browser-downloaded copy without the script (docs/ADR/008).
  Checked: the real 0.1.248 disk image into a test folder: a file flagged by Safari ends with no flag, signature valid, no leftover mounts; the real curl path from a local web server; a 404 installs nothing; replacing an existing copy works; a missing path, a file that is not a disk image and no argument all fail with a plain message; the running real app in /Applications was refused and untouched. Not checked: a second, clean Mac (this one has the app already), and a download from a real shared link.

-179. **Done from the pet's bubble now shows at once in the main window (asked 17 Nov) (built and committed on main, NOT released)**
  Asked: when a new message arrives, the pet's bubble has Done, but clicking it does not actually mark it done.
  Found: the pet's Done does save (a Done from the pet reached the server and stayed done in 30 of the last 33 cases in the real database, including one a minute before the report), but the pet runs in its own window and the main window was never told. Its list kept showing the message as waiting until its next scheduled read (30 seconds, and refocusing the window does not read), so it looked as if Done had done nothing. The pet's Done is a plain item update, not an assistant tool, so it did not send the "inbox changed" event that tools send.
  Fixed: changing an item's status (done, snoozed, reopened) now announces the change to every open window, which then re-read the Inbox. Reading a message, and a change that fails, announce nothing.
  Checked: a Go test and 2 mutation checks (no announcement, and not listed as an inbox-changing tool); full Go suite; on the real page with a database copy: the main Inbox dropped the message 0.9 seconds after the done request. Not checked: the Mac's floating panel itself (it runs the same page, but I cannot drive that window), and the 3 older pet Dones that came back to pending (12, 13 and 15 Nov): a reply or a new message on the thread reopens it by design, but I did not confirm that for those three. If Done still does nothing when you click it in the bubble, tell me what the bubble does (stays, errors, closes) and I will look at the panel itself.

-178. **Calendar invites: the pet and agents can create them, after you approve (asked 16 Nov) (built and committed on main, NOT released)**
  Asked: why the pet says "I can't create calendar invites" (it could only read the calendar).
  Built: a new tool, `calendar_create`: account, title, start and end (with offset), guests, description, location, and an online option (Meet for Google, Teams for Outlook). The provider emails each guest its own invitation from your address (Google sendUpdates=all, Outlook's own). It is a "send": held until you approve it in Dispatch, and the approval names the title, the time and every guest. A read-only agent is never offered it. Input is checked before anything is sent: a title, a start and end with offsets that last a day at most, valid guests once each (50 at most), a real connected account. POST /api/v1/calendar/events is the same path for the app.
  Needs new permission: Google calendar.events and Microsoft Calendars.ReadWrite, asked when you connect. Accounts connected before say "reconnect this account in Preferences, Connectors to let Dispatch create invites". Outlook refresh asks for it first and falls back to what the account had, so drafts and Teams replies keep working for an account that has not reconnected.
  Not built: Accept, Maybe and Decline on an invite email (D3), and the pet's own prompt and the card that shows the approval for an invite (the approval uses the existing card).
  Checked: Go tests against fake Google and Graph servers (both providers, guests once, UTC, call links, bad input never reaches a provider, reconnect message, held until approved and not created when declined, read-only never offered, scopes); full Go suite; mutation checks on guest emailing, the approval hold and the refresh fallback (all caught). Not checked: a real Google or Outlook calendar (I will not create an invite that emails real people to test), and whether the Microsoft app registration in your tenant allows Calendars.ReadWrite without an admin (if not, sign-in falls back to the basics and says so).

-177. **The drawer closes on a click in the message list; the dock's selected tab is narrower (asked 16 Nov) (built and committed on main, NOT released)**
  Asked: with a message open in the right drawer, a click outside did not close it; and the selected rectangle in the bottom nav should be narrower.
  Why: 0.1.247's close rule left the whole message list alone (it is a listbox), so a click on the list never closed the drawer. Only a click on a message row should keep it open (it switches message).
  Built: the list away from a row (a heading, the gap) now closes the drawer. The nav's selected rectangle hugs its icon and word: 53px wide on the real page instead of 68px; the words still fit.
  Checked: tests and 2 mutation checks for the list rule (caught), a test and a mutation check for the dock width; the real page in a 1300px frame with real events: a click on the list edge, the list panel and the main page close it, a row to a row keeps it open; dock slots measured at 53px with every word inside. Not checked: your Mac window (0.1.247 may still be what runs there until it is installed).

-176. **The right drawer closes when you click elsewhere (asked 16 Nov) (built and committed on main, NOT released)**
  Asked: when the right drawer is open, a click on other places should close it.
  Why: the Inbox's message drawer (under 1500px wide) has no backdrop, so it stayed until you pressed its Close or Esc.
  Built: a click anywhere else in the app closes it. It stays open when you click inside it, on the message list (a row switches the message), on a menu, dialog, picker or tooltip, or on anything drawn outside the app (toasts, system dialogs). The side panel that opens from a view row already closed on a backdrop click. From 1500px up, where the three panels sit side by side, nothing changes.
  Checked: 2 tests and 5 mutation checks (all caught after fixing a weak test); full web suite 2,227 pass; the real page in a 1300px frame with real events: opening, switching row, clicking inside, opening More and clicking its menu all keep it open, a click on the page header closes it. Not checked: the Mac window itself, and every popup in the app (an unusual one that is not a menu, dialog or list would close the drawer: tell me which and I will exempt it).

-175. **Reader buttons on one row, Reassign as an icon, no shortcut letters (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: was the agent name wrapping finished; Reassign as an edit icon to save space; at a narrow width all buttons on one row, with the shortcut keys removed from the buttons and "Move to Inbox" shortened to "Inbox".
  Answer: yes, the wrap was done in 0.1.245 (a long name wraps to two lines in a 14rem button). It was not in your screenshot because that agent's name is short.
  Built: the action row never wraps (it was set to wrap in the simple layout). Reply, Inbox, Snooze, Make it a task and Hand to agent no longer print r, e, s, t, h on them: the letter is in the tooltip, and the keys still work. "Move to inbox" is "Inbox" (tooltip: Move to inbox (e)). Reassign is a transfer icon button with the words as its label and tooltip.
  Checked: 2 new tests, 1 updated, 4 mutation checks (wrapping, label, a shortcut letter, the Reassign icon); full web suite 2,225 pass; the real page at 560px: one row, no shortcut letters. Not checked: the agent chip with Reassign in the real page (no item in my database copy has one), and your Mac window. A 14rem chip plus 4 buttons and More may still not fit in about 520px: tell me if it still wraps or clips.

-174. **Outlook drafts get Edit, Send and Discard (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: drafts for Outlook showed no Send, Discard, Edit or any option.
  Why: the draft routes and the reader's buttons were Gmail only. An Outlook draft was marked "Draft" and nothing more, because its message id was not passed on.
  Built: Outlook drafts open (recipients, text, formatting, files), save back in place (still a draft in Outlook), send as they stand, or are deleted, through the same buttons and routes as Gmail's. Only a message Outlook marks as a draft can be changed, so a received email can never be deleted or sent by these routes. The "include earlier emails" choice is not shown for Outlook, since an Outlook draft already holds them. Needs Mail.ReadWrite: without it the error says so and to reconnect.
  Checked: Go test against a fake Graph (open, save with a dropped, kept and new file, save and send, send, delete, a received message untouched, a gone draft) and 2 mutation checks; a web test and 1 mutation check; full Go suite and the web suite. Not checked: a real Outlook account (I will not change or send your real mail to test), and whether this sign-in has Mail.ReadWrite.

-173. **Drop a file on any composer to attach it (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: dropping a file on a message should attach it.
  Built: a "Drop to attach" zone around the mail editor, the Slack composer and the New message dialog (with an attach button). In mail a dropped file is now a real attachment (before, it went into the body as a data: chip), pictures stay inline. Teams, GitHub and Freshdesk composers say plainly that they cannot take files. A window guard stops a file dropped on nothing from replacing the app. Slack files go through the existing /inbox/slack/message files support.
  Checked: 21 tests and 10 mutation checks; the real page with real DragEvents in mail: overlay covers the composer, text drop, strip drop and picture drop attach, the body stays clean, a drop on the reader does nothing. Full web suite passes except the known load-only flake. Not checked: a real Finder drag (scripted events cannot show the cursor), the Slack and New message drop on the real page, an actual send to Slack.

-172. **A long agent name wraps in a narrow button, in the reader's actions and in the AI panel (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: when the agent's name is long, the chip pushed onto its own line under Reply, Done and Snooze; wrap the name so the button is narrower, and do the same in the AI panel.
  Cause: the agent chip was one line, up to 22rem wide, with the name cut by an ellipsis; a long name made it so wide the row had no room and wrapped it under the actions. The AI panel's "Hand to <agent>" button was 20rem.
  Now: both are at most 14rem wide and the name wraps inside them (two lines in the chip, three in the AI panel, then cut), the button grows taller instead of wider, and the whole name is the tooltip (the chip's used to leave it out).
  Measured in the real page with a 100-character name forced in, at the toolbar width in your screenshot (684px): new chip 210px wide and 44px tall, the whole toolbar one row of 44px; the old chip 554px wide, pushing the toolbar to three rows of 101px. The AI panel button is 210px wide and 3 lines (it was up to 320px), and the sender beside it is not squeezed.
  Checked: 2 new tests, 6 mutation checks all caught, full web suite (the one failure, TitleRows, is the load-only flake and passes alone).
  NOT checked: how it sits at widths narrower than 520px (there the toolbar wraps to a second row for any chip, as before, 80px tall), and a name with no spaces (break-words should split it, tested only as a class).
-171. **Toolkit (was Library), one account, wider popups, the first real sign-in (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: say why the hub card showed "pulled 1/1/1" and no upload; how to delete a duplicate Mac; rename Library to Toolkit; start the first sign-in test; one sign-in for Hub, Dispatch Workspace and pairing a phone; move the day-to-day tools into Toolkit and decide what stays in Preferences; popups crossing the view, so cap their height and widen them, and widen the right drawer.
  Pulled 1/1/1: a bug of mine. Nothing was ever pulled (the hub has no setup file yet, the table is empty), and a Go zero time is year 1, which prints as 1/1/1. It is now absent, and the card says "Your company has not published connection settings to the hub yet". There is no upload on a Mac on purpose: upload is the administrator's, on the hosted page (Preferences, Hub), so a Mac only pulls.
  Duplicate Mac: found by comparing token hashes (read only): `hd_e0f3b0c1ec8fd193` (0.1.240, created 01:26:00, last seen 01:26:00, never used again) is the leftover; `hd_102ab777eeb53eb9` is this Mac's live one. NOT removed: ending one needs an administrator signed in on the hosted page (Preferences, Hub, Macs signed in, Sign this Mac out), and I will not use the server's database or a sign-in that is not mine to do it.
  Toolkit: the dock, the page title, the rail and every sentence that said Library now say Toolkit (the area id stays `library` in URLs, saved state and the pet's tools, so nothing old breaks). Groups and Writing (greetings, signatures) MOVED here from Preferences, in the order Routines, Groups, Schedules, Templates, Writing, Docs, then Advanced (Skills, Memory, Activity). An old link to /preferences/groups or /preferences/writing opens them in the Toolkit. The test for a row: would you open it to be faster today, or to configure the app once? Kept in Preferences on purpose: Connectors, Inbox, Notifications (set once), AI access and Privacy (safety, not to be changed by accident), Phone and devices, Appearance, Updates, Your pet, Agents.
  One account: Preferences, Account is now one card for you (signed in once, to the hub), with the workspace as a line under it only when this Mac has one (and a single "One more step" button if not yet joined), one Sign out for both, and Your devices below: this Mac, and the paired phones with Unpair and a way to pair another. NOT merged, deliberately: the hub and the workspace are two sign-in services (two Cognito pools), and a phone pairing is a code, not a login. Merging the pools is an identity migration that could lock people out and needs its own plan.
  Popups: the shared Modal is now never taller than the window (its body scrolls, header and footer stay), grows on wide windows (lg 672px, xl 896px, new 2xl 1024px), and the New view wizard keeps Back and Create stuck to the bottom; drawers grow on wide windows (md 520, lg 680, xl 880) and the Inbox's own right panel is wider (54rem cap, leaving 20rem for the list). The message and task drawers are one size larger.
  The first real sign-in FAILED, and the cause was a bug of mine: the Mac starts asking the hub about its sign-in the moment it makes the link, the hub does not know it until your browser opens it, and the app took that first "I do not know it" for "it ran out" and gave up at once (the hub's audit shows your login did arrive 5 s later, approved). Fixed: an unknown sign-in is "not yet" for 15 minutes, then really over. Reproduced in a test first.
  Checked: UI library 109 tests and 5 mutation checks; 2,199 web tests, Go suites; mutation checks on the Account page (7), the sign-in grace (2) and the new popup rules; the real page on a database copy showed the Toolkit order, the dock word, an old /preferences/groups link landing in the Toolkit, the popup fitting a 929px window with the Create row still reachable at the end of 1,100px of extra content, and 840px wide at 1861.
  NOT checked: the first real sign-in again with the fixed build (needs the new app, so after you release), a real stranger being asked to wait and approved, the Account page signed in (the preview has no hub token, so I saw the signed-out view and tested the signed-in one in code only), the workspace row against a real workspace pool, the popups on a phone width.
-170. **Typing to the pet was jittery; it now works like an agent's message box (asked 15 Nov) (built and committed on main, NOT released)**
  Why: the pet's box was a controlled field, so every letter re-rendered the whole chat (every message, proposal and menu), and its auto-grow wrote the height twice per letter and forced two layouts. An agent session's box is uncontrolled (the browser owns the text) and re-renders only when the box goes from empty to something.
  Now: the pet uses the same `useComposerDraft` as sessions (not saved across a reload: a quick question is not a draft), the wand reads the box directly, Enter sends exactly what is in the box, and the height is written only when it has to change (`fitBox`: typing forward on a line writes nothing; it grows when the text stops fitting, up to 220px, and shrinks on a deletion).
  Measured in the real page on a database copy, 25 letters typed with real input events: before, 50 style writes and 25 child-list changes inside the textarea per 25 letters plus the chat re-rendering on each (50 commits in the test); after, 0 chat commits while typing, the only other changes are 3 attribute updates on the wand and Ask button when the box first goes from empty to text. Per-key time was already small (median 0.1 ms) on this fast Mac, so what you felt is the re-render and double layout under load, which I removed rather than measured on your window.
  Checked: 8 new tests (one proves the old box fails them: 50 commits where 0 are allowed), 9 mutation checks all caught, all pet suites and the full web suite pass (one load flake, TitleRows, passes alone).
  NOT checked: how it feels in the installed Mac window on a busy machine, and a very long paste (the 220px cap is tested only with a faked height).
-169. **Opening a connector while a view is open (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: with a view open, clicking Gmail did nothing; by default a connector should show "Waiting on you".
  Cause: connector rows only changed the filter, and an open view is separate state that stays on top; they also kept whatever view you had been in (Done, Drafts).
  Now: a connector, any of its folders, a starred folder, More folders and a chat list all close the open view and the brief and show that connector's Waiting on you (a folder stays as a narrowing of it). The real page, on a database copy with a view open from Done: Gmail closed the view and showed Gmail, Waiting on you (175 messages there, not Done's 804).
  Checked: 5 new tests covering all five click sites, 7 mutation checks all caught (three survived until I added tests for starred, More folders and chat lists). The first test of those exposed a wrong stub of mine, not an app bug.
  NOT checked: the installed window, and Teams or Outlook rows by hand (same code path).
-168. **A row of a view opens its message in a right drawer, not the whole Inbox (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: when a dashboard (or a plan) lists Inbox items, clicking one should open that item in the right-hand drawer instead of taking over with the Inbox item; the drawer carries the link to open it in the Inbox.
  Now: a click on a dashboard row, or on a message link in a plan, opens a drawer on the right (the same message card the Task drawer uses: who wrote, what they said, the state, Open in Inbox, and Open in Gmail/Outlook/Slack and so on). The view stays on screen behind it. "Open in Inbox" closes the drawer and only then opens the message in the Inbox. A message that has left the Inbox says so. Looking marks, moves and sends nothing.
  A real bug found by looking at the real page: my link allow-list rejected `=` and `@`, which real ids use (106 of 2,278 Outlook ids end in `=...~2`, 19 Teams ids carry `@`), so a dashboard row to such a message had its link silently removed and did nothing. Both the browser and the server cleaners now allow them (and keep the id whole through encoding); tests use real-shaped ids.
  Checked: Go and web suites (2,174 web); 8 mutation checks on the drawer rules (one survived, a redundant wording, which I removed instead of testing); an older integration test that asserted the old behaviour was rewritten to the two-step one. In the real page on a COPY of the database with two real items (an Outlook one with `=~2` and a Gmail one): the row opened a 420px drawer on the right with the message and its two actions, the dashboard stayed at full width behind it, the Inbox was untouched, and "Open in Inbox" closed both and opened the reader.
  NOT checked: the drawer on a phone width, and a Slack or Teams message in it (only Outlook and Gmail were tried). The drawer shows the latest message of a thread, as the Task drawer does, not the whole thread.
-167. **Every view can be removed (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: "closable" meant removable: a person must be able to remove the view they just made. Before, the only way was an "Unpin" link hidden inside the view's settings, there was nothing on the bar, and it kept the page behind.
  Now: a trash button on EVERY view row in the left bar (both layouts, always showing on a phone where there is no hover) and a Remove button in the view's own header. Both ask first. A view made from a brief (which owns its page) offers "Keep the page in Docs", unticked, so by default the page goes with it; a page that was pinned from Docs is the person's own and is never removed. If the removed view is the one open, the page is left. The server only removes a page the view made, refuses someone else's view (404), and writes every removal to the audit log (what, and whether the page went too).
  Checked: 4 new Go tests with 5 mutation checks (the ownership one first passed for the wrong reason, a second user was really the first, so I rewrote it to prove it and re-ran the mutant); 8 new web tests with 8 mutation checks (one survived, a hidden button, and the test was strengthened); full suites pass (Go, 2,171 web). Real binary on a COPY of the database through the real UI: made two views, removed one with its page and one keeping it, and the server then showed the first view and page gone, the second view gone and its page kept, and both lines in the audit.
  NOT checked: the installed Mac window, and a phone (the always-showing button is checked as a class, not on a device). Removing a view does not move it to a bin, so there is no undo except that "Keep the page" keeps the work. Today's brief already had its own remove button and is unchanged.
-166. **My views as dashboards: Plan or Dashboard, AI Write on the prompt, a calmer header (asked 15 Nov) (built and committed on main, NOT released)**
  Asked: views are really HTML dashboards, so offer Plan or Dashboard when creating one; each category a widget with relatable icons and colors; think like a perfect UX designer and improve the prompt; an AI Write option that shows what the user said and, on Write, enhances it, and the view's prompt is appended when the agent is given the work; the Close button next to Refresh looks odd.
  Format is the document's own kind (html is a dashboard, markdown a plan), so no migration and old views stay plans. The wizard's first step has Dashboard (default) and Plan cards; Write sits beside "Or say it yourself" and beside the prompt on the Check step. Write shows a SUGGESTION under the person's words with Use this and Keep mine, never overwrites, and a suggestion made for older words is not offered for newer ones. The designer's brief (a fixed block: title bar, a row of summary tiles, one card per category with a round colored icon badge and a count, rows that open the message, a friendly empty line, a hue per meaning, light and dark through html[data-theme], no scripts or outside files, never invent an id, count or date) is added by the app when the pet is asked, after the person's own words, so a dashboard looks like one whatever was typed. The header: the toggle is now "Settings" / "Hide settings" (never "Close"), and the row leaves room for the panel's X.
  Safety: a dashboard is drawn in the panel (a shadow root, not a small frame) so it fills the width, follows the theme and a row opens its message in one click. The server cleans what the pet writes (HTML only, no script, event handlers, forms, frames, remote files; a reply that is not a page is refused and the last good one stays), and the browser cleans it again from an allow-list before drawing.
  Checked: Go api and store suites (12 new tests, 10 mutation checks on the server rules, all caught); 2,163 web tests (new: cleaner, renderer, wizard format and Write, view page, header), 13 mutation checks, two real gaps found and closed (a link-blocking belt and the plan-with-html-doc case). A real run on a COPY of the database with no keychain access: a dashboard view was made, the REAL model rewrote a short prompt into five categories plus summary tiles in 14 s (it kept the person's words and asked for no colors or layout), and the REAL pet wrote a 4.5 KB page with 4 widgets, 4 tiles, emoji badges, a hue per widget, no script, no handlers, no outside references, drawn at 4 across in dark mode with the X 19px clear of the last button.
  NOT checked: a dashboard built from REAL inbox data (the isolated preview has no read tools, so the pet honestly wrote "I could not read your tasks" and used "?" for counts, and invented nothing); what a dashboard looks like on a narrow window or phone; the installed Mac window (screenshots fail here, so I measured the page instead of looking at it); existing views are NOT converted (change one by making a new view). Not built: turning an existing plan into a dashboard, a gallery of looks.
-165. **Updates, sign-up and the setup file come from manager.dev.equal.in, not GitHub or git (asked 14 Nov) (built and committed on main, NOT released, NOT deployed to the server)**
  Asked: updates from the hub, never ask to install git; after first open ask for the domain (filled in) and to sign in; who may use it is kept on the hub, anyone else can request; the connection credentials JSON is pulled from the hub by itself, with an audit of who logged in and who pulled it.
  Server (hosted Manager, `api/hub.go`, migration 55): a list of people (approved, requested, denied, revoked), the Macs each signed in on, and an append-only audit (login, access requested, decisions, every setup pull with the file's fingerprint and the caller's address, every update check and download, publishes, refused tokens). A Mac signs in through the same Google and Cognito sign-in as the Manager; anyone with a verified address may ASK, only an approval gets a token. A person who is revoked loses every Mac at once. The setup file is kept sealed. The release script publishes the package and then latest.json with a publish key.
  Mac (`hubclient`, the updater, `HubSignIn.tsx`): first open shows the domain (from the app's Info.plist, passed as JCM_HUB_DOMAIN, because the server binary must carry no company names) and Sign in; a person not on the list sees "Access requested" and the app waits and moves on by itself when approved; the setup file is pulled on sign-in and every 4 hours and applied only when its version changed. The updater no longer has any GitHub, `gh` or git code (a test checks the source for it). `mac/release-update.sh` publishes to the hub; GITHUB_RELEASE=1 keeps a GitHub copy.
  Checked: Go store, api, update and cmd/server suites; the Mac's whole first run against the real hub handlers and a fake Google (ask, wait, approve, sign in, pull, new version, removal); 7 mutation checks on the access rules (all caught); the real binary on a copy of the database and a hosted-mode run with a 24.6 MB package (wrong and missing key 403, bad name and bad manifest 400, stored bytes identical, refusals audited); 2,128 web tests.
  DEPLOYED to manager.dev.equal.in on 15 Nov (asked "yes both"), through SSM with the prod_admin profile: new binary (sha256 c2eca0f4...), first run as a dry run on a copy of the live database on a spare port (migration 55 applied, 10 existing users became approved members, refusals audited), then the swap with a rollback armed. Backups on the server: `equal-work-manager.before-hub-202611150117`, `manager.db.before-hub-202611150117`, `/etc/equal-work-manager.env.bak-hub-202611150117`, `/etc/nginx/sites-available/work-manager.before-hub`. JCM_HUB_PUBLISH_KEY was generated on the server (kept in the env file; a copy is in ~/.config/work-manager/hub-publish.key on this Mac, 0600). nginx got the publish block (a 27 MB upload now reaches the app and is refused 403 without the key, where before it was a 413). The 0.1.239 package was published to the hub as a real check (24.6 MB, bytes identical); latest.json is NOT published, so no Mac is offered anything yet.
  Admin page built (Preferences, Hub, in the Admin group; hosted Manager only): people waiting with Approve and Deny, people with Remove access and Allow, add someone before they ask, Macs signed in with Sign out, upload of the setup file, and the audit in words with a History filter per person. 9 tests.
  NOT done: (1) the real setup file is NOT on the hub: Upload needs an administrator signed in to the hosted Manager's page (the publish key does not allow it, by design), so do it once from Preferences, Hub, Upload (the file is exported and waiting at ~/.jcode/scratch/hub-deploy/setup.json, 0600, delete it afterwards); (2) latest.json for a new release is not published, and the first hub-based release must be installed by hand since 0.1.239 and older look at GitHub; (3) the sign-in through the real Google and Cognito was never completed end to end here (only the redirect to Cognito was seen), so the first real sign-in is the real test.
-163. **UX pass: dock, Library, Preferences, Inbox layout, reader, editor (asked 14 Nov) (built and committed on main, NOT released, not installed; waiting for your "go")**
  Dock: Sessions is now Agents (the internal id and URLs are unchanged). Admin is gone from the dock: its sections are in Preferences, under an Admin group.
  Library: Routines, Schedules (Mac app only, as before), Templates, Docs, then a folded Advanced group (Skills, Memory, Activity), remembered, opening by itself when you are in one of them. Name: not changed, proposals are in the chat.
  Preferences: now an area like the Library (left panel and page, URL /preferences/<section>), not a dialog. Old /admin/* and /people/* links land on the matching section. Groups: You (Appearance, Updates, Account with Sign out), Inbox and mail (Connectors, Inbox, Notifications, Groups, Writing), Agents and AI (Agents, AI access), Your pet (the picker, memory, Sleep), Privacy, This Mac and devices (Dictation, Phone, Keyboard shortcuts), Admin (Users and Teams hidden in the Mac app; AI Providers and Server stay).
  Inbox: left bar is flat (four items, a Conversations group, My views with Today's brief; no Bookmarked, no More fold), any item can be dragged to the top or into the group (or Alt and the arrows); list header has no count, undo and redo are buttons, Sync and Focus under a vertical-dots menu, List/Grouped/Map in the tab row; under 1500px the message is a right drawer over the list (Esc closes), with a Close button on every view and minimum widths; reader top row has Star and Open in <app>, Snooze is back, More is vertical dots; the AI panel hides (it no longer records a dismissal) and returns from More; mail opens as HTML by default (Preferences, Inbox) and asks once if you keep choosing plain text.
  Editor: the AI write button is an icon and a word at the right end of the formatting row in new mail, reply and forward; typing @ lists people from your contacts (the same source as the To field) and writes the address as a link.
  UI library (separate repo, committed a4734e4): RichTextEditor got toolbarEnd and mention.
  Checked: 2,092 web tests and the lib's 106 pass, with mutation checks on every new rule. In a real browser on a COPY of your data: the dock words, the Library fold, the Preferences groups, Users and Teams never appearing, the drawer under 1500 and three panels over it, the reader header, and the real editor's wand sitting in the toolbar at the same height as Bold, and the @ list with your real contacts. Not seen in a real window: drag and drop of rail items by mouse, the Mac app itself, the phone width after these changes, the guide cards.
  Not done: renaming the Library (waiting on your pick), the phone header and bottom bar, the Gmail signature. The two helper agents I started for this never ran, so I did all of it myself.
-162. **A simpler Inbox for first-time users (asked 14 Nov) (built and committed on main, NOT released, not installed; waiting for your "go")**
  Why: you asked me to think like a lead designer. About 45 controls were open at once. Research and the proposal are in `docs/INBOX-SIMPLER.md` (from four web searches, not a user study).
  Simple is the default for everyone. Preferences, General, "Inbox layout" has a "Show everything" switch that puts the old layout back. Nothing was removed, only moved under More.
  Built and tested: (1) two tabs, For you (You plus Mentions) and Other, with a server-side `foryou` tab and counts; an older server is filtered on the client. (2) Reader header is Reply (r), Done, Hand to agent and More; Snooze, task, star, archive, delete, everything-with, mute and open-in are in More. (3) List header: undo, redo, sync, layout and Focus are under one ... menu; a failed sync still turns it amber and says why. (4) NEW "Always show <name> in For you" (reader More, only on mail in Other): `POST /inbox/items/{id}/always-for-you`, stored as the preference `inbox.alwaysSenders`, undoable, audited. It makes that sender count as yours everywhere (list, tab, counts, notifications). (5) Left bar is four rows (Waiting on you, Later, Waiting on others, Done) plus a More fold with the rest; Tasks left it; More opens itself when you are somewhere that lives in it. (6) The dock has words under the icons (12px, wide screens only). (7) A four-card guide, shown once, with a ring on the real control; reopen from Preferences. (8) An empty For you says how many are in Other and offers a button. (9) At 820px the left pane starts folded (until you choose), the reader buttons wrap and the count stays on one line.
  Checked: 2,027 web tests and the Go api, inbox and store packages pass (one voice test and a few load-sensitive ones fail only in the full run and pass alone). Mutation checks were done on each new rule. Looked at in a browser on a COPY of your real database at 1280 and 820 wide, and the ... menu opened with a real click. Not seen in a browser: the guide cards, the phone at 390 width after these changes (earlier frame looked right), the real Mac window.
  Not done: the Gmail signature on new mail and replies (the token can read sendAs, the manual signature box is empty on all 3 accounts); a phone one-line header, 44px rows and a bottom action bar; the tablet left-bar strip (the pane folds instead). The installed app is a local build from 13 Nov and does not have any of this. A recording was live at last check, so no restart was done.
-161. **Sleep: a nightly tidy-up, so the pet and agents stop leaving clutter (asked 6 Nov) (released in 0.1.228, installed 6 Nov; first nightly run not yet seen)**
  Why: thousands of one-shot pet sessions (4,874 older than 3 days, 183 MB) and 122 agent tasks left open (82 over a week old) that were really finished.
  Step 1 (built, tested, dry run on a copy of the real data): `api/sleep.go`. Plan/page tasks idle 14+ days in a quiet session are closed (closed_by "sleep"); the pet's old one-shot sessions and empty sessions are MOVED to `~/.jcode/sleep-quarantine/<run>/` (never deleted, 30 days, with a manifest). Never touched: your own tasks, anything you decided, the pet's chat session, running sessions, sessions under 3 days old. `GET /sleep`, `POST /sleep/run {dryRun}`, `POST /sleep/undo`. Runs about 03:30, or soon after opening if a night was missed.
  Dry run on a copy of the real data: would close 44 tasks (7 sessions), move 4,883 sessions (4,874 pet, 9 empty, 183 MB).
  Screen (built): Preferences, Your pet, Sleep: Preview, Run now, Undo last run.
  Memory pass (built, same run): removes one-word entries ("Yes", "No"), near-copies wholly inside a better memory (never when a number/id or a "not" differs), and lines Dispatch itself saved that read as standing orders or secrets; lines other programs saved are only flagged. A copy of each changed file is kept, and Undo puts every removed entry back by id. On a copy of the real memory folder: 967 removed of 12,855, every file still parsed, and Undo restored all 967 identical to before. Two checks with a mutation each: numbers, negations, who wrote it.
  Skill miner (built, weekly): clusters real work sessions (not the pet's, tests or temp folders) whose opening requests match on 2+ days, asks the model whether it is a skill, and queues a draft under Sleep for you to read, Add or reject. Emails, ids and secrets are scrubbed; nothing is installed until you approve; an existing skill is never overwritten; a judged habit is not asked again. On the real sessions with the real model: 4 habits found, 2 drafts queued, the rest judged not a skill or already covered; the skills folder was untouched. Six mutation checks.
  Also fixed: `go test` had leaked 72 real jcode sessions into ~/.jcode; tests now refuse to start a real jcode.
  Pet brief (built): triage and filing now read the pet's notes (people, clients, habits; not voice), compactly (2,500 chars), counted as used, and framed as data. Chat, drafts, compose and the briefing already did. When the chat session restarts (too long, model changed, failed resume) the last 6 turns carry over as a recap: people's words and the pet's replies only, never tool results or mail, emails and ids scrubbed. Checked on the real chat session. Three mutation checks for each.
  Contradictions (built, real runs only): same-subject pairs written on different days are found by rule (template prefixes like "Inbox habit:" ignored), up to 8 a night go to the model, and only a clear "newer replaces older" removes the older (kept both when unsure; a failed call records nothing; a judged pair is not asked again). On 8 real pairs the model kept 7 and replaced 1 (a review preference that changed). Recall check after every apply: files re-read, removed ones gone, merge survivors present, nothing lost beyond what was removed; any failure puts everything back and says so (two mutation checks; a test forces the failure).
  Live check on the real data (7 Nov, installed 0.1.228): Sleep ran by itself 5 minutes after the app opened (the nightly 3:30 window only applies once it has checked before). Before: 11,560 session files, 12,984 memories, 155 open agent tasks, backups in ~/.jcode/scratch/pre-sleep. It closed 44 tasks, moved 4,892 sessions (184 MB) and removed 982 memories (240 one-word, 738 repeats, 3 standing orders, 1 superseded); every memory file still parsed, the pet chat answered correctly afterwards, `jcode memory stats` still read the store. Undo then restored everything: 0 memories missing or changed against the backup, 44 tasks reopened, sessions back. The Sleep screen and its Preview button were driven in real Chrome against the installed app.
  0.1.229 (asked 7 Nov, "why are the tmp sessions still listed"): the list was full of throwaway sessions that the first rule skipped (74 from my go-test runs in dispatch-api-test folders, 27 from isolated test servers under scratch/*/home/pet, a few in /tmp), partly because the first run was undone. New rule: a session whose folder is a temp or test one (dispatch-api-test-*, scratch/<x>/home/pet, /tmp, /private/tmp, /var/folders) is moved after 1 day. Never moved: real project folders, the rest of the scratch area (agents work there), running sessions, the pet's chat, and any session you favourited, named, tagged, noted or put in a group. Five mutation checks.
  0.1.230: a session whose pid marker is left over from a dead process no longer counts as running (one 2-day-old test session was being skipped because of it); unreadable markers still protect. Tests and the isolated test server now set JCODE_HOME to a throwaway folder, so a stray real jcode call lands there and not in ~/.jcode (found by hand: a run with the variable set wrote its session only under it; a fresh home has no login, so it cannot answer). Live check of 0.1.229 on the real data: it moved 4,962 sessions (70 temp, 4,883 pet, 9 empty; 189 MB), the list went from 262 to 192, the remaining throwaway ones were all under a day old but one.
  0.1.231 (asked 7 Nov, "replies go as a new email with no trail"): a saved draft is kept without the earlier emails (so long threads stay editable, 5 Nov), and sending that draft never put them back. Sending an edited draft (Send in the editor) and sending a draft as it is (Send from Drafts) now add the trail under the text, as a normal reply does; saving still keeps it short; a draft that already carries a quote gets no second one; the draft's own sender, recipients, subject, threading, formatting and files are kept. Seen in the real sent mail: the replies to the HDFC threads (ISPL, Onboarding Process Pending, Events not hitting) were in their threads but had no quote under them. Outlook: replies sent from the app already quote (Graph replyAll); an Outlook draft sent from Outlook itself is Outlook's. Not changed: a brand new email (mail_send, Compose) is a new email by design, which is what the first RippleHire message was.
  Loops, phases 1 and 2 (built 8 Nov, not released, no screen yet): backend only. A loop is 2 to 4 roles taking turns, each its own agent session (the first made at start, the others on their first turn). Every turn ends with VERDICT: handoff, approve or disagree. approve stops at "needs approval", disagree stops at "needs you", and max rounds (default 5) stops at "max rounds"; the person then continues (with words for the role whose turn it is), accepts, or stops: /api/v1/loops, /loops/{id}, /loops/{id}/decide. GitHub: review with line comments, answer a line comment, read the review state and checks, as routes and as agent tools github_review, github_review_reply, github_review_state (the first two are held for the person's yes like any send). Merging and deploying are never done by a loop. Phase 3: a loop that stops (approve, disagree, out of rounds) opens a task on the first role's agent ("Needs you"), closed when the person decides; a failed Continue leaves it open. Phase 4: a routine with action "loop" (PUT /api/v1/routines with loop:{workdir, maxRounds, roles}) starts a loop on each message it takes, once per message, with the conversation as the work; its run ends as "reported". Phase 5 (screens, built 8 Nov, not released): Library > Loops (list with "Round 2 of 5 · waiting on Reviewer", New loop, a loop's timeline with each hand-off, the roles' sessions, and Keep going / Accept / Stop), a "+ loop" button in the Groups header (opens the same form as a dialog), and "Start a loop" as a routine action with the roles, folder and rounds. Starting points (templates, phase 7 in the plan) are already in the form: Code review, Draft and check, Application and review. Seen only in component tests with fake replies, not in the running app. Two older web tests (ViewShare "shows why it failed", Inbox "reads a thread once more") failed once each in a full run and passed on rerun: they leak state between tests. Phase 6 (loop memory, built 8 Nov, not released): each folder keeps up to 20 short lessons (newest kept, repeats skipped). Every role of a new loop starts with them as notes to weigh, not rules. Once a night Sleep reads each loop that is over (accepted or stopped, never one waiting for you), once, and asks the model for at most 3 lessons, usually none; a failed reading is retried the next night. They show on the loop's page ("What loops have learned about this folder"), each with a Forget. The Sleep archive work in sleep.go is still unfinished and separate. First run on the real binary (8 Nov, a copy of the real database, port 7791): the migration applied cleanly to the real data (version 51), the real routines load with the new field, and the routes answer and refuse bad input as intended. It found two bugs, both fixed and tested: a second role in the same folder was refused with 429 by the double-click guard (now waited out), and a turn that ended with no readable reply was passed on as an empty hand-off (now it stops and asks you). Default provider fixed 8 Nov (the person's call): ~/.jcode/config.toml now has [provider] default_provider = "claude" and default_model = "claude-sonnet-5-5" (backup: config.toml.before-default-provider). Then, on a copy of the real database with the real binary and real agents: a two-role loop ran a full round (A handed over, B saw it and approved, the loop stopped at "ready for your yes" with its Needs-you task, Accept closed it), a second loop stopped on a real "disagree", and Sleep's real lesson reading kept 2 sound lessons from a rename scenario and none from a trivial one. Found and fixed on the way: lesson reading ran only on the nightly timer, so "Run now" skipped it; it is now part of SleepRun. Still not seen on the real thing: GitHub review against real GitHub, the screens in the running app, a routine starting a loop from a real message. All seven phases are built. RELEASED in 0.1.232 (8 Nov, GitHub release v0.1.232, installed on this Mac; backend and web tests green, loops route answers in the running app; previous app kept in ~/.jcode/scratch/Dispatch-0.1.231.app). Sleep archive, audit trail and loop screens (built 8 Nov, RELEASED in 0.1.233, installed on this Mac 8 Nov; v0.1.233 on GitHub; previous app in ~/.jcode/scratch/Dispatch-0.1.232.app; the first nightly run with archive is not yet seen). Note: on install, quitting the app by AppleScript timed out and the OLD server kept running on 7788 with the new files on disk, so the new routes answered 'no such endpoint' until both old processes were stopped and the app relaunched. Check the running version, not the file on disk:
  SLEEP ARCHIVE: a real run now hides sessions that are idle 7+ days, in no group, not running, not asking you, with no open tasks, and not in a loop still going (up to 200 a run, oldest first). The list it picks from is the one you see (never-used sessions are already out of it), so on a copy of your real data it picked 85, not the 619 raw sessions. Each is archived through jcode (reversible), Undo restores them. Untitled ones are named by their folder in the log. Seen on the real jcode: one session archived and restored through the real route, the list went 152, 151, 152.
  HISTORY AND AUDIT: every Sleep run is a row (nightly or manual, counts, failed, undone) with an event per task, session, memory and lesson it touched (Library > Activity, "Show the log"). Separately, EVERY change through the API (POST, PUT, PATCH, DELETE) is one line in an audit log: who, how (app, phone, token, Dispatch itself), route, thing, outcome (ok, failed, refused, partly), request id. Written in one place (the middleware), so a new route is covered without anyone remembering. Never keeps message or draft text. Not recorded: reads, and "looking" routes (typing diagnostics, seen marks, opening a session, the assistant saving its chat). The nightly Sleep and other things done without a request are recorded by their own code as Dispatch itself. Kept until cleared (there is no clear button yet). Migration 52. Seen on the real binary on a copy: rows appeared, the screen listed them with an area filter.
  NOT AUDITED YET: things the app does with no request and no Sleep, such as a loop turning over by itself, a routine acting on a mail, sync. Loops and routines have their own history tables, but those events are not yet lines in the audit log.
  LOOPS (your 4 points, 8 Nov): (1) no folder or name to fill in: you write the work, pick who takes part, and it finds the folder (the folder of an agent you picked, else the project of the GitHub repository named in the work, else your latest project; if none, it says so and asks you to pick an agent). A routine's loop has no folder field either. (2) each role can be "a new agent" or an agent you already have (listed by name and project, minus archived ones and ones already in a loop that is going; one agent, one role). An existing agent is briefed in its own conversation. (3) the list is grouped: By state (Needs you, Working, Finished folded away), By project, By group, with the groups holding something for you first. (4) opening a loop shows its role sessions side by side, live, with the composer, three at a time and scrolling sideways for a fourth; the one whose turn it is is marked; no Details panel inside a pane. Seen in the real browser against a copy of your data: the form, the agent list (152 real sessions), the loop with two equal panes. NOT seen: a screenshot of the split view (the browser would not capture the tab), and a loop with three or four panes, and an existing agent taking a role on a real run.
  LOOPS MOVED OUT OF LIBRARY (8 Nov, built, NOT RELEASED, after 0.1.233): a loop is a few agents' sessions, so it now lives in Sessions. (a) A "Loops" fold sits above the groups in the Sessions sidebar: one line closed ("Loops · 1 needs you, 1 working", with a dot when something needs you), open it lists the loops, Needs you first, finished ones folded away, and a Group switch (state, project, group) once there are three or more. It does not appear at all until there is a loop. (b) Clicking a loop opens it as a TAB in the same strip as sessions (pin, close, reopen, order, the phone's Back all work the same), at /s/loop:<id>, with its agents side by side and the hand-offs under them. (c) "+" in the fold and "loop" in the Groups header both open New loop. (d) Library no longer has Loops. (e) Agent choice is one shared control (AgentChoice in Handover.tsx): cards "A new agent" / "An agent I already have", then the same grouped, searchable agent list, used by the hand-over dialog and by every loop role. Real loop run (8 Nov, copy of the real data, real agents): Author = an existing agent, Reviewer = new; the Author wrote hello.py and handed over, the Reviewer checked it and approved, Accept closed it, the audit log has both. Seen in the real browser: the form with the shared picker, the loop with both real conversations side by side (screenshot), then after the move the fold at the top of the sessions list, the loop tab and its address (measured, no screenshot: the display captured black). Not seen: three or four agents, GitHub review on real GitHub, the phone layout.
  SLACK MARKS (9 Nov, built, NOT RELEASED; asked: "the Home Credit RCA message, format is not proper"): a Slack message uses Slack's own marks, *bold*, _italic_, ~strike~ and `code`, and the reader showed them as stray asterisks and underscores (the thread and the list-row preview). Now the thread draws them (lib/slackFormat.ts, used by CustomEmojiText for Slack items only), and the row preview drops them. Line breaks and bullets were already right (pre-wrapped text). Deliberately narrow so ordinary text is not mangled: a mark must hug its words, close on the same line, and not sit inside a word (snake_case, 2*3); "~550/min" is an approximation, not a strike-through; code is never read for marks. Seen on the real message on a copy of your data: bold on "@here ,", "RCA: ...", "Summary", "Root cause" and the other headings, 0 stray asterisks, 10 bullets, no italic or strike-through where none was meant. Not changed: Teams, and Slack messages shown anywhere other than the Inbox (the pet, the assistant).
  MAIL TRAIL AND COPY (9 Nov, built, NOT RELEASED; asked: "while writing email: the mail trail is missing, clients lack context, show it and let me attach or not; the HTML of a message cannot be copy-pasted"). TRAIL: since 0.1.231 a Gmail reply already carried the earlier emails under it when sent, but you could not see that, and could not leave it out. Now the reply box has a line under the editor, "Include the earlier emails (3) / Show what goes under your reply": on by default, a checkbox, and a fold that lists exactly what will go (newest first, who and when, text; "2 older emails are left out" when the size cap cut some). Unticking says "They will not see the conversation so far." and the send carries noTrail. Same choice on the draft editor, and on "Send" for a draft as it is (now an in-page question naming who it goes to, instead of a browser confirm). Kept with the half-written reply (and put back after Undo). The preview and the sent trail come from one function (trailParts), so what is shown is what goes. Gmail only previews; Outlook adds the conversation itself through Graph, so there the box is offered, honoured (a reply draft with only your text) and says so, but has nothing to preview. A held (undo) reply keeps the choice. Seen on the real thread on a copy of your data: 3 earlier emails newest first, ticking off changes the line and dims the list. COPY: two separate causes found. (1) Cmd+C in a received message did nothing: the message sits in a sandboxed frame, the key goes to the page that has focus, which is the frame element, never the frame's document, so no copy happened (the clipboard kept an old value). Now the page catches the key when the frame is focused, copies the SELECTED part with its formatting (text/html and text/plain), Cmd+A selects the message, and each HTML message has a Copy button for the whole message; scripts, handlers, javascript: links, forms and 1px tracking pictures are removed from what is copied. (2) What you PASTE into a reply keeps tables, bold, quotes, code and links but drops inline colours, sizes and underline (the editor's own choice, unchanged); worse, a pasted table arrived in the recipient's mail with none of its borders, because the editor styles it with the app's CSS classes. Now every send turns those into inline styles (lib/emailHtml.ts) so a table keeps its look in Gmail and Outlook. Checked on the real page: the Copy button handed the clipboard 9 KB of cleaned HTML and 3 KB of text for the whole message, and the copy key handler copied the selected sentence. NOT checked: a real operating-system Cmd+C (the browser tool's key presses never reached the page, so only the page-level key event was exercised), pasting the copied HTML into Gmail or Word, and a send to a real recipient. Not changed: forwards still quote their own conversation (no choice offered), Teams and Slack have no trail.
  CREATE STARTS THE AGENT, AND START BESIDE CREATE (10 Nov, built, NOT RELEASED; asked: "when we create an agent from an inbox message it should auto start, also add a start button alongside create"). The "Create" in question is the one on a message's routine line (Wrong? / Try / Create): it makes a new routine from the message, and saving it only CHOSE the routine for that message, nothing ran, so you then had to press Try and Start. Now saving a routine that hands work to an agent (an agent or a loop) also starts it on this message in the same step, and the line says "Started: <agent>". If the start fails the routine is still chosen for this message and the error shows; Start is there to try again. A routine that acts on the message itself (mark done, ignore, snooze, make a task) is chosen but NOT run on Create: running it would act on the message with no further question, so that still waits for an explicit Start. START: a new "Start" button on the line, beside Create, shown when a routine already has the message; it hands the message over now without going through Try (same request as Start inside Try, so a second start of the same routine on the same message is refused by the server as before). Seen on a copy of your data: the line reads "Routine: <name> Wrong? Try Create Start" on a real matched HDFC thread; I did NOT press Start (the preview shares your real jcode, so it would have handed a real message to a real agent) and did not run Create end to end on real data. NOT the same thing: "Hand over to an expert" (the Agent button) already sends the message to the new agent as its first message, so it starts; if you meant that flow, say so. Two unrelated tests (pet icons, left-bar rows) failed once in a full run and pass alone and in three other full runs.
  ROUTINE RUN SHOWN, NOT START AGAIN (10 Nov, built, NOT RELEASED; asked: "when the routine is started, show an in-progress indicator, don't show Start again, show a link to the agent session"): migration 53 adds session_id and loop_id to routine_runs; each Start/Create/automatic run records the agent session (or loop) it began. New `GET /inbox/items/{id}/routine/runs` (old runs fall back to the routine's own agent). The routine line shows "Starting...", then a row per run with its state and since-time (polls every 3 s while running), an "Open session" / "Open loop" button, and Start is gone once the routine has any run on that message. Checked: backend and web suites green, a mutation check (put Start back after a run: 1 test fails), and on a copy of the real data an old finished HDFC run shows no Start and an Open session link to a session that exists. Not done: pressing Start for real (it starts a real agent) and a loop run on real data.
  SLACK REPLIES JOIN THEIR THREAD (10 Nov, built, NOT RELEASED; asked: "merge the slack messages instead of showing them one-by-one, 'This is a gap then' is not an independent message"): Slack search often returns a reply without thread_ts, so the reply became its own card (id from the reply's time) holding the whole thread again. Now the mention and @here search follows a reply to its thread's first message (id, title, sender and link are the thread's), and a watched channel's "also sent to the channel" reply does the same. A reply that is the newest message still reopens the one card. Checked: two tests that fail without the fix (mention search with and without thread_ts, watched broadcast reply), full backend suite, and a real Slack sync on a copy of the real data: the "gap then" card is retired and the #hdfc-solutioning thread card holds it, titled by Srijan's first message. Not done: cards already done or snoozed under a reply's id are left alone (only pending ones are retired when Slack no longer lists them).
  APPROVALS AND NEW MESSAGES COME FROM THE PET ONLY (10 Nov, built, NOT RELEASED; asked: "when a session is taking approval to send message it shows a separate approval toast, instead every message, every approval should come from the pet's notification bubble only"): a send an AI app or agent asked for now shows as a pet card (who asked, what it would send, Approve / Decline, "+N more", the answer shown for 4 s, kept in the pet chat), ahead of every other pet card because the agent is blocked on it. The corner card (ApprovalsTray) and the system banner for a new message now step aside while the pet is up (the pet writes a heartbeat to local storage every 2 s, `lib/petAlive.ts`, stale after 7 s), and still show when there is no pet (browser, phone, pet switched off, pet's news switched off) so nothing is ever missed. Checked: web suite, 11 new tests, two mutation checks (tray ignoring the pet; approval not first), and on a copy of real data with a seeded pending approval: the pet page showed the card with Approve/Decline, the main window drew no toast, and after the pet page closed the toast came back within 20 s. Not checked: the real Mac app's two web views sharing local storage (both use the default data store and the same origin, read from the code, not run); pressing Approve on a real send. Not changed: the banner when an agent session finishes or has a question (notifications.ts) still shows beside the pet's question card; say if you want that moved to the pet too.
  PET: NO DOUBLE BUBBLE WHILE YOU ARE IN THE CHAT, AND CARDS SCROLL AS ONE (10 Nov, built, NOT RELEASED; asked: "when I'm already interacting in the chat, don't show the notification bubble for the same message; the widgets are not part of the scroll, only the message has a scrollbar, and a widget bigger than the max height is cropped"): (1) while the pet's chat is open, what is only information (a new message, a routine that ended, a draft that is ready, the morning briefing, a bubble) is put in the chat once and its card is dropped (marked seen on the server), so it does not come back as a bubble when the chat closes. What needs your answer (an approval, an agent's question, a question about your draft edit) is NOT swallowed: it waits and shows when the chat closes. (2) New `PetCardShell`: every pet card (news, approval, ask, draft, routine, draft-edit, briefing, and the answer popup) now scrolls as ONE piece, capped at the window's height, with the close button and tail outside the scroll, so the buttons under a long message scroll with it and a tall widget is reached by scrolling instead of cropped. Checked: 211 files / 1919 web tests, new tests for each card and for the chat rule, two mutation checks (card kept after the chat opens; routine not dropped), and in a real browser layout at the pet's width: a 5,400-character approval was capped at 824 of 929 px, scrolled (1,938 px of content) and Approve was reachable by scrolling. Not checked: the real Mac pet window (its height comes from the shell's panel sizes, which I did not change); a news card for a very long message in the real app.
  WHATSAPP SHOWS ITS HISTORY LIKE SLACK (11 Nov, built, NOT RELEASED; asked: "whatsapp message should show history of messages - like slack"): a chat was one item holding only its LATEST line (and the messages on screen while you had it open in the WhatsApp window, which in your data was none: 0 rows). Now every new latest line the chat list shows is kept as a message of the thread, so the thread grows as messages arrive: `[11 Nov 09:40] Nat Equal: Can someone share the RITM list?`, oldest first, one block per message, who and a real date (WhatsApp prints "Yesterday", which is wrong tomorrow, so the date is worked out when it is seen: 10:15 AM, Yesterday, a weekday, 11/5/2026, and the phone's day/month order is learned from an open chat). The same words said again at another time are another message; the same message seen both open and in the list is one (the open copy, with the real time, wins). Typing and drafts are not messages. Also fixed at the source: the old reader put icon names (wds-ic-read, ic-push-pin) and the time into the line (your real chats showed "Yesterday wds-ic-read You: Sure ma'am"); the reader now skips svg/title text and the repeated time, and the store cleans what an older reading left. Upgrade-safe: the item's change key is unchanged and the same line read cleanly is not news, so no finished chat reopens (tested through the API, and on a copy of your real data: the first sync after migration 54 left every chat as it was). Migration 54 (wa_messages msg_at, has_time, src). Checked: 14 new store/inbox/api tests, 1 new reader test (fails without the fix), the old test path extended to a three-line thread, full backend and web suites (1948 web tests), a mutation check (history not kept: 6 tests fail), and on a copy of the real data a real chat fed a series of lines grew a 4-message dated thread. LIMITS, said plainly: Dispatch sees only what the chat list shows, so it holds a line only if it was the latest line while Dispatch was running (a burst of messages between two looks, about 5 s apart, shows only the last of them), and nothing from before the chat was picked or from when the Mac was off; opening the chat in the WhatsApp window fills in the messages that are on screen. It cannot scroll or open chats to fetch older history: that is the rule that keeps your number safe (docs/PLAN-whatsapp.md). Not checked: the real signed-in WhatsApp page (the window shows the QR code now, so the app is signed out: scan it once to see history build); the reader fix against WhatsApp's real markup.
  PET CARD POINTER FOLLOWS THE PET'S SIDE (12 Nov, built, NOT RELEASED; asked: "when pet shows popup on left side the message pointer of bubble is still on right side"): the little point of every pet card (and of the answer popup) was fixed to the card's right corner. The shell opens cards toward the middle of the screen, so with the pet on the left the card is to its right and the point must be on the card's left corner. `PetSideContext` (FloatingPet provides the side it already tracks) now drives it in `PetCardShell`; a card with no pet around it keeps the right-hand point. Checked: 4 new tests (right, left, back to right, alone; fail when the side is ignored), and in a real browser layout at the pet's width with a real approval card: on the left the point is 2 px from the pet's centre and inside the card, on the right 7 px off (as before, not changed). Full web suite: 1948 pass; 4 tests timed out only in the full run (it took 6 min on a busy machine) and pass alone. Not checked: the real Mac pet window carried across the middle of the screen (the shell's own side switch is unchanged); the two cards that do not use the shared frame (the meeting card and the call offer) have no point at all, as before.
  PET: CLOSE ALL (12 Nov, built, NOT RELEASED; asked: "pet notifications - have an option to close all"): when more than one notification is waiting, the pet's card has a "Close all (N)" bar under it (outside the scrolling part, so it stays in view; the card's scroll area is 2.25rem shorter to make room). It puts away every waiting card at once: agent questions, routine results, drafts ready, questions about your draft edits, the new-mail card, the morning briefing and the bubble. N counts cards (a news card for 5 new messages is one). Each is only HIDDEN, exactly as its own close does (the server is told, so it does not come back): nothing is sent, answered, declined or taught. What is only information (routines, drafts) is also kept in the pet chat first, so closing all loses nothing. NOT closed by it, on purpose: a request that needs your yes (an approval), because closing it unanswered would leave an agent waiting with nothing on screen (the button is not offered on that card), and the meeting reminder (it has its own Ignore). Checked: 8 new tests (not offered for one; closes every kind and tells the server; sends/answers/declines nothing; kept in the chat; approvals untouched; bar outside the scroll; counts cards; the draft-edit question), 5 mutation checks (skip each of the 4 queues; count messages), full web suite 1960 pass, and on a copy of real data with 3 real unseen routine runs: the label read "Close all (3)" beside "+2 more", the bar sat inside the card under the scroll area and above the pet; pressing it left no card and the server listed none. Not checked: the real Mac pet window's height with the extra bar (the shell sizes the window for a card, unchanged); a news card that is waiting while others are (only counted, one-card case tested).
  SLACK @NAME GOES OUT AS A REAL TAG (13 Nov, built, NOT RELEASED; asked, with two screenshots: "when I'm tagging a person in Slack the tag is going as a message instead of actual tagging"): Slack only tags someone when the text carries its own markup, <@U123>; the words "@Pawan Kumar Vishwakarma" show as plain text and nobody is told. The Inbox reply box already converted names to markup, but a message also reaches Slack from the assistant, the pet, an agent through MCP, a routine and a new DM, and those send the words as written (and the reply box itself sends the words if the people list has not loaded yet). Now the SERVER does it for every message it posts to Slack: a reply, a reply with files (the comment), a new DM, and an edit of a sent message. A name becomes a mention only when it is exactly one person in the workspace (display name, real name or handle, longest first, whole names only). Never guessed: two people with one name, a first name that fits several, or "@Krishna Chaudhary" when only "Krishna" is one person (it is not shortened to him) all stay as typed, as does anything inside `code`, an email address, and a name nobody has. The people list is kept 10 minutes, no lookup is made for a message with no @name, and a failed lookup never stops a message (it goes as written). Checked: 8 new server tests and 3 box tests, 6 mutation checks (each path unconverted; ambiguity guessed; lookup failure blocking; code spans; shortened names), full backend and web suites (1963 web tests), and read-only against your real Slack: 159 real people, "@Pawan Kumar Vishwakarma" becomes <@U0969JV02UQ>, "@Dhoorjati Varma / @Srijan" both resolve, "@Krishna Chaudhary" (2 people) stays as typed. Nothing was posted to your Slack. In your history the 16 recent messages with a name were already real tags except where sent by a path that skipped it; one older DM (21 Apr) has a literal @name. NOT checked: a real post (it would notify a real person: say if you want one test message to yourself); the app is not rebuilt, so this is not in the running app yet.
  INBOX FIRST, AND ICON + TITLE ON ONE ROW (14 Nov, built, NOT RELEASED; asked: first-time use is too complex, swap the Inbox and Agents tabs; and "never waste space like this, have icon and title in the same row"): (1) Inbox is now the first area in the dock (it is the first shortcut, cmd-alt-1), on the phone bar (Inbox, Sessions, Tasks) and in the shortcut list; the app opens on the Inbox the first time (nothing remembered), remembers the last area after that, and falls back to Sessions on a server with no Inbox. (2) A big icon is never stacked over its title: 8 places now put them on one row (the Inbox connect page twice, the three empty list states, the brief's all-caught-up, and the Recording, Sent and Tasks panels) with the top padding cut (py-14 to py-8, py-5 on a phone). Checked: 10 new tests (first launch, dock order through the whole app, phone bar, DOM check that icon and title share a flex row), 5 mutation checks, a look at the real empty Inbox at 390 and 1100 wide, full web suite 1984 pass. Not done yet from the same request: the Inbox guide, the Gmail signature, the small-screen redesign, a simpler Inbox view.
  FIXED ON THE WAY: loop lessons were read in timestamp-text order, which breaks when a timestamp ends in a zero (the newest could be trimmed instead of the oldest); the sync tests raced the background sync that a connect starts (test only).
  Sleep leaves agents in a loop that is still going alone.
  Known: Undo reopens tasks with a fresh timestamp, so they are not picked again for 14 days. The first real run is waiting for you to press Run now (or the next nightly one).
  Not yet: a model-written chat summary, the pet notes in routine matching, views and meetings, and a pet brief that reads the cleaned memory. See the plan in the chat of 6 Nov.

-160. **Routines: "Create" suggests the KIND of message and real steps, with no names or ids (asked 6 Nov) (0.1.227)**
  - Before: "the message is about" was filled with the triage line (names, RH ids and all: "HDFC (Kavisha Jain, escalating ...): Equal checks not triggered for RH648396 ..."), and "what it should do" with one fixed sentence.
  - Now pressing Create asks a model to read the message and write both boxes for the KIND of message. "About": a short generic line, variants joined by "or" ("HDFC: ... checks not triggered, or checks pending, or ..."). "What it should do": a numbered list specific to the topic (extract the candidate details, check whether the checks were triggered, see which are pending, find whether it is ours or someone else's, if ours prepare a fix and open a pull request, draft a reply for my review), ending always with the draft for review, never sent.
  - A plain scrubber runs on whatever the model writes, because "no ids" must not depend on the model obeying: emails, ids and reference numbers (INV-20931, RH648396), grouped numbers and dates, bracketed asides (where names go) are removed, and only the first sentence is kept. Your exact example becomes "HDFC: Equal checks not triggered". The steps keep their numbering and lose only values.
  - If the account has AI off, or the model cannot be reached, the boxes start from the subject with ids, numbers and Re:/Fwd: taken off, plus three general steps, and the form says so.
  - Checked: scrubber and endpoint tests (mutation-checked, three survivors closed), full suites green, and in real Chrome on a copy of your real data the real model wrote, for a real HDFC "Checks issue" message, an about line with no name or id and a seven-step list that ends in the draft for review (about 20 s).
  - Known limit: a person's name written in plain words cannot be told from other words by a pattern, so removing names depends on the model following its instructions (it did in both real messages I tried). A leftover "for" may remain where an id was ("Ticket for pending"): left on purpose, cutting a real word is worse.

-159. **Left bar: one design for every group (asked 6 Nov) (0.1.226)**
  - The groups disagreed: Inbox folded from a header with a chevron on the left, Tasks from a small arrow beside a row, My views had a loose "+", Bookmarked could not fold. Now every group is one component: a header (chevron, small-caps label, the number while it is shut, an optional action on the right), rows under it, and a hairline between groups (none above the first). Folding is the same everywhere, remembered per group, and a search opens what is shut.
  - Rows are one design too: the same icon size, the same height, the same indent, the count in the same place on the right. Tasks is now "All tasks" plus its folders as ordinary rows (no more indent and side arrow). Meeting Notes has its own header over "Recordings and notes". My views reads like Inbox, and when empty says what a view is and offers "Create your first view" instead of a loose line.
  - Measured in real Chrome on a copy of your data: every header at the same x, same font, same size; every row at the same icon x, label x and height (30.8 px); a hairline above every group but the first; all five fold, keep their numbers (158, 67, 12) while shut, and persist.
  - NOT checked: how it LOOKS (I cannot take screenshots here), so spacing, colour and weight are by measurement, not by eye. Tell me what still looks off and I will tune it.

-158. **Left bar: Bookmarked, My views, Inbox, Meeting Notes, Tasks; a button to create a view (asked 5 Nov) (0.1.225)**
  - The one big "Inbox" group is gone. The bar is now: **Bookmarked** (shown only when something is: Today's brief and any view you bookmark), **My views** (your pinned views, with a **+ New view** button, and a line saying so when you have none), **Inbox** (folds, and holds only Waiting on you, Drafts, Snoozed, Done, Sent awaiting reply, Saved), then **Meeting Notes** and **Tasks** on their own.
  - **Bookmark** a view with the ribbon that shows on its row. It moves up to Bookmarked, and back when you take it off. It is yours: never part of an exported view, and an imported view arrives unbookmarked.
  - **New view** opens a form: a name (optional), what the view is for, what it may read, and when it refreshes. Create makes the view and the pet starts writing it at once, so you land on a page that fills in by itself. Before, a view could only be made by pinning a doc.
  - Checked in real Chrome on a copy of your real data: the groups, the + button, the dialog, bookmarking (stored), and creating a view where the real pet wrote version 2 in about 10 s. That check found a bug: one press of Create made two views (a click and the Enter it causes in the same tick). Fixed with a guard that works within one tick, tested, and re-checked in Chrome (three presses, one request).
  - What the real pet wrote on that copy said it could not read your sources ("the Dispatch read tools weren't available"): the pet launched from my test server had no tool access. That is the test rig, not seen in your app, so it is NOT confirmed that a new view reads your mail in the installed app.
  - Not changed: a view you already pinned (from a doc) stays under My views; the Meetings view is the same one, renamed Meeting Notes.

-157. **WhatsApp in the Inbox, read only (asked 5 Nov) (0.1.222 to 0.1.224)**
  - You chose WhatsApp Web in a window of the Mac app, personal number, no risk. So Dispatch only looks: it never sends, reacts, marks as read, types, clicks, scrolls or opens a chat, and that is enforced by tests (a scan of the reader for anything that acts, and no send path in the backend). Answering a WhatsApp item is refused with a plain message and the page shows no composer.
  - Preferences → Connectors → WhatsApp: Connect shows the window, you scan the code with your phone once (the sign-in is kept in a store of its own). Pick the chats to bring in: only those are kept, nothing of any other chat is written (checked at the write), text is sealed, Disconnect deletes it all and signs the window out.
  - Each picked chat is an Inbox item: waiting on you when someone else spoke last, done when you did, back on a new line. It carries the messages that were on screen while you had that chat open, and says plainly that older ones are only in WhatsApp.
  - Checked: store, API and page tests (many mutation-checked, one survivor found and closed), the Swift decisions, a full run on a copy of your real database (migration 49, nothing else touched), and the reader inside a real WebKit window on real WhatsApp Web, which found that the sign-in page was being read as "loading" (fixed: it now reads "qr").
  - 0.1.223, found by running the real window class (not a copy of its logic) against live WhatsApp Web and a real server: reading did not resume after the app restarted (now it does, when WhatsApp is connected, with no window shown); a look in flight could still post after Disconnect (now nothing looks or posts after it); the account line said Slack's "DMs, mentions, 1 channel, 7 days" (now "1 chat picked · read only"). Also seen working: the window posted "qr" to the server, a refused post (500) or a missing server did not crash it and the same look was retried until accepted.
  - 0.1.224: I read WhatsApp Web's own shipped code (715 bundles) and compared it with my reader. Three real bugs, all of which would only have shown after sign-in: a chat you answered last stayed "waiting on you" (wrong tick markers), the sender in a group was lost, and an unsent draft or "typing..." was taken as the latest message. Fixed with tests (mutation-checked) and run in real WebKit. docs/WHATSAPP-REAL-MARKUP.md.
  - NOT seen: anything after you sign in. The chat list's real markup is written from how WhatsApp Web is laid out and tested on a page built that way. If it does not match, the connector says so ("signed in, but could not read the chat list") and reads nothing. Whether a hidden window keeps receiving messages is also unproven. See docs/PLAN-whatsapp.md.

-156. **Resize the details panel in Sessions (asked 5 Nov) (0.1.221)**
  - A drag handle between the transcript and the right-hand details panel (the same handle the Inbox list uses). Drag, or ←/→ (Shift for bigger steps), double-click to go back to the old width. It is kept for every session, at least 240 px and at most about half the window. On the phone the panel is still a sheet with nothing to drag.
  - Not seen in a real window yet.

-155. **Agents leave Gmail drafts through the Inbox, and the pet can make routines (asked 5 Nov) (0.1.220)**
  - **Drafts:** an agent could not leave a Gmail draft unless Gmail was also signed in inside jcode. Agents now use Dispatch's own tools (`inbox_reply_draft`, `mail_draft`), which use the mail accounts already connected. A draft reaches no one, so a read-only agent may make one (it is marked as such); sending stays refused. A short note on the first turn tells agents to use these and not a mail tool of their own.
  - **jcode:** Dispatch is added to `~/.jcode/mcp.json` on every Mac at start (no secret in it; an existing entry is never changed, other servers are kept), so a jcode agent has the Inbox tools without anyone editing a file.
  - **Pet and routines:** new tools `routines_list` and `routine_save` (group, filter, description, action, agent, snooze). The pet proposes it as a card you approve, and is told how. The routines list refreshes when it is made.
  - Not seen in a real window: a real agent making a draft; the pet making a routine.

-154. **First run: a welcome that shows what Dispatch does, no dead first page, and Claude sign-in opens the browser (asked 5 Nov) (0.1.219)**
  - **Welcome:** instead of a spinner and "Getting things ready", a new person sees six cards (inbox, agents, routines, the pet, views, meetings) that turn by themselves, can be clicked, and pause when the pointer is on them, with the three steps of the first minute underneath. Reduced motion is respected.
  - **First page stuck:** the install request could hang or finish without the page noticing, and the Manager never reconnected to the jcode it had just installed (or already had). Now it reconnects after the install and when jcode is already there, the page asks again every 4 s, says so after 90 s with Try again, and after 4 minutes shows the setup page with its log.
  - **Claude sign-in did not open the browser:** jcode run without a terminal thinks it is in a script or server, prints the link and exits. The button now runs it on a terminal, so the browser opens and the redirect comes back by itself (same for OpenAI).
  - Not seen in a real window yet: the welcome cards, and a real browser sign-in.

-153. **Saved drafts hold only your text, in Outlook too (asked 5 Nov) (0.1.218)**
  - Outlook's reply-all draft came with the whole conversation quoted in it. A kept draft now holds only what you wrote, still a reply in the same conversation. A reply that is sent still carries the trail. Gmail drafts were already clean (0.1.215).

-152. **Views: pin a doc to the Inbox, refreshed by the pet; Today's brief is deletable; share a view as a file; the Manager connection designed (asked 5 Nov) (0.1.217)**
  - **Pin to Inbox** on any doc (Library → Docs, or a session's docs). You give it a **brief** (what the view is for, in your words), tick what it **may read** (email, Slack and Teams, GitHub, tickets, meetings, calendar, tasks), and optionally a schedule. The doc stays a doc (versions, share, export).
  - **Views in the left bar**, under the Inbox group, in the order you keep, each with a pin icon; a spinner while it refreshes and a red dot if the last refresh failed. Opening one fills the centre like Today's brief does and replaces it; choosing the brief, a folder or a message takes it away. A view's lines link to the messages they are about, and clicking one opens that message.
  - **Refresh** is the **pet** reading your data with its read tools and writing a new version of the same doc (Versions can undo). Manual by default. It runs in the background: the page shows "Refreshing…", polls, and shows the new text when it ends; a second press is refused. It never sends, replies, posts or changes a message. A message from an account where AI is off is never read, and a view that reads only such accounts says so and does not run.
  - **Schedule** (your choice, off by default): daily, weekly (a weekday) or monthly (a day; the 31st means the last day of a short month) at a time, on your own clock, only while Dispatch is running. **Nothing is spent when nothing is new**: before asking the pet it fingerprints what the view's sources hold (the messages with when each last changed, your tasks, meetings, and the date for a calendar view). Same fingerprint: "Checked 9:02, nothing new", no model call, no new version. A person pressing Refresh always runs it. A failed refresh is never skipped as "unchanged".
  - **Today's brief can be deleted**: a small × on its row in the left bar removes it (Preferences → Morning digest brings it back; both stay in step).
  - **Share a view as a file** (Recipe panel → Save the file): the recipe plus, if you tick it, the document as it is now. **No message ids or links to messages ever go in the file** (the pet's `dispatch:item` links become plain titles), nor your ids, owner, last refresh or fingerprint. The panel says plainly that the snapshot is your own text (names of people and companies). "Recipe only" sends none of it. **Library → Docs → Open a view file** makes a view of your own from a file someone sent. It **always starts manual** whatever schedule the file asked for (it says so), is signed as a person's, is labelled as the sender's snapshot until you press Refresh, and the file is refused if it is not ours, is newer, too big, or has a recipe that would not run (nothing half-made is left behind).
  - **Design, not built: `docs/ADR/016-manager-connection-platform.md`.** The relay today is one tunnel with one audience (your paired phone). Proposed: one tunnel, many **channels** (phone unchanged; share links; snapshots published to the host; named-person invites; inbound webhooks; presence), each with its own credential and a closed allow-list, live-through-the-Mac or an opt-in snapshot, the host storing nothing for live traffic, links that expire and revoke at once, audit, and a build order. Three questions at its end (own host first, live-first, link-before-named-emails).
  - Checked: store and API tests with mutation checks across the engine (the surviving mutants were closed with new tests, e.g. the calendar day, two runs per tick, the size limits, a half-made import); web tests for the recipe, schedule fields, pin, view page, polling, links, the bar, export and import with mutation checks; full Go api suite and web suite pass (1737 web tests; a few unrelated ones time out only under heavy machine load and pass alone). **On a copy of your real database** the real pet rebuilt a view in 42 seconds from your real mail and chat: version 2, 37 message links all resolving to real items, and no item changed status, no draft or task or routine run was made. That view then exported and imported into a clean second server as above.
  - NOT seen in a real window. The "Pin to Inbox → Open it there" hop from Library to the Inbox and the left-bar rows are tested but not looked at. A refresh costs real tokens when it runs (about 42 seconds of the pet here). Pinning from the conversation ("make this a view") is not built yet: pinning is from the doc. The interview that builds a view by conversation is the next step.

-151. **Left bar: Inbox and Tasks fold; Custom Views designed (asked 5 Nov) (0.1.216)**
  - The **Inbox** heading in the left bar is now a fold. Shut, it hides Waiting on you, Drafts, Snoozed and the rest (and Today's brief) and keeps the waiting count beside the heading. **Tasks** has its own small arrow that folds the task folders under it; the Tasks row itself and its count stay. Both are remembered. A search in the left bar (⌘F) opens whatever is shut so a match is never hidden, and shuts it again when you close the search. This frees the room for more views.
  - **Custom Views: design only, not built.** `docs/PLAN-custom-views.md`: a view is a Doc plus a recipe (the agreed brief, the sources it may read, how fresh); Pin to Inbox on any Doc; Refresh runs the recipe with read tools only and saves a new version; sharing shares the recipe so the receiver runs it on THEIR data. Two block kinds: query blocks (a saved filter, native live rows, free) and agent blocks (cached, regenerated only when their inputs changed). Built by conversation only (an interview, a draft on your real data, steering). Ten personas, a market comparison (Shortwave and Superhuman splits, Notion Mail views and its closure, Day.ai and Attio, Claude live artifacts), twelve extra ideas, safety, a build order, and four questions that change the build.
  - Checked: 5 new tests for the folds with 7 mutations caught (one survivor was a test gap, closed); full web suite 1699 passed. NOT seen in a real window. The market notes come from search results, not from using the products.

-150. **Rules are routines now; Wrong teaches a routine; routine start links the agent; drafts without the trail; center panel tidy-up (asked 5 Nov) (0.1.215)**
  - **Rules merged into Routines.** A routine now chooses what it does: **Hand to an agent** (as before), **Mark done**, **Ignore** (done and read), **Snooze** (for hours you choose) or **Make a task**. It picks messages by a group, a **filter** in the search box's language (`from:support@ripplehire.com`, `in:#alerts`, `subject:invoice`), a description in words, or any of them together. A message must pass every one you set. A filter-only routine asks no model and works on an account where AI is off. The offer ("You have done this 4 times for from:... Always hand them to Issue Debug?") now says **Make it a routine** and makes one. The rules list in Preferences is gone, with a pointer to Library → Routines. Your stored rules are converted on start, once, keeping filter, action, agent and date (checked on a copy of your database with two planted rules: both converted, the old list emptied, run again changes nothing). Done, ignore, snooze and task act at once without an agent, say so on the message with Undo, are not held back by busy agents and are not announced by the pet (they are in Executions). An unfinished filter such as `from:` is refused instead of being read as a loose word.
  - **Try is clearer.** With a list showing it no longer says "No routine looks like a match" above it: it says "Not sure which one fits ... Any of these can still take it." The Start button reads Mark done, Ignore, Snooze, Make a task or Start, and says what it did.
  - **Wrong, beside Start.** Say why in a few words (optional); a model proposes ONE short "Not for ..." rule about the kind of message; you edit it and press **Learn this**. Only then does the routine learn it (nothing is learned from the suggestion alone) and this message comes off that routine. The matcher is shown the rules next to the routine's description, so the same kind of message is turned away next time, whichever matcher answers. If the model cannot be reached, or AI is off for the account, your own words are offered as the rule and the message is never sent to a model. Rules are listed on the routine in Library → Routines, each with a button to forget it; only the newest 8 are kept; editing the routine never erases them. This does not retrain Jev or Claude (third parties): it changes what the routine says it is for.
  - **Starting a routine now shows the agent** at the top right of the message (the message is linked to the agent, and logged like any hand-over). An agent already on the message is kept.
  - **Drafts carry only your new text, not the whole mail trail.** A reply saved as a draft no longer pastes every earlier email under it (that is what made long threads "too long"); it is still a reply in the same thread. A reply you SEND still carries the trail, as in Gmail. The text a model reads for a reply, a summary or a routine also has the repeated quoting taken out (the same thread went from about 490 to 274 bytes in a small test, and a 12-message growing trail shrank by more than 5 times).
  - **Inbox center panel.** The tabs (All, You, Mentions, Other), the search box and Focus now show in the list, the grouped list and the map (before, the map had search only); a tab narrows the map too. The row with the "select all" checkbox is gone when nothing is selected. Select all is now **⌘A** (Ctrl-A), which selects the loaded page and still says how many; in the search box ⌘A still selects the text; the bar that appears once something is picked keeps its box to clear.
  - Checked: backend tests for every action, filter, no-AI path, limits, conversion, the save rules, Wrong (confirm, edit, cap, forget, AI off, wrong routine) and the agent link, with mutation checks (a few survivors were equivalent or were closed with new tests); web tests for the form, rows, Wrong, the map and layout parity, ⌘A and paging, with 14 mutations caught; full Go api suite and full web suite pass (1694 tests). Run on a copy of your real database as above.
  - NOT seen in a real window. The suggestion text for Wrong needs the pet's model: not exercised on your account. A routine with a filter and "Hand to an agent" still obeys the 3-an-hour and 3-at-once agent limits; the direct ones only a safety cap of 50 a sweep.

-149. **Try lists every matching routine, each with its own Start (asked 5 Nov) (0.1.214)**
  - Before, Try said "Would go to X" and offered Start for that one routine only. Now it is a **list** of every routine that could take the message (enabled, and passing its group filter), in a row each with a **Start** button beside it. The model's pick is marked **Best match** and its Start is the filled button; the others are outlined. "Best match: X · reason" sits above the list, or "No routine looks like a match", and the list and Starts still show then, so you can start any routine by hand.
  - Several routines can be started on the same message, each handing it to its own agent. A started row says "Started: <agent> has it" and cannot be started twice; a failure shows on its own row only, and that row can try again. Closing clears the marks.
  - Server unchanged: it already returned every routine considered. With none passing the group filter there is no list, only the reason.
  - Checked: one test covering the list, the marker, starting a non-best routine with its own id, per-row state and errors, retry, no-match and none-considered; 6 mutations caught; full web suite 1683 passed. NOT seen in a real window.

-148. **Pick an agent from your groups, not a dropdown (asked 5 Nov) (0.1.213)**
  - One shared agent list, used in three places so they look and behave the same: the **routine form** ("Hand it to", was a dropdown), the **triage "Hand to agent"** choice, and **Hand over to an expert → An expert already on it** (which now shows groups too).
  - It shows **every group from your sidebar** (sub-groups indented, empty groups too) with its agents under it, and the agents that are in no group under "Not in a group". Inside a group the best match comes first (already on this, works in this project, working now, newest), with the same reason tags as before. A search box filters by agent name, folder **or group name**; groups with no match disappear while you search.
  - The list waits until both agents and groups have loaded, so agents never flash under "Not in a group". An agent a routine points to that is no longer listed stays selected under its old name while you edit. The triage choice keeps its "Choose when handing over" first row.
  - Not changed: **A new expert** still picks a group through the composer, as before.
  - Checked: 5 new tests (groups, nesting, empty, ungrouped and orphaned, search by name, folder and group, selection, none row, kept agent, and the hand-over tab end to end) with 8 mutations caught; updated the routine, inbox and triage tests to the new list; web suite 1683 (one unrelated draft test flaked once under load and passed 3 times alone). NOT seen in a real window.

-147. **Start a routine from Try (asked 5 Nov) (0.1.212)**
  - After **Try** says "Would go to <routine>", a **Start <routine>** button appears. It hands the message to the routine's agent now, the same way the automatic run does (same brief, same entry in Library → Routines → Executions, followed in the pet's Sent tab). It also records the routine as the one for this message. The message can be old or already handled, and the hourly limit does not apply because you pressed it.
  - Kept: AI must be allowed for that message's account; a routine takes a message once (a second press says "already took this message" instead of sending twice); an agent that cannot be reached says so and leaves no stuck run; no Start is offered when no routine would take the message. It only prepares a draft or a report, never sends, so it asks no confirmation.
  - The old note now reads "Trying started nothing and saved nothing."; after Start it says which agent has it.
  - Checked: backend test (old mail, brief, run recorded, card match, twice, AI off, unreachable) with 5 mutations caught; UI test with 4 mutations caught; full web suite 1678 passed. NOT seen in a real window or with a real agent.

-146. **Routine on a message: highlighted, and Create from the message (asked 5 Nov) (0.1.211)**
  - The routine line on a message's suggestion card is now its own highlighted band (brand colour when a routine took it, amber when none did or none is decided) with a bolt icon and the routine name in bold, instead of a small grey line.
  - **Create** sits beside Wrong?/Choose and Try, and **+ New routine** is at the end of the Choose list. It opens the routine form already filled from the message: its group and sub-group, "the message is about" from the one-line ask the read made (else the title), and the agent the read suggested. Change anything, Save: the routine is made **and chosen for this message** at once. Nothing is saved until you press Save.
  - Checked: 2 new UI tests, 4 mutations caught (no group, no topic, not chosen after save, no + button); full web suite 1677 passed.
  - NOT seen in a real window. The topic suggestion is the read's ask as written, not a rewritten "kind of mail" description. A smarter suggestion (generalised across similar mail) is not done.

-145. **Save tokens: a Preferences switch for short agent replies (asked 5 Nov) (0.1.210)**
  - Preferences → **Save tokens**. On: every session started afterwards is told to write the shortest reply that is still complete and exact (no greetings, filler, hedging or restating the question). Code, commands, paths, error text and numbers are never shortened, and warnings or irreversible actions stay in full.
  - Works on every runtime: Claude Code gets it as an appended system prompt on each turn (joined with the Reply style text if that is on), Codex and jcode get it ahead of the first prompt. Sessions already running keep how they started for Codex and jcode. It survives a restart. This is Dispatch's own wording of the idea, not the Caveman plugin.
  - Saving it does not touch the Reply style switch, and the other way round.
  - Checked: backend tests (both switches joined, saving one leaves the other, restart reload, off removes it everywhere) with 5 mutations caught; 3 UI tests. NOT measured: how many tokens it really saves. That depends on the work, and tool output and file reads are not shortened.

-144. **Agents never start in "/"; a default agent location; the pet and its memory under ~/.dispatch (asked 4 Nov) (0.1.209)**
  - Bug: after 0.1.208 a hand-over could start an agent in `/` (seen at 09:48), because the Inbox used the folder picker's root as the agent folder and that root became `/`. Now the page sends no folder and the **server** chooses: the folder you named if it is fit, else your **Default agent location**, else a new folder per task under `~/.dispatch/local-trust`. "Fit" refuses the root of the disk, system folders (including bare `/private`, `/var`, `/opt`, `/Users`), your whole home folder and `.ssh`, `.aws`, `.jcode`, `.config`, `Library`. The OS temp folder stays allowed.
  - Preferences → Default agent location: shows what is used, **Choose a folder** (the same browser as New project) and **Use the Dispatch folder** to reset. The server refuses a bad choice with the reason. Only the person at the Mac can change it, so a phone or a shared-server account cannot.
  - Pet: its folder is now `~/.dispatch/pet`. The old `~/.jcode/assistant` is **copied** over once (never moved, never overwritten, symlinks skipped), so your attachments and the pet's config come along and the old folder stays as a backup you can delete. Sessions recorded in the old folder are still recognised as the pet's. `pet/MEMORY.md` is a readable, generated copy of what the pet knows, rewritten after every change (add, edit, pin, forget, start over, the pet's own notes). The database stays the source. Only your own memory is written there, 0600, and only in local trust.
  - Design: `docs/ADR/015-dispatch-home.md` (layers, layout, what does not move, remote: same layout everywhere, one home per account on a shared server with the setting owned by the admin, phones read the Mac's home through the relay).
  - Also in this release: the session tab strip scrolls sideways with the mouse wheel and keeps the active tab on screen; dragging a session or group in the left list scrolls the list near its top and bottom edge.
  - Checked: backend tests for the folder choice (never `/`, never a system folder, confined accounts keep their workspace, defaults followed and not followed when unfit), the location API, the pet copy and the memory file, with mutation checks (all caught except one equivalent); 5 UI tests for the setting with 6 mutations caught; 9 tests for wheel and edge scrolling with 7 mutations caught. Run on a copy of your real database: the API refused `/` and your home folder, accepted a project, cleared; the pet folder was copied (5 files) and `MEMORY.md` came out with your real notes.
  - NOT seen: the tab wheel and the drag auto-scroll in the real app window (the browser tool could not send a real wheel or a real drag), the Preferences screen on screen, and the move on your real `~/.dispatch`. Please try the tab strip wheel and a drag to the bottom of the list after updating.
  - The leftover test file `~/.jcode/assistant/files/20261031-080907.716-notes.txt` was copied along. Say the word and I will delete it from both places.

-143. **The desktop app can choose any folder on the Mac (asked 4 Nov) (0.1.208)**
  - Before: even the desktop app, with nobody else on the machine, could only browse and start agents inside `~/workspaces/<you>`, so a project anywhere else had to be copied there. Now the folder picker, "Continue a project", new sessions, terminals and the interview all accept any folder on the Mac. The picker opens at your home folder, shows "This Mac" at the top of its path and can go all the way up.
  - Still confined, on purpose: a shared server (accounts with tokens) keeps each account's own workspace; a paired phone (directly or through the relay) is served as you but keeps the personal workspace, so a lost phone is not a file explorer for the whole disk; a hand-over that starts a new agent starts it in your workspace, not at the root of the disk. Hidden folders (`~/.ssh`, `~/.jcode`) are still never listed. Superadmin override `JCM_SUPERADMIN_ROOT` still works as before.
  - Checked: 9 new backend tests (the desktop reaches any folder, starts at home, can start a session outside the workspace; a paired phone, token accounts and hand-overs stay confined) with 11 mutation checks, including phones not being marked, everyone getting the machine, and the hand-over agent starting at `/` (the last one needed a better test and now fails properly). Picker path tests (4 mutations). On a data copy in local trust: browse showed `/Users/bhargava` with parent `/Users`, a folder in `/tmp` outside any workspace listed and marked as a repo, a real session started in it, a missing folder still refused, no hidden entries; the real picker dialog opened at your home folder and listed it.
  - Not seen: the picker's "This Mac" breadcrumb in a real window (the page text I could read did not include that bar), and a paired phone for real (only through the phone handler in tests).

-142. **A draft showed as "Draft" in the list but not in the open thread (asked 4 Nov, "Re: RITM7893600 - EPFO Service Down") (0.1.207)**
  - Found on your real data, read only: the draft was in Gmail, in the Drafts list (6 drafts) and flagged on the item, and the server returned it correctly when asked. A freshly loaded thread showed it with Edit draft, Send and Discard. What failed was a thread that was ALREADY OPEN when the draft was saved (an agent or the pet saved it, or Gmail): the page kept the copy it had read, good for 5 minutes, so the row said "Draft" over a thread that showed none and offered nothing to edit or send.
  - Fix: when the list says a mail thread has a draft and the thread on screen shows none, it reads the thread again once. It does not loop: if Gmail genuinely returns no draft (one deleted a moment ago) it asks once more and then waits at least a minute before asking again.
  - Checked: a test where a draft appears on an open thread (fails without the fix), a test that the extra read happens once and stops even when every read returns new data, mutation checks on the re-read, the loop guard and its timer, web suite green apart from a Freshdesk test that timed out under load and passes alone 4 of 4.
  - Until you update, opening the thread again (or switching away and back) shows the draft.

-141. **Pet: dragging follows the cursor, and a pet on the left no longer jumps right (asked 4 Nov) (0.1.206)**
  - Dragging: the pet ran away from the cursor for two reasons. macOS was also dragging the transparent window background on top of the page's own drag (so it moved twice as far), and the page reported distances measured inside the window that was itself moving. Now only the pet's own drag moves the window, and the shell follows where the cursor really is on screen (the page just says "pressed" and "released").
  - Popups: the panel always grew to the pet's left. On a pet at the left of the screen that ran off the edge and was shoved right, taking the pet with it. Now the pet's own position is the fixed point: the chat, cards and bubbles open toward the middle of the screen (to the right of a left pet, to the left of a right pet) and the pet button does not move. It moves only when a tall panel genuinely does not fit (up or down, never sideways). A pet carried across the middle while a popup is open reopens it on the other side.
  - Saved position is unchanged, so nobody's pet moves on update.
  - Checked: the placement and drag maths (`mac/test-pet-geometry.sh`, 98 checks, 11 mutations caught, including "always opens left" and "moves twice as far"), the page's drag and side layout (7 mutations caught), the whole shell compiles, web suite 1651/1651.
  - NOT checked: the real pet in the real window. I could not drive the mouse or take screenshots without disturbing your live app. Please try it after updating: drag it around (it should stay under the cursor), then park it on the left edge and click it (the pet should not move, the chat opens to its right).

-140. **Routines: an executions list (asked 3 Nov) (0.1.205)**
  - Library → Routines now has **Executions** under the routines: every time a routine took a message, newest first. Each row shows the message, how it ended (working on it, draft ready, finished with no draft, reported back, could not start, did not finish), which routine, when, how long it took (or "still going"), and the note when something went wrong.
  - Filter by routine and by outcome; 25 at a time with **Show more (n left)**. **Message** opens the message; **Report** (or **Agent**) opens the agent's session. Refreshes itself every 10 seconds.
  - Deleting a routine used to delete its runs too. It no longer does: the history is a record of what happened, and those rows show as "A deleted routine".
  - Server: `GET /api/v1/routines/runs?routine=&state=&limit=&offset=` (limit capped at 200).
  - Checked on a data copy with 36 seeded runs (including a deleted routine's): the list, the count, "Show more (11 left)" and the final page, the Could-not-start filter (1 run, with its note), and Report opening the agent's session. Backend and web tests with mutation checks on order, filters, paging, the cap, the total, names, and the page reset when a filter changes.

-139. **Docs: shareable documents in a session, like Claude artifacts (asked 3 Nov) (0.1.203)**
  - Plan in `docs/PLAN-docs.md`. The old "docs" were jcode's side-panel pages: read only, tucked in Memory, no history, no sharing. They still show, and now have **Save as a doc**.
  - A **Doc** belongs to a session and has versions. An agent writes one with the MCP tool `doc_save` (also `doc_list`, `doc_read`), the same way Claude makes an artifact. Saving the same `doc_id` adds a version, and an unchanged save adds none. Kept: 50 versions, 200 KB each.
  - Agents are read-only in Dispatch, so `doc_save` is marked "own work": a read-only agent may write a doc and nothing else that changes things (checked: `inbox_done` is still refused). Agents on a Dispatch-started Claude or Codex turn are told on their first turn that `doc_save` exists and what their session id is.
  - You: read, edit (adds a version), restore a version, copy, download `.md` or `.html`, delete. Where: a **Docs** section in the session panel (and a full-width tab) and **Library → Docs** with search.
  - Sharing: anyone who can see the session can read and edit its docs. Only the owner can make a **share link**, delete or switch the link off. The link opens a read-only page for anyone **signed in to this Dispatch**; turning it off kills it for good, and turning it on again makes a different link. It is not a public web page: that needs a hosted copy (ADR 014).
  - HTML docs show in a frame with no permissions (no scripts, no same-origin, no forms). Markdown goes through the app's own renderer.
  - 0.1.204: closing the gap for your own jcode sessions. Every agent that connects to Dispatch is now told on connect to save keepsakes with `doc_save`, and to leave `session_id` out when it does not know its id. A doc with no session shows **Not filed**, and its page has **File under a session** (and **Move**) to put it in one, owner only, only into a session you can see.
  - Checked on a data copy: a read-only agent wrote, then revised, a doc through the real MCP bridge (2 versions, "added publish step"); `inbox_done` was refused for it; the page showed in Library → Docs and the doc rendered; the link opened a read-only page and a wrong token gave 404; an HTML doc with a script inside stayed inert. Backend and web suites green (the 2 live Codex tests excepted), with mutation checks on access, the sandbox, versions and sharing.

-138. **Routines can be edited and act on any inbox item (asked 3 Nov) (0.1.201)**
  - Routines have an Edit button (name, group, description, agent, instruction, on or off). An edit keeps the routine's start date, so it never sweeps up old messages.
  - A routine is no longer email only. It works on a GitHub PR, Slack, Teams, Outlook or Gmail item. Your "any PR raised on idg-integration-hub" routine now fits PRs (6 of 8 real PRs in a dry run).
  - For anything that is not an email the agent is told to report and never post, and the run shows as "reported" with an Open the report link.
  - Wording says message instead of email. Proven by tests that fail when the feature is removed (including the start date).
  - Checked in a real page on a data copy: Edit prefills, saves one routine (no duplicate, start date kept). 0.1.202 fixes the Library menu blurb that still said mail only.
  - Also in this build: the phone relay is skipped on test copies (`JCM_NO_RELAY=1`).

-137. **Pet "hand over" works from any page (asked 3 Nov, MCA PR #520) (0.1.201)**
  - The pet said "that belongs to a page that is not open" because hand over was a page only action. There is now a server tool `inbox_handover`, and about 40 other page actions have a server twin the pet falls back to.
  - A test now fails if a page action is added without its twin.
  - Checked on a data copy: a new agent got the PR brief, the item was linked, and it showed in Sent and the activity log.

-136. **A group's written description now files mail (asked 3 Nov, "yes") (0.1.200)**
   Preferences -> Groups has a line per group saying what belongs there. Until now it only advised the model. Now, for
   NEW mail that none of your filters has filed, those descriptions are put to the same matcher routines use (Jev, Claude
   if there is no key): the answer is ONE group or none, decided once per mail and kept, at most 30 per pass, never on an
   account where AI is off, and never when you have written no description (no call at all). A mail a description files is
   not sent to the model to be filed; one that matches nothing goes on to the model as before. Unsure means none.
   ORDER OF AUTHORITY, held by the store itself: you moved it > a filter of yours > a group description > the model's guess.
   A filter replaces a description's filing (a filter is exact); a description never replaces yours or a filter's; a model
   guess never replaces a description's. The group chip shows a small mark and says "Filed here because it fits what you
   wrote this group is for".
   CHECKED: tests for filing, one-or-none, decided once, 'none' kept, order of authority at the engine and the store, no
   description = no call, a failed match keeps nothing, the 30 cap, AI-off accounts, the filing pass (the filed mail is not
   in the model's prompt), the chip; 6 mutation checks caught, plus one that survived (a description replacing your move
   or a filter's) which led to a store-level test and is now caught. REAL, on a copy of your data, with real Jev: I cleared
   the filing of 7 real mails, wrote two descriptions (HDFC > PAN verification, Other > Travel notifications), ran the real
   filing pass: 7 of 7 right (2 PAN mails -> HDFC > PAN verification, 2 Air India mails -> Other > Travel notifications,
   3 unrelated mails -> none). A second pass asked nothing (7 decisions before and after).
   NOW SEEN on a real page (copy of your data, relay off): a mail a description filed shows the small mark and the tooltip
   "Filed here because it fits what you wrote this group is for"; moving it by hand made the pet ask why, and your move
   replaced the description's filing and cleared the marker.
   SIDE EFFECT OF MY TESTING, please read: the test servers I ran on COPIES of your database (this time and in the earlier
   checks of -134/-135) connected to your phone relay, because the copy carries its settings. Your real app shows connected
   and every test server is stopped, but a second server with the same address may have briefly displaced your phone's
   connection while each ran. If your phone ever lost the Mac for a few minutes around then, that is why. FIXED in 0.1.200: the server now has JCM_NO_RELAY=1, which
   keeps it from dialing the relay at all (test: saved but never connects with it, connects without; one mutation caught).
   Every copy I start from now on sets it; the last one made zero relay connections. The copies also ran the normal read-only syncs of Slack, GitHub and mail
   (they read, nothing was sent or changed at the source).
   NOT DONE: description matching does not re-read mail the model already filed (new mail only, as asked for routines).

-135. **Fix to -134: the pet offered a filter that was too broad (found on the real page) (0.1.199)**
   Running the shipped 0.1.198 on a copy of your data and moving a real HDFC mail through the real page: the pet's card
   offered "domain:hdfc.bank.in, catches 393 mails, 151 would move" for the sub-group "Onboarding Followups". One tap on Keep
   would have sent every new HDFC mail there. Now a proposed filter is offered only when at least 40% of what it catches
   already sits in that group. Same real page, a mail moved into "Other > Travel notifications": the card offers
   domain:airindia.com, "Catches 16 mails" (15 already there), Keep saved it as a filter for new mail, no old mail was
   moved, and the lesson was kept. With the HDFC move it now offers nothing (it just says thanks) and saves the lesson.
   So the pet's filter offer is seen working on the real page (on a copy of your data, with the shipped binary).
   STILL OPEN from your request: (1) a written DESCRIPTION per group already exists (Preferences > Groups, "what goes in
   this group") but it only advises the model; it is not a rule that matches mail the way a routine's description does.
   Say if you want group descriptions to match mail the same way (Jev), then it is a small change. (2) The bulk "Move to
   group" button still never asks why (it is one decision, not a sample), by design since -109.

-134. **Control how mail is tagged to a group with filters; learn a filter when you move a mail (asked 2 Nov) (0.1.198)**
   FILTERS. Preferences -> Groups: under every group and sub-group, "Add a filter: mail that matches is filed here".
   A filter uses the Inbox's own filter language (what works in the search box works here): from:, domain:, subject:,
   body:, word:, to:, in:, -term for "not". New in the language, for both the app and the server: domain:hdfc.bank.in
   (the sender's domain or a sub-domain, whole labels: "hdfc.bank" and "ank.in" do NOT match, nor "hdfc.bank.in.evil.com"),
   body:... (the message text, not the headers) and word:PAN (a WHOLE word: finds "PAN" and "PAN-card", never "company").
   Several words in one filter must ALL match; several filters into one group are an "or". The FIRST filter (oldest first)
   that matches files the mail. While you type you see how many mails it would catch and which would move; nothing is
   written until you press "Add for new mail" or "Add and file what it catches now".
   ORDER OF AUTHORITY: a mail YOU moved stays where you put it > a filter of yours > the model's guess. A filter files in
   code before the model is asked (a mail a filter files is not sent to the model to be filed, which saves a call), in the
   filing pass and at the start of triage. Deleting a filter leaves its mail where it is. The group chip on a mail shows a
   small filter mark and says which filter filed it.
   LEARN FROM A MOVE: moving a mail already made the pet ask why and keep a lesson (-109). Now, after your answer, it also
   offers up to 3 filters made from that mail and your own words (the sender's domain, or the address for gmail.com and
   other personal mailboxes, never a whole provider; and words you said that really are in the mail, as whole words), each
   measured on today's Inbox ("Catches 5 mails, 2 would move"), with Keep or No thanks. Nothing becomes a filter until you
   press Keep. No model call is used for any of this.
   CHECKED: backend and web tests (filter language: 20 new shared cases run by BOTH engines; authority order at the engine,
   the store and the routes; no model call for filed mail; preview writes nothing; proposals; the pet card; the chip;
   11 mutations caught. One survived at first: the store's own guard for your moves had no test of its own, because the
   engine guarded it too; I added a store-level test and it is caught). REAL, on a COPY of your database (1,225 mails,
   315 filed by you): domain:hdfc.bank.in previewed 389 mails (185 would move); domain:hdfc.bank matched 0; with subject:PAN
   the filter filed 9 mails, 0 of 200 of your hand-filed mails moved, but only 1 of the 9 was really about PAN (the rest had
   "company" in the subject): that is why word: exists. With word:PAN: 10 of 10 filed mails have PAN as a whole word.
   NOT CHECKED: the filter form and the pet's filter card in the real Mac window (only in tests and the API on the copy);
   a real move on your real data (it would ask you a question). The model's own filing still guesses where no filter applies.

-133. **Routines: "Try on a past email" and "Wrong routine?" (asked 1 Nov) (0.1.197)**
   On the email's suggestion card the routine line now has two small controls.
   TRY: shows which routine WOULD take this mail and why, on any mail, old ones too. It uses the same matcher and the
   same group filter as the real thing, but ignores "arrived after the routine was made" (that is the point of trying
   an old mail). It starts no agent, saves nothing, leaves the kept decision alone, and refuses accounts where AI is off.
   WRONG? / CHOOSE: pick another routine, or None, for THIS mail. Your word replaces the model's and is the last one
   (the model is not asked again). It starts nothing itself, and does not make a routine take mail older than itself.
   The line now also shows "No routine decided yet" on mail nobody has looked at, so Try works there.
   Tests: dry run starts nothing / saves nothing / keeps the old decision / refuses AI-off, the choice replaces and can be
   none, an unknown routine or mail is refused, the card flows; 3 mutations caught. Also fixed a flaky test of mine
   (attach, failed 1 run in 6, now 0 in 15). NOT DONE: a bulk "Try this routine on my last 30 mails" view.

-132. **Routines can be described in words; each mail goes to one routine or none (asked 31 Oct, 1 Nov) (0.1.196)**
   A routine now has a group, a description, or both. Each is a FILTER: a mail has to pass every one that is set; at
   least one is needed. New mail only (as before). Every new mail is decided ONCE: one routine, or none. It is shown on
   the email's suggestion card ("Routine: X" with the reason on hover, or "No routine matched").
   HOW IT MATCHES (cost): the group is checked in code, free. Words need reading, so only then is a matcher asked, and only
   among the routines that passed the other filters. No call at all when nothing could take the mail, or when the only
   candidate is one group-only routine. The decision is kept per mail, so it is never asked twice, and a failed call keeps
   nothing (asked again next sync). At most 20 decisions per sync. The matcher is Jev (TypeSafe; your key is in jcode's
   typesafe.env) and Claude when there is no key or Jev fails (JCM_ROUTINE_MATCHER=claude|jev forces one). Jev sees only the
   sender, subject and the first 1500 characters of a mail on an account where AI is allowed. Unsure (confidence under 0.6)
   means NONE: a wrong match starts an agent, a missed one costs nothing. Every safety rule on a run is unchanged (drafts
   only, 3 an hour, 30 minute timeout, one run per mail).
   MEASURED with the real Jev on 10 invented emails and 3 routines (kit, invoice, UAN): 10 of 10 right, about 0.3 s each,
   roughly 0.0004 USD per 10 mails. That sample is small and made up by me: watch the first real days.
   Tests: filters, one-or-none, decided once, no call for known answers, Jev request shape (what it is shown), Claude
   fallback, whole sweep with two routines and three mails; 3 mutations caught. NOT DONE: "Try on a past email" (see which
   routine would have matched without starting an agent), and a "wrong routine" correction button.

-131. **No horizontal scroll in the pet (asked 31 Oct) (0.1.195)**
   Found on your real chat: a pet answer with a five-column table (RHID, candidate, stage, kit approved) was 17 px
   wider than the message list, so the whole chat scrolled sideways. Now tables in the pet's small panels are fixed
   to the panel width and their cells wrap (even inside a long id or link), code blocks wrap instead of scrolling,
   and the message list hides sideways overflow. Checked in real Chromium at 400 px: the same kind of table and a long
   code line fit with no overflow. The other pet tabs and cards had none (measured). A guard test pins the rules.
   Trade-off: a very wide table gets narrow, tall cells instead of a sideways scroll.

-130. **Pet Tasks tab: taller, grouped, honest (asked 31 Oct) (0.1.194)**
   The tab now groups tasks by project, each group folds and opens from its header (and Expand all / Collapse all);
   which groups are open is remembered. Yours is open by default, the others are folded, so 83 tasks are 5 lines
   to start with. Order: yours first, then the project with the most recent activity; newest first inside.
   "Needs you" was on all 83 tasks, so it said nothing: it is now said once in the group header ("all need you"
   or "3 need you"), and a row is marked only when some in its group do not need you. The add box moved to the
   bottom, the list got the space it freed (405 px of rows in the 600 px chat, was 158), titles take two lines.
   Checked at 400x600 in real Chromium with 83 tasks in 5 projects: groups fold and open, Expand all shows 83, a real
   wheel scrolled it.

-129. **Release notes for 0.1.193 (31 Oct): scroll, attachments, Tasks tab, Routines in Library, learning from sent mail**
   (1) The pet's plain bubble and notification card scroll when the text is long (wheel-tested in real Chromium
   at the pet window size: both moved 0 to 300).
   (2) The pet chat takes files and images: a paperclip, paste, or drop. Each is stored in the pet's own folder
   and the question carries its path; the pet gets the `read` tool for THAT question only, and the server drops
   any path outside that folder (links and ".." included). Checked with the real jcode: it read a text file
   (said the codeword) and a red PNG (said "Red"). Up to 8 per question, 10 MB per image, 50 MB per file.
   (3) A Tasks tab in the pet: Open / Waiting / Done, "Needs you" first, tick to finish, add your own at the top,
   tap an agent's task to open its session. Looked at in real Chromium at 340x420: scrolls, stays inside the panel.
   Your own tasks have no session, so tapping those does nothing.
   (4) Routines moved to Library (it is no longer in Preferences); the pause message points to Library.
   (5) Preferences -> Writing: "Find my habits" reads a sample (40) of your recent SENT Gmail, takes only your own
   words (the quoted trail is cut, people on the Writing exclusion list and no-AI accounts are skipped), and PROPOSES
   rules. Nothing is saved until you press Keep. Tested: the model never sees the quoted text or the recipients.
   (6) Two data races in the tests (Freshdesk and Gmail base URL) fixed: the whole backend passes under -race.
   The 9 AM greeting was already built (-91), so nothing new there.
   NOT DONE, for next: the pet taking actions on its own (drafts first, then PRs: needs the repos, the reviewer and
   whether it may push a branch), a persona that builds up over time, routine templates, re-run on new replies.
   LATER, you said yes: phone talk with the Mac's voice (-67), phone updates without an APK (-76), WhatsApp (-51),
   the desk toy (-101). The failed pet send with an image should now be possible: tell me if it still fails, with the error.
   NOT checked inside the Mac app itself by you.

-128. **Release notes for 0.1.192 (28-30 Oct)**
   Released to the Mac and to stage: the paged Inbox (-122), the pet learning from draft edits (-123), the
   Drafts list refreshing when the window returns (-124), no "In a call?" while dictating (-125, Mac app),
   Compact clickable while a session runs (-126), Gmail replies carrying the earlier trail (-127).
   Two things to know about HOW it went out: (1) the first launch of the new Mac app did not start its server
   (I had stopped the old one a moment before), so nothing answered; a clean quit and relaunch fixed it, and
   the app now reports 0.1.192. (2) The stage build script (stage-build.sh) was missing from my scratch folder,
   so I wrote it again: it reuses the last build's checkouts, moves them to the pushed commit, refuses to go on
   if the commit is not the one wanted, builds the web app, and points "latest" at the new folder. Stage then
   installed 0.1.192, both new routes answer 401 without a login.
   STILL OPEN: the failed pet send with an image (needs the exact error and where the image was); the sign-in
   link you pasted on 29 Oct (which tool started it?); the Freshdesk sync test that fails about 1 run in 30.

-127. **A reply sent from the app went without the earlier email trail (asked 29 Oct) (released in 0.1.192)**
   CAUSE: Gmail replies are built here, and the message carried only the new text. Outlook replies are made by
   Outlook (it adds the conversation itself), so they were not affected. So the people on a Gmail thread got one
   email with none of what came before.
   FIX: each Gmail reply now ends with the earlier messages, newest first, the way Gmail does it: "On Mon, 26 Oct
   2026 at 5:30 pm, Priya Nair <priya@acme.example> wrote:" and the text under "> " (a message's own quoting goes
   one level deeper). When the reply has formatting, the HTML copy carries the same trail in an indented block
   with a left rule. It applies to a reply you SEND and to one kept as a DRAFT (so finishing it in Gmail sends
   the whole trail), and to a reply the pet or an agent sends. A message of yours that is still an unsent draft
   on the thread is not quoted. A very long thread is cut at 60 KB of text, keeping the newest messages. The text
   of an earlier message is escaped in the HTML, so nothing in it can run. If the thread cannot be read, the
   reply still goes, without a trail, rather than being refused.
   NOT CHANGED: forwards already quote the whole conversation. New emails have no thread. Outlook replies and
   Outlook saved drafts already carry the conversation from Outlook.
   CHECKED: 9 new tests, including one through the real "save as draft" and one that reads the raw message Gmail
   would receive (new text first, trail newest first, same thread and subject, the unsent draft not quoted,
   HTML escaped, capped, nesting, the reply goes if the thread cannot be read). 10 of 10 deliberate breakages
   caught, including taking the trail out of the send (the original bug) and out of the saved draft.
   NOT SEEN: a real email in your Gmail. Gmail's own look for the quote (the grey bar, "show trimmed content")
   may differ a little from mine; the text and order are the same. Attachments in earlier messages are not
   re-attached (Gmail does not either, for a reply).
   SEPARATE, NOT MINE: TestSharedInboxSyncReplyAndResolve (Freshdesk sync) fails about 1 run in 30 on the code
   from before this change too ("synced: []", a timing race). Left alone, noted here.

-126. **The "context is full" warning came up, but its Compact button could not be clicked (asked 28 Oct) (released in 0.1.192)**
   CAUSE: the warning's button was switched off whenever the session was working ("running"), with only a hover
   tooltip to say why, so it looked dead. jcode cannot compact in the middle of a turn, so the switch-off was
   right, but nothing on the screen said so. Two live sessions here were both running when I looked (one at 65%
   of its window, one at 10%), so the warning is easy to meet mid-turn.
   FIX: while the session is working the warning now says so in words ("This session is working, and jcode
   cannot compact in the middle of a turn") and the button reads "Compact when done" and CAN be clicked: it
   queues the compact and sends it the moment the turn ends ("It will compact as soon as this turn
   finishes"; the button then reads "Waiting for the turn . cancel", and a second click cancels). It is sent
   once and does not stay queued for the next turn. When idle it is the plain Compact button, as before.
   ALSO: a compaction whose "done" event never arrives (a dropped event, a restart) left the button on
   "Compacting..." for ever; after two minutes it lets go and says so.
   CHECKED: 5 new tests (clickable and says why while working; sent once when the turn ends and not again;
   cancel by a second click; idle is plain Compact; the stuck state clears), 7 of 7 deliberate breakages
   caught, including the old behaviour. Full web suite 1555 pass.
   NOT SEEN: on your screen, or a real long session running into the warning. I could not see the screen that
   had the warning (the front window was a spreadsheet). If the button was dead for a different reason than
   a running turn (for example a session that is open but not watched), tell me which session and I will
   look at that one. The "Compact context" entry in the session menu was already clickable while working;
   jcode then refuses it with the same message as before.

-125. **"In a call?" popped up while I was dictating (asked 28 Oct) (released in 0.1.192)**
   CAUSE: the Mac app notices a call by asking Core Audio whether the microphone is in use. That says only that
   it is in use, not by whom, and the only use it ruled out was a meeting Dispatch itself was recording.
   Dictating (Fn, the pet's mic, the composer's mic) also holds the microphone, so after 10 seconds of it the
   pet asked "In a call? Take notes".
   FIX: the watcher now takes Dispatch's OWN use of the microphone out before it decides: a recording, Fn
   dictation, and any of its web views capturing audio (the main window's voice and recorder, the pet's
   listening, the composer). After Dispatch lets go it also waits 6 seconds before counting, because the device
   takes a moment to report idle (without that, a long enough lag after dictation was itself taken for a call).
   A call from another app still needs 10 seconds of use that is not Dispatch's. Dictating in the middle of a
   call neither ends it nor offers notes a second time.
   CHECKED: the decision is its own piece of code with 12 tests (mac/test-call-decision.sh): dictation for 90 s
   is never a call, the lag after it is not a call, a real call right after dictating is still found, dictating
   during a call changes nothing, the next call is offered again. 4 of 5 deliberate breakages are caught,
   including the old behaviour (the two dictation tests fail); the 5th (no grace) was first missed and fixed.
   The whole Mac app compiles. NOT SEEN: on your Mac. The web-view check needs macOS 14 or later (you are on
   27); on macOS 13 the app still counts a web-view microphone as a call, as before. The Fn dictation and
   recording checks work on every version.

-124. **A draft sent from Gmail still showed in Drafts (asked 28 Oct) (released in 0.1.192)**
   WHAT I FOUND: on your running app, Gmail's live Drafts list no longer held "TAT for Override" (4 drafts, none
   of them it), and the server's own read of Drafts was right. The stale copy was in the page: the Drafts list
   was read every 5 minutes and, like everything else, not when the window came back to the front. A draft
   finished in Gmail's own tab is something this page cannot see happen, so it stayed until the next read.
   FIX: the Drafts list is read again whenever the window comes back to the front (focus, or the tab becoming
   visible), every 30 seconds while the Drafts list is the one on screen, and every 2 minutes for the left bar's
   count (was 5). Hidden tabs do not read.
   CHECKED: 3 new tests (a draft sent in Gmail leaves the list when the window returns and not before; also on
   the tab becoming visible; not read when the tab is being hidden); 3 of 4 mutations caught (the 4th, a
   change to how long a read stays fresh, makes no difference to these paths). Full web suite 1550 pass.
   NOT SEEN: on your screen. The fix is in the code and tests, not yet in your app (0.1.191 is installed;
   this ships with 0.1.192). Until then, switching to another view and back, or reloading, shows the true list.
   NOT DONE: Outlook drafts are read the same way, so they are covered, but I did not test an Outlook send.

-123. **The pet learns from your changes to a draft it made (asked 28 Oct) (released in 0.1.192)**
   WHAT YOU ASKED: when the pet drafts an email and you change it, it should learn from that: ask in the pet's
   messages itself, and update its memory.
   WHAT IT DOES: when the pet says "Draft ready" for a Gmail draft, it keeps the agent's text. It reads that
   draft again every minute. Once you have changed it and left it alone for a look (or it is gone from Drafts
   after you changed it, so you sent it), the two versions go to the model, the same way the composer's edit card
   already does. The pet then shows a card, "You changed my draft": what it saw ("You dropped the greeting")
   and one to three short questions with answers to tap. "Teach it" saves the rules you picked; "Just this
   once" or "Not now" keeps nothing. The same question is kept in the pet's chat, as its own message.
   WHERE IT GOES: each rule becomes a writing rule (Preferences -> Writing: used by every later draft, and saved
   as a jcode memory for your agents) AND a line of the pet's own memory about how you write (kind "voice",
   marked "edited"), so the pet itself writes like you. A rule that is an order or a secret is refused.
   QUIET BY DEFAULT: one question per draft, at most 3 a day, nothing if you changed only spacing, never for an
   account with AI turned off (its text is never sent to the model), never for a draft the composer's own edit
   card has already asked about. Off with the same switch as the "Draft ready" card. Every action is also a
   tool: pet_draft_edits (read) and pet_draft_edit_answer (change).
   CHECKED: server tests for the watcher, a full flow with a fake Gmail and a fake model (announced, edited,
   asked once; sent after changes; AI-off account never sent; only Gmail), the tools over MCP, 12 mutations
   caught (the MCP test caught a real bug: the tool dropped every rule it was given). Web: 13 tests, 9 more
   mutations caught. In a real browser at the pet window's size: the card fits beside the pet, no scrollbars,
   the window is asked to grow, and "Got it" shows before the card goes. That check caught a second bug: the
   card vanished the moment the server forgot the question.
   NOT DONE / HONEST LIMITS: Gmail drafts only (an Outlook draft cannot be read back as text yet). In memory
   only: a restart forgets which drafts it was watching. The model's real questions on your real edits, and the
   floating Mac window itself, were not seen; I used a fake model and the pet page in a browser. The pet looks
   about once a minute, so the question comes a minute or two after you stop editing.

-122. **The Inbox reads a page at a time from the server (asked 28 Oct) (released in 0.1.192)**
   WHAT YOU ASKED: get the counts per day, pull only the latest 100, organise them; the grouped list the same;
   next shows the next 100; select all selects the loaded 100 only but the count shows the whole ("1-100 /
   total", "101-200 / total"); search searches everything.
   WHAT IT DOES NOW:
   - The list and the grouped list read ONE page of 100 from the server (GET /inbox/page), not the whole inbox.
     The header says "1-100 / 235"; Newer / Older at the bottom move through it ("101-200 / 235").
   - Each day heading shows how many messages fall on that day across the WHOLE view, not just this page.
   - Select all picks the loaded page ("Select these 100"), and the bulk bar says "100 selected".
   - Search is asked of the server over the whole view (55 for "report" in Waiting, though 100 are loaded);
     "in everything kept on this Mac" still reaches done and archived (131).
   - Tabs (You, Mentions, Other and its kinds) are asked of the server, and their numbers are of the whole view.
   - The left bar's counts (per view, account and folder), the Inbox badge, the morning Brief, the banners, the
     pet's news and the task drawer all ask the server for what they need, so nothing downloads every message.
     The whole list is read only by the Map and Focus mode, which need every message.
   - Done, snooze, read and undo change the loaded page at once (the row leaves and "1-100 / 235" becomes
     "1-99 / 234" before the server answers).
   MEASURED on a copy of your data (1,027 messages): the page is 132 KB compressed and about 100 ms; the whole
   list was 672 KB and about 260 ms. The browser keeps 100 messages instead of every one.
   FALLBACK: a server without paging (an older Mac, a phone talking to one) answers only the whole list; the
   app cuts the same pages from it, with the same rules, so it still works.
   CHECKED: Go tests compare every page query with a plain filter of the full list (14 queries, the days in a
   caller's time zone, the cap on a page, tab counts, left-bar counts, the brief), 21 server mutations caught.
   Web: 1534 tests pass; new tests for paging, search, tabs, grouped, day counts, the fallback and the optimistic
   updates, 19 mutations caught. In a real browser on the data copy, every write blocked: 100 rows, "1-100 / 235",
   day totals 42 and 86, page 2 is "101-200 / 235", back to page 1, the tabs, search, the grouped list and its
   page 2, Done and undo, a row on page 2 opens, the Brief and the Map draw, no errors, no whole-list read.
   NOT DONE / HONEST LIMITS: with the Map open or Focus mode on, the whole list is still read (they need it).
   Select all is the page, as you asked: to clear 230 messages you do it page by page. Not seen on your own
   screen or the phone app. The first server-side numbers are from the data copy, not your live app.

-121. **Stop button in the pet while it works (asked 28 Oct) (released in 0.1.191)**
   WHAT IT DOES: while the pet is answering a question, its send button becomes a red Stop. Clicking it
   cancels the question: the request is cancelled, the server ends the model run with it, the chat says
   "Stopped." (not an error), and the Ask button comes back, so you can ask again at once. The kept
   conversation is left as it was (a stop does not start a new one, and is not retried).
   CHECKED: 3 web tests (Stop shows instead of Ask; Stop cancels and says Stopped; ask again after) with
   5 mutations caught, and a server test (a cancelled request is not retried, not reported as a failure,
   keeps the conversation) with 1 mutation caught. The model process really is killed when the request goes,
   and the call returns within 2 s even if jcode has started a helper (tried with stand-in programs, not with
   the real jcode on a real question).
   NOT DONE: Stop for a spoken turn in the in-window panel's voice mode (it has its own stop) and for the
   steps the pet has already run: a proposal you approved before pressing Stop is not undone.
   NOT SEEN: on your screen.

-120. **Inbox speed: measured the server, cut its biggest cost (asked 28 Oct) (released in 0.1.190)**
   MEASURED on a copy of your data (1,027 messages), the list call: about 430 ms on the server, 4.9 MB before
   compression (1.69 MB after; 80% of it is each message's full text). Of the 430 ms, 205 ms was deciding
   mention/kind for each message, mostly one pattern search over every message's whole text and a pattern
   rebuilt per message per name.
   FIX: plain substring checks for the newsletter words (same answers: a test compares it with the old
   expression on 16 samples) and the name patterns kept instead of rebuilt (test, 1 mutation caught that the
   first round missed). Deciding mention/kind: 205 ms -> 32 ms. The list call: about 430 ms -> about 230 ms.
   Same result: mention, kind and "to you" are identical for all 1,024 messages old vs new on the copy.
   NOT DONE (needs your go-ahead, bigger): server-side paging, or leaving each message's full text out of the
   list (the page uses it to search and filter, so every filter would need to move to the server). That is
   where the remaining 1.69 MB and the page's memory come from. Still about 230 ms per refresh of server time:
   read ~30, mention/kind ~32, leave-out rules ~20, the rest is writing the answer.
   Not seen on your screen: timing is from the data copy, not the installed app.

-119. **The pet showed a small cropped bubble when collapsed (asked 28 Oct) (released in 0.1.190)**
   CAUSE: the "Draft ready" card (-112/0.1.185) and the routine card were drawn on the pet page but not counted
   when the page told the Mac how big the window should be, so the window stayed pet-sized (72 x 72) and the
   card showed cut off beside the pet. The other cards (news, question, briefing, meeting, offer, bubble)
   were already counted.
   FIX: both cards now ask for the news-sized window. Tests draw each card with the stand-in Mac bridge and
   check the last size asked for is "news" (2 tests; 3 mutations caught).
   NOT SEEN: the floating window on your screen. I found the cause from the code and a failing test, not from
   a screenshot, so if a small bubble still shows once 0.1.190 is installed, tell me what it says.

-118. **A notice when a session ends without replying (asked 27 Oct) (released in 0.1.190)**
   WHY: your session "overall my system seems slow..." showed running, then idle, with no answer. The model
   API had returned stop_reason=refusal with 0 output tokens, right after a model switch on a 325k-token
   history. Dispatch could not tell that from a quiet finish.
   WHAT IT DOES: a turn that ends with no words, no steps, and that you did not stop raises "Ended without a
   reply" in Notifications, the Overview, the row's tooltip and the desktop banner ("<name> ended without
   replying. The model returned nothing for your last message (it can be a refusal). Try again, rephrase,
   switch model, or start a fresh session."). A turn you stop yourself never raises it.
   HONEST LIMIT: this is INFERRED from "the turn ended silently", not read from a refusal flag, so the wording
   says "can be a refusal". Checked with watcher tests on a mock bridge (silent, answered, ran a tool, stopped
   by you; 6 mutations caught) and web tests (4 mutations caught). Not seen on a real refusal or on your screen.
   SEPARATE FINDING: the machine was swapping (20 of 21.5 GB) with a Chrome renderer at 100% CPU. That is not
   what caused the silence, but it explains the slowness.

-112. **Routines on a group (part B, first version; your answers: drafts only, both places, quiet) (asked 25 Oct) (0.1.186)**
   WHAT IT IS: when new mail lands in a group (or one sub-group), an agent you pick reads it and leaves a
   DRAFT on the thread. Make one from a group (Preferences -> Groups -> "Add a routine", group already filled
   in) or in the library (Preferences -> Routines: list, last run, pause or resume, delete). The pet is quiet:
   nothing when a run starts, ONE card when it ends: "Draft ready" (Open draft), or "Finished, no draft",
   "Could not start", "Did not finish", each with the reason and Open message. A run is also listed in the pet's
   Sent tab like any message sent to an agent. Migration 42.
   DEFAULTS I CHOSE (you gave three answers, these two I decided): the agent is any session you pick from your
   list (OB - Data is one), messaged each time, not a new session; and a routine takes the FIRST mail only,
   one run per message, so later replies in a thread do not start another.
   SAFETY RULES BUILT AND TESTED: only mail that arrives AFTER you make the routine (old mail is never swept
   up); only mail waiting on you, filed in that group/sub-group, on an account where AI is allowed; at most 3
   runs per routine per hour and 2 agents working at once (the rest wait for the next sync); a run that never
   finishes is marked "Did not finish" after 30 minutes; a failed hand-over is a visible failed run, not a
   silent skip; a paused routine does nothing; the agent is told to save a draft with inbox_reply_draft and
   never to send, and if no reply is needed to say so.
   HOW "DRAFT READY" IS DECIDED: when the agent's turn ends, 20 seconds later the thread is read live from Gmail
   and "draft ready" is said only if a draft is really on it; otherwise "finished, no draft".
   CHECKED: backend tests for what a routine takes (6 conditions), the brief, the whole path against a fake
   Gmail and a recorded hand-over (hand over, no repeat, draft found, told once), no draft, unreachable agent,
   both limits, paused, timed out, two runs at once with different outcomes, the routes and their refusals;
   13 mutations caught. Web tests (library, make one, the save checks, pause, delete, from a group, the pet card
   in all four outcomes, told once); 9 mutations caught. Full suites green. Real: the real server started on a
   copy of your data with the routes working and refusing bad saves; the real hand-over route answered 404
   for a missing agent (so the "could not start" path is what a bad agent would hit).
   NOT CHECKED (honest limits):
   1) A real agent session actually receiving the brief and saving a draft. I did not start or message a real
      session on your account. The hand-over, the draft check and the card were each tested, not the whole thing
      with a real agent. Please make ONE routine on a quiet group and watch the first run.
   2) "Drafts only" is enforced in three layers, from what I checked in the code (not run for real): the brief
      tells the agent never to send; the routine itself has no send path; and any send tool an agent session
      calls (inbox_reply, mail_send, session_send, forward, delete) is HELD for your approval, it never runs on
      the agent's say-so (the app's MCP rule). So the worst a misbehaving routine agent can do is put an
      approval card in front of you, which you decline. Saving a draft is a "change", which sessions may do only
      when "Agent sessions" in Preferences -> AI access is at "change" or above. If it is at "read", the agent
      cannot save the draft and the run will end as "Finished, no draft": check that setting first.
   3) The floating Mac pet window and your screen.
   NOT BUILT: routine templates, re-run on new replies, and a routine for Slack or Teams. (Auto-pause is built, see -113.)

-117. **Double space works in the pet too (asked 27 Oct) (released in 0.1.190)**
   In a session's message box, two quick spaces on an EMPTY box start dictation and one space stops it. The pet's
   chat box now does the same: two quick spaces on an empty box start listening, one space while listening stops
   it, and what you said goes into the box to read and send (never sent for you). Same safety as the session box:
   only on an empty box (two spaces after a full stop stay ordinary typing), within 400 ms, no Shift or modifier
   key, and the first space is taken back out of the box. Only in the floating pet (where speech goes into the box);
   the in-window assistant's mic is two-way talk and is left alone. The mic button's tooltip now mentions it.
   CHECKED: 7 tests (start, first space removed, stop and words land in the box, after typing, slow, single, Shift,
   not outside the pet), 7 mutations caught; full web suite green (1512). Real page: in the pet page with a stand-in
   for the Mac's microphone bridge, real key presses: two spaces gave "listen" and the Listening strip, one more
   space gave "listen-stop" and the words in the box, and "Done.  Then" typed normally.
   NOT CHECKED: the real microphone and speech server on your Mac (the bridge was a stand-in), and the floating
   window itself.

-116. **The Inbox draws a page at a time and its answer is compressed (asked 27 Oct) (0.1.189, RELEASED 27 Oct, local and stage)**
   LIVE CHECK after the release: your live inbox answer, as a browser asks, is 1.69 MB (was 9.26 MB).
   MEASURED FIRST (live app): the inbox answer is 9.2 MB (77% of it message bodies), asked again every 30 s and
   every 3 s while a sync runs; and the page DREW EVERY ROW: Done = 799 rows / 22,531 page elements, Sent awaiting
   reply = 214 / 6,849, Waiting = 107 / 5,101. That second part is what froze the page.
   FIXED (a) ROWS: every list view (the plain list, the grouped list, search, a person's page) draws 50 rows and a
   "Show 50 more" button with how many are not shown. A new view, search or filter starts again at 50. The whole
   list is still held, so the counts, Select all, the bulk bar, j/k, "next after done" and search all still cover
   everything; a row the keys move to, or one you picked, is always drawn (the window grows to include it).
   Real page, on a copy of your data: Done draws 50 rows / 2,722 elements (was 799 / 22,531); Waiting 50 / 2,871;
   Show more gave 100; 8 presses of j left an open, drawn row.
   (b) BYTES: the inbox, search and spaces answers are gzip-compressed for any client that asks (browsers do).
   Real: 4.56 MB became 0.61 MB on the copy (7x); on your live data that is about 9.2 MB down to about 1.3 MB.
   Same answer either way (checked). Not applied to anything else, to errors, or to the app's own internal calls.
   CHECKED: 4 + 7 web tests (the paging rules, one page, Show more, last page, short list, Select all over the
   whole list, j past the page, new view resets, grouped list) and 2 backend tests; 5 + 5 mutations caught (two
   of mine at first did not apply or were not covered, and I fixed the tests). Full suites green.
   NOT DONE, on purpose: (1) the Map layout is not paged (it is a diagram, not rows). (2) The server still builds
   and sends all items each time, and the page still parses them: compression fixed the transfer, not the work
   at either end, so a very large Inbox would still be heavy. The real fix for that is the server sending a page
   at a time, which changes search, counts, the map and the pet's reads, so I did not do it without asking.
   (3) I did not trim message bodies out of the list: search and "waiting on" read them.
   ACCEPTANCE RUN ON THE REAL INSTALLED APP (0.1.189 on 127.0.0.1:7788, read-only, no mail touched):
     Waiting 50 rows / 3,443 elements, first row in 74 ms; Done 50 / 3,277, 117 ms (was 799 / 22,531);
     Sent awaiting reply 50 / 3,126, 69 ms (was 214 / 6,849). Select all in Done: "798 selected" (the whole
     list, not the 50 drawn). Search "onboarding" inside Done: 50 rows with Show more. A phone-width window (420 px):
     50 rows, no errors. No page errors in any run. The Map layout opens (2,017 elements, not paged).
   RELAY (the phone's route): a test sends a compressed answer through the real relay hub and tunnel: the
   compressed body and Content-Encoding arrive untouched, it is a fifth of the size, it inflates to the full
   answer, and a plain request gets a plain answer. The web client uses fetch, which inflates it itself.
   NOT OBSERVED: your own screen; a real phone; the app's page-load time as a number you feel (I measured rows,
   elements and time to first row, not "how it feels"); an Inbox far larger than yours; and the Map with many
   hundreds of messages (it is not paged and I did not stress it).

-115. **Drafts the pet made did not show in the Inbox (reported 27 Oct) (0.1.188, RELEASED 27 Oct, local and stage)**
   Cause, found by reading the code and checking against your Gmail: the drafts WERE saved (Gmail has your 4
   and the Drafts view lists them). But a tool the pet or an agent runs works on the server, and nothing told
   the page, and the draft save itself did not refresh the account. So the Inbox's "Draft" tag and its draft
   list showed a new draft only at their next scheduled refresh (up to 5 minutes), and the open conversation
   kept its old copy. It looked as if the draft had not been saved.
   FIXED two ways: (1) saving a draft (reply or new email, Gmail or Outlook) now reads the account again at
   once and drops the kept copy of that thread; (2) after any Inbox tool succeeds (draft, reply, forward, done,
   reopen, snooze, make task, file, mark read, leave out, run action, sort, rename) the server sends an
   "inbox.changed" event and the page reads the inbox, the drafts and the open conversation again. Read-only
   tools and failed ones send nothing.
   CHECKED: backend tests with a fake Gmail through the real tool route (the event is sent after the draft, not
   after a read, not after a failure; the account is read again after the save; 4 mutations caught); a web
   test that pushes a real socket frame through the app and sees the lists refetch (and fails when the app no
   longer calls it); full suites green. Real server and page: a read-only tool causes no event and no refetch.
   NOT CHECKED: a draft saved by the pet for real, because that writes to your mail; and the Outlook paths
   (written the same way, not run against Outlook). If a draft still does not show within a few seconds, tell
   me what you did (which pet action, which view) so I can look at that exact path.

-114. **The pet showed scrollbars (reported 27 Oct, with a photo) (0.1.188, RELEASED 27 Oct, local and stage)**
   The floating pet is a small fixed panel (72 x 72 closed). Its page had no overflow rule, so the closed chat and
   the pet's cards, which are laid out taller than that, made the web view draw a bar down the right and along the
   bottom. Fix: the pet page (html, body, #root) never scrolls. Nothing on it needs the page to scroll: the open
   chat keeps its own two scrolling boxes (checked). CHECKED in a real browser at the real panel sizes (72x72,
   260x300, 340x420, 400x600): the page is overflow hidden at all four, and the chat still has its two inner scroll
   boxes. A test reads the stylesheet so the rule cannot go quietly (fails when the rule is removed). NOT CHECKED:
   the floating window itself on your Mac (the browser run uses the same page and CSS, not the native web view that
   drew the bars). If a bar still shows, tell me which card is open when it does.

-113. **Routines pause themselves after repeated trouble; a time-bomb test fixed (0.1.187)**
   1) A routine whose last 3 runs in a row could not start or did not finish (an agent that is gone or stuck)
      is paused, and the run you are shown says so ("paused after 3 problems in a row: check the agent, then
      resume it in Preferences -> Routines"). A run where the agent finished without a draft is NOT a failure
      (it may simply need no reply), and a success in between resets the count. Tests: pause after 3 failures,
      after 3 timeouts, not after 3 "no draft", not when a success sits between, and you are told; 6
      mutations caught (I first had one that did not compile and one nothing covered, and fixed both).
   2) TestSharedInboxSyncReplyAndResolve was failing (it failed on the commit before mine too, 0 of 8): it used
      fixed October dates, and once those aged past the sync's catch-up cut-off the ticket was filed as done
      and never shown. It now uses dates relative to now. This was hiding in the suite as a known flaky; it was
      not flaky, it was a time bomb. Full backend suite is green.

-111. **The pet tells you when an agent leaves a draft: "Draft ready" (part C, first slice, asked 25 Oct) (0.1.185)**
   Built without waiting for the routine decisions, because it only watches and only opens. When an agent
   session finishes a turn and a NEW draft appears in your Drafts (Gmail and Outlook, read the same way the
   Drafts view reads them) within 10 minutes of it, the pet shows a card beside it: "Draft ready", the subject,
   who it is to, and Open draft. Open takes you to that message in the main window. It never sends, edits or
   deletes anything, and says so on the card. Closing it or opening the draft is remembered until the draft
   goes (sent or discarded), so it does not come back; a draft that returns later is announced again. It sits
   after an agent's question and before new-mail news. Turn it off in Preferences -> Your pet -> Draft ready.
   On by default, desktop only, in memory only (a restart forgets what was shown).
   HOW IT GUESSES: nothing in a draft says who made it. It is "new draft, soon after an agent turn ended".
   So it can be wrong both ways: a draft you started while an agent happened to finish gets a card; an agent
   that drafts long after its turn is missed. The first look after the app starts only learns what exists, so
   nothing old is announced (real check: your Gmail has 4 drafts, the list was empty after startup).
   CHECKED: backend tests (first look, once, agent-turn window, dismiss/gone/return, routes and off switch;
   6 mutations caught), web tests (card, open, close, closed stays closed against a racing server, count,
   the Preferences switch; 5 mutations caught), full suites green. Real: the watcher read the real 4 drafts at
   startup and announced none; the off switch round-trips.
   NOT checked: a real agent producing a draft (that needs a real session writing to your mail, which I will
   not do on your account), and the card in the floating Mac pet window. NOT built: the other checks in
   PLAN-routines.md part C (a session waiting a long time, an agent's offer of a draft in its last message),
   and all of part B (routines).

-110. **Routines on a group + the pet watching for pending actions (asked 25 Oct)**
   DESIGN WRITTEN (part C's first slice is built, see -111; part B's first version is built, see -112): docs/PLAN-routines.md. Needs five decisions from you (where routines live, drafts
   only or may send, what "OB - Data" is, how loud the pet is, re-run on new replies). Nothing runs yet.

-109. **Groups learn what belongs in them; ask why on a move; and two fixes (asked 25 Oct) (0.1.184)**
   1) DEFINE WHAT BELONGS IN A GROUP: Preferences -> Groups lists every group and sub-group with a box for a
      line in your words ("candidates HDFC HR chases about their kit"). Saved sealed (migration 41). The filing
      pass and triage both read these before they file new mail, as advice (a model still decides, and a message
      you moved yourself stays where you put it). A rename of a group carries its notes along.
   2) ASK WHY ON A MOVE: moving a message to another group or sub-group (map drag or the group chip on the
      message) makes the pet ask "what makes it belong there?" with three quick answers or your own words. The
      answer is kept as a lesson for the group it went to and shown in Preferences -> Groups, where you can
      forget it. It never nags: one question per 10 minutes, six a day, not twice for the same sender going to
      the same place, never for a bulk move or taking a message out of a group, off with "don't ask me these".
      Last 30 lessons per group are kept. NOT done: the bulk "Move to group" button does not ask (by design).
   3) CHECKED: backend tests (routes, replace/remove, 400s, lesson cap, prompt wiring for filing AND triage,
      rename; 5 mutations caught), web tests (question rules, whole chip -> pet -> lesson loop, the pane;
      5 mutations caught). Real, on a copy of your data: definition saved, the real EPFO mail moved and its
      lesson stored with its subject and sender. NOW ALSO CHECKED (after release, 25 Oct): (a) the real
      model: given two real-looking HDFC mails, with no notes it filed BOTH under "RippleHire"; with two
      one-line definitions in the prompt it filed them under HDFC > UAN verification and HDFC > Onboarding
      follow-ups, exactly as defined (one run each, not a statistical test). (b) the real page, on a data copy:
      moving the real BGV mail with the group chip made the pet's bubble appear in the page ("You moved ...
      from HDFC > Candidate onboarding documents to HDFC > Console vs HCM discrepancies. What makes it belong
      there?") with the three quick answers; typing an answer sent exactly one request, to the lesson route,
      with the right group, and none to the habit route. (c) Preferences -> Groups on screen: the groups and
      sub-groups, a box and Save for each, and the lesson just saved shown under its sub-group with the
      message it came from and a forget button. STILL not seen: the floating pet window on the Mac (only the
      in-page pet), and your own screen.
   4) "ONBOARDING KIT NOT APPROVED" NOT IN YOU: the mail starts "Dear Bhargva," (a letter missing). A greeting
      name may now be one slip off (a letter dropped, added, changed, or two swapped) when the name is 6+
      letters. "Bhargavi" and "Bharat" still do not match. Also found: a thread where YOU wrote earlier but the
      newest message is theirs was wrongly treated as your own mail (it read the last From line of the whole
      thread, which can be a quoted one). Now it reads the newest message's sender. Real data: that mail and
      the other "Dear Bhargava" ones are in You, and none of the 18 in You has a newest message from you.
   5) DRAFT TAG MISSING AFTER DELETE + UNDO (your report): the message list's Draft tag follows the sync, but
      the reader keeps a thread's copy for 10 minutes unless a new MESSAGE arrives, and a draft is not a
      message, so the copy never learned about the draft change. It is now read again whenever the copy and the
      list's draft flag disagree, and dropped at once after a draft is saved, discarded or sent from here.
      Test with a fake Gmail (delete, restore, discard; 3 mutations caught).
      WHAT I COULD NOT SETTLE: in your Gmail right now that thread has NO draft (Gmail lists 4 drafts, none on
      it, nothing in Trash). So I could not reproduce "list shows no tag while a draft exists"; what I could
      reproduce is the reader and list disagreeing after a change. If you restored it with Undo in Gmail and it
      still did not come back, Gmail may not have restored it at all. Please check, and tell me if it shows now.

-108. **Mail in You is no longer repeated under Mentions or Other (asked 25 Oct) (0.1.183)**
   Mentions now means: you are in To or named further down, and the sender did NOT greet you (that mail is
   in You). Other the same. So All = You + Mentions + Other, each message in exactly one. The "your rules
   keep N out of this tab" hint counts each hidden message under one tab too. Checked on a copy of your
   real data: All 119 = You 14 + Mentions 72 + Other 33, and the real UI shows those numbers and 14 / 72
   rows. Tests: web (list and counts, 2 mutations caught), a new backend test of the hidden counts (1
   mutation caught), full suites green. Side effect to know: the Mentions number drops by the size of You
   (it was 139 with 19 in You; now 72 of 119 waiting that day). Not seen on your screen.

-107. **"You" tab missed "Dear Bhargava" mail that follows a classification line (reported 25 Oct) (0.1.182)**
   Cause: the greeting had to be the first line of the mail, and HDFC mail starts with "Classification -
   Confidential" (or "[CLASSIFICATION: INTERNAL]", "[EXTERNAL EMAIL]", "CAUTION: ..."). Those banner lines
   are now skipped before looking for the greeting. Real mail on a copy: EPFO verification Confirmation is
   now in You, and You went from 12 to 19 of 139 waiting. 5 new cases, mutation-checked (removing the skip
   fails 3). My note under -106, that classification-line matches probably should not count, was WRONG: the
   banner was hiding real greetings, not creating false ones. Not seen on your screen.

-106. **"You" tab before Mentions: mail where the sender spoke to you by name (asked 25 Oct) (0.1.181)**
   Tabs are now All | You | Mentions | Other. You = an email (Gmail or Outlook) where, in what the sender
   wrote in the newest message, your name is in the opening line ("Hi Bhargava,"), tagged with @, or starts
   a line ("Bhargava, can you look"). Not counted: being in To, a passing mention mid-sentence, your name
   only in the history a reply quotes (On .. wrote, Outlook's From/Sent block, > lines), mail you sent, and
   Slack or Teams (they have their own DM and mention rules). Names used are the ones Mentions already
   uses (your address's parts and your account name). Count, saved choice and the "your rules keep N out of
   this tab" hint work like the other tabs. Rules decide it, no model.
   Checked: 15 rule cases (4 mutations caught), 4 web tests (4 mutations caught), full suites green. On a
   copy of your real data: 190 waiting, 12 in You (greetings and @ tags), "Hi Team" and "Dear Sir" stay out.
   Limits: a nickname that is not in your address or name is missed; "Bhargava" used as a greeting of
   someone else with the same name would count. Not seen on your screen.

-105. **Saving a message action failed: "generate must be text" (reported 25 Oct) (0.1.180)**
   Cause: the tool declares generate as text ("true") but the assistant sent a real true. Every tool
   argument declared as text now also takes a true/false or a number (same meaning); an object or a list
   is still refused. Seen for real on a copy: the exact call (Ask for details, generate true) now saves,
   and an object is still refused. 2 new tests, mutation-checked. Other tools with text switches are
   fixed by the same change. Not seen from the pet itself.

-104. **Starred messages show their star in the list (asked 25 Oct) (0.1.178, search fix 0.1.179)**
   A starred email (or a saved Slack or Teams chat) now shows a small amber star on its row, in the plain
   list and the grouped list (same row). I read "show it in the list view as well" as the star mark: the
   star used to appear only inside the open message. If you meant starred mail should also stay in
   Waiting after it is done, that is a different change: tell me. Tests: 2 new, mutation-checked.
   Seen on real data on a copy: the 3 starred messages in Saved show it. Waiting has none to show
   (all 3 are done). Not seen on your screen.
   Found on re-reading: typing is:starred in the search box (the web filter) returned URGENT mail, not
   starred mail (the backend filter was right, the two had drifted). Fixed in 0.1.179: is:starred and
   is:flagged follow the star, and is:done and is:waiting now work in the web filter too. 3 new shared
   cases run in both the web and Go filters, mutation-checked.

-103. **Big Outlook threads loaded in 20 to 50 seconds and lost files (found checking -102) (0.1.177)**
   Cause, measured against the real Outlook on a copy: the file lists were fetched with no $select, so Graph
   sent every file's bytes (about 100 MB for the 25-message thread), one message after another, and Graph
   throttled the burst (429) and those lists were silently dropped (file count wandered 118, 135, 146).
   Fixed: ask for the small properties only (contentId named through the file type, since a bare one is a 400),
   six lists at a time, and wait out a 429. Real thread now: 1.3 to 1.5 s, the same 146 files on four runs
   (was 19 to 27 s, and 118 to 146 files). Three tests, each mutation-checked, and the fake Graph now refuses
   the old request. Not seen on the user's screen. Other Outlook calls have no 429 handling yet.

-102. **Inbox batch: group greetings, Outlook attachments, grouped list, hand-over dialog (asked 24-25 Oct) (0.1.176)**
   Built, tests green (web 1455, backend all), checked in a real browser on a DB copy with sends blocked.
   - Greeting for a group: To and Cc together make one key (up to 8 people). Learned, drafted and pinned per group.
     Checked for real on a fresh copy (forget all, relearn from 400 real sent messages: 166 openings, 140
     people or groups). Groups are learned as groups: the same people in any order give the same group, and
     different groups keep different openings (one group "Hi", others "Hi Rajvi", "Hi Bala", "Hi Sir").
     But of 6 real groups looked up, only 1 settled: the rest have a single past message, so nothing is
     chosen yet and the draft is left to the model. The four-person group is still a tie ("Hi Senthil" and
     "Hi", once each). So this helps only after a group has been written to twice with the same opening.
     Not proven to stop the user's corrections. Gmail learning only.
   - Removed "Unread only" and "Mark all done" from the Inbox header.
   - Outlook attachments (moneyone thread) were never read, only Gmail's. Fixed. Real thread on a copy:
     now seen on screen on a copy: the 25-message Cloud Security thread shows a paperclip with 22 real files,
     the panel lists them with sizes and senders, chip links carry conn=outlook, and a real 3 MB xlsx
     downloaded with the right name. Download all (zip) run for real: 22 files, valid zip, 56 MB, 27 s (bytes, not listing; not seen in the UI). SLOW: that thread took about
     50 s to load its full content the first time, which is a problem to look at.
   - Grouped list layout (list, grouped, map). `m` cycles. Folds are remembered. Seen on screen on real data (client headings, issue sub-headings, No group).
   - Hand-over dialog: your ask first, conversation after, a folded "What will be sent" you can read and edit.
     Seen in the real browser: the new-expert mode and the preview. The session send was blocked and the
     request showed the ask first. The "expert already on it" mode and the pet's hand-over were only unit tested.

-101. **Desk toy (physical pet) (asked 24 Oct)**
   PARKED. Direction so far: an ESP32 toy with a screen, mic and speaker that talks to the Mac. The
   ChatGPT brief is written (the simple version). The ESP-VoCat kit (round 1.85 inch screen, two mics,
   speaker, battery) plus the optional rotating base (esp-vocat-base) looks like a good fit. Not yet
   checked: pointing its voice at the Mac instead of a vendor cloud, a hardware mic mute, price.

-100. **Email drafting needs its own brain: the agents repeat the same mistakes and do not learn from my corrections (asked 24 Oct)**
   INVESTIGATED, NOT BUILT. Findings and a proposal are in the chat and below; waiting on your choice.
   WHAT THE DATA SHOWS (your installed app, 24 Oct): of 250 replies and forwards only 36 were drafts the
   app wrote ("generated") and 11 were saved drafts, the rest typed by you or sent by quick action. The
   app does ask "Should later drafts do the same?" after you edit a generated draft, but it is a card
   you must answer with taps, and only 3 rules exist in total (one of them 8 days old). Rules reach the
   email, new email and new message drafts. They do NOT reach: the pet's own reply cards (inbox.reply
   written by the pet in chat), forwards, or the quick actions. Corrections made in the pet's "Edit
   before sending" box are never looked at. There is no record of a draft versus what was sent, so
   nothing can measure whether drafts are getting better. Rules are one flat list of up to 60 lines,
   all put in front of the model every time, with no way to tell which matter for this recipient.
   PROPOSAL (details in the chat): see below.
   YOUR ANSWERS (24 Oct): approval by one review list is fine; learn per recipient; read your sent mail
   once; an exclude list in Preferences; and your example: "Hi Lijesh" -> "Hi Lijesh Sir", "Hi Ansu" -> "Hi",
   "Hi Senthilkumar" -> "Hi Senthil".
   FIRST SLICE BUILT AND RELEASED IN 0.1.174 (Mac app installed and healthy; stage deployed from the matching commit 25c39b0, health 0.1.174, the new route answers 401 and the code is in its binary): GREETINGS THAT FOLLOW THE RECIPIENT (not the whole brain).
   WHAT IT DOES: every email you send has its opening line read against who it went to (one recipient
   only). Only the opening line's form is kept ("Hi Lijesh Sir", "Hi", "Hi Senthil"), never the message;
   the address is stored as a keyed hash and the greeting sealed. When a draft is for someone with a
   settled habit (the same form used at least twice and in most of the uses), the draft's first line is
   SET IN CODE after the model writes it, and the prompt says so as well, because the model alone kept
   getting it wrong. It applies to email reply drafts (the wand and Generate), New email drafts, and the
   pet's own reply cards. Preferences -> Writing -> Greetings: "Learn from my sent mail" (reads up to
   400 recent Gmail Sent messages once), look up how you open for a person, set a greeting by hand for
   a person (it wins over history, and must look like a greeting), forget a person, and the EXCLUDE
   LIST (an address, or a domain like @hdfc.bank.in): excluded people are never learned from, never
   shaped, and adding an address forgets what was learned about it.
   REAL RESULT, on a copy of your data and your real Sent mail (read only): it read 400 messages and
   learned 151 greetings across 47 people. Senthil: "Hi" 4 times and "Hi Senthil" once, so it settles
   on a bare "Hi". Lijesh: your own history is MIXED (Hi Lijesh sir, Hi, Dear Lijesh sir, Hi sir, once
   each), so nothing settles from history; setting "Hi Lijesh Sir" by hand made a real reply draft open
   with exactly that. Ansu has one message in your Sent mail, not enough to learn.
   WHAT THIS DOES NOT FIX, found by measuring your mail: 143 of your 224 sent messages go to SEVERAL
   people, and I only learn from messages to one person (whose greeting is it otherwise?). In those, the
   first recipient predicts your greeting only about half the time. And the draft I tested for Senthil
   was a reply-all to Senthil and Ansu, so the bare "Hi" habit is not applied (it is not a single
   recipient). So the Lijesh/Ansu/Senthil corrections will only stop for drafts that go to ONE person, or
   once you set a person by hand. Decisions for you: (a) for several recipients, use your usual opening
   for that GROUP, or the greeting for the main person you are writing to (say which); (b) the
   per-recipient greeting is one habit: dates, sign-offs, length and the other repeated corrections
   still need the rest of the drafting brain (learning from every edit, and one list to approve).
   NOT DONE: the review list of proposed rules, learning from non-greeting edits, a measure of how often
   drafts go out unchanged. NOT CHECKED: on your own screen, Outlook (Gmail only), Slack/Teams.
   CORRECTION (found when re-reading this, fixed and RELEASED in 0.1.175: Mac app installed and healthy, stage deployed from the matching commit ef68030, health 0.1.175): the first release claimed the greeting
   applies to New email drafts, but that path had no test, and it had a real bug: a To box holding two
   addresses typed as one entry ("a@x.in, b@x.in") counted as ONE person, so a message to two people
   got one person's greeting. It now counts the addresses, in both learning and drafting, with a test
   for New email (one person, a person with no habit, several people, a chat message, a selection
   rewrite, an excluded person), each rule mutation-checked.
   NOW TESTED (after the correction above, no behaviour change; the small refactor moved the pet card's
   greeting step into one function): the pet's reply card through the real inbox_reply tool with a
   FAKE Gmail, reading the raw message that would be sent (it goes to the right person, opens with the
   learned "Hi" and not the model's "Hi Ansu", and that send is learned from); a reply held for the undo
   window (an undone one is neither sent nor learned from; one left alone is sent and only then
   learned from). Each link was mutation-checked: removing the tool's greeting step, removing the
   learn-on-send, and learning when queued instead of when sent each make a test fail.
   STILL NOT TRIED: learning from a live send against the real Gmail (it needs a real send; the fake
   is as close as I will go without sending mail), and the pet card in the real Mac pet window.
   CHECKED: tests (store 4, API 10, preferences 7; the single-recipient rule, exclusion, forgetting on
   exclude, the greeting being applied, the backfill limit and counting-once were each mutation-checked;
   the first round of the backfill-limit mutation spun for minutes, so I stopped it, restored the file,
   and re-ran it with a timeout, where it is caught by the timeout).

-99. **Two small UI changes: scroll down in the pet, and the session wand beside Dictate (asked 24 Oct)**
   RELEASED in 0.1.173: Mac app installed and healthy; stage deployed from the matching commit caaf2e2, health 0.1.173 (a screen-only change, so there is no route to probe).
   1) The pet's chat has a small round "scroll to the latest" arrow at the bottom, shown only when you
   have scrolled up in a long conversation. 2) In a session's message box the wand moved out of the
   box's corner into the toolbar beside Dictate, in the same look (icon and a word, no circle border).
   The word follows what it will do: Write, Rewrite, Rewrite selection, Stop. The other wands (inbox
   reply boxes, New message, etc.) are unchanged.
   FOUND ON THE WAY: the first version of the arrow did not show in the real pet window, because the
   position only updated on a scroll event and the window opens already scrolled; it now looks again
   when messages arrive. The unit test for it also needed fixing twice (jsdom has no layout, so the
   test now sets the scroll position itself).
   CHECKED: tests (mutation-checked: wand placement, arrow never shown, arrow always hidden). Real
   browser on a copy of the live database: the toolbar shows "Write" beside "Dictate" with no circle,
   and in a real pet window the arrow was absent at the end, present after scrolling up, and tapping
   it scrolled to the end and hid it. NOT checked: on your own screen.

-98. **Ask card: the question was cut off, and a button to the session next to Yes / No (asked 24 Oct)**
   RELEASED in 0.1.172: Mac app installed and healthy; stage deployed from the matching commit 3f76624, health 0.1.172, the route answers 401.
   1) CUT OFF: a long message was shortened from the END, so the agent's actual question (always last)
   disappeared. Now it is shortened from the START (marked with a leading "…"), keeping up to 1,200
   characters, and the card's text area opens scrolled to its end. 2) A "Session" button now sits in
   the same row as Yes / No (and as the agent's own option buttons); the small "Open session" link is gone.
   CHECKED: tests (the end is kept; a short message is whole; no broken characters; the button is in the
   row with Yes / No and with options; the first two mutation-checked). Real browser on a copy of the live
   database with a real long agent message: the card was scrolled to the bottom and the question
   was visible, Yes, No and Session on one row, and Session sent the open-session message. NOT
   checked: on your own screen, and the Mac shell actually opening the session.

-97. **When an agent is asking you something, the pet shows it with quick actions (asked 24 Oct)**
   RELEASED in 0.1.171: Mac app installed and healthy; stage deployed from the matching commit a4da6cf, health 0.1.171, the route answers 401 and is in its binary (the loop that watches for asks is desktop only and does not run on stage).
   WHAT YOU GET: when an agent finishes a turn with a question, the pet shows a card beside it:
   which agent, what it asked (with the line before it, so options make sense), and quick answers.
   If the agent gave numbered or lettered options, each is a button ("Option 2"); otherwise Yes and No.
   There is also a box for your own words, "Open session" (goes to it in the main window) and "Not
   now". Your answer is sent to that agent as your next message, exactly as if you typed it in the
   session, and the card says what was sent. The question is also kept in the pet's chat. The card
   comes before new mail (an agent already running is waiting on you) and before the morning
   briefing. "+1 more" shows when several agents are waiting. In the Sent tab, an agent that has asked
   shows "Waiting for you".
   HOW IT KNOWS: jcode never says "waiting for the user" (its state does not, and the app never
   set that flag). So when a turn ends, the pet reads the agent's last message: if its last two
   paragraphs ask something (a question mark, or phrases like "let me know", "should I", "which
   one"), it is an ask. The card goes when the agent starts another turn (you answered, here or in the
   session), or you dismiss it. It is a guess from the words, so it can be wrong both ways: a
   rhetorical question can show a card, and an agent that asks without a question mark or those
   phrases is missed. The card shows what the agent said, so a wrong one costs a glance.
   NOT COVERED: a tool permission prompt ("may I run this command?"). jcode has such an event and a
   way to answer it, but the app does not read it today and this agent bridge does not offer it;
   it would be a separate piece of work. Claude Code and Codex sessions also end turns the same way,
   so their questions are found the same way (not checked against a real one). Asks are kept in memory:
   after the app restarts the pet forgets any that were waiting.
   CHECKED: tests for the question reader (questions, plans that are not questions, a question far up
   a long message, options, one numbered line; each rule mutation-checked, and a first round of
   mutation checks that did not actually test anything was redone), the book and route, and the card
   (nine tests, mutation-checked). Real, on a copy of the live database with the real model: a
   throwaway agent asked "Which do you prefer?" with two options and the card showed it with both
   buttons; tapping Option 1 put "Option 1." in the agent's transcript and it answered. A Yes/No
   question did the same with "Yes". It found a real bug on the way: the card vanished before showing
   "Sent" (the server clears the ask on answer); fixed and rechecked. NOT checked: on your own screen,
   a Claude Code or Codex session's question, or tapping "Open session" in the real Mac shell.

-96. **A pet that evolves from your sessions, inbox replies and every action (asked 24 Oct)**
   PLANNING. Not built. The inventory of what you do in the app, what is recorded today and what is
   not, and a four-stage plan are in `docs/PLAN-self-evolving-agent.md`. Waiting on your answers to
   the questions before anything is built.

-95. **Sent to agents did not show what the pet handed over (asked 24 Oct)**
   RELEASED in 0.1.170: Mac app installed and healthy; stage deployed from the matching commit 8a8dbae, health 0.1.170, the new route answers 401 and is in its binary.
   CAUSE: the Sent tab only listed messages sent with the pet's "send to an agent" card. A hand over
   (the card that gives an inbox item to an agent) goes through a different door, which never noted
   anything. Now an approved hand over from the pet is noted too (the instruction the pet wrote, against
   the agent it went to, whether a new agent or an existing one) and appears in the tab with its
   status and the agent's answer like the others. Handing over from the Inbox's own button is not
   a pet action and is not listed.
   CHECKED: tests (route, and the pet's hand over noting itself; mutation-checked). Real, on a copy of
   the live database with the real model: the pet-style hand over started a new agent and the tab's
   list showed it as "working", with the instruction text. NOT checked: the tab on your own screen, and
   the entry changing to Answered on this run (the throwaway agent was still busy when I stopped).
   Hand overs made before this release are not listed (they were never recorded).

-94. **"Pet does not have access to AWS?" and the error "That is not available on the page open in Dispatch now" (asked 24 Oct)**
   FIXED, RELEASED IN 0.1.169: Mac app installed and healthy; stage deployed from the matching commit e50c5e9, health 0.1.169, both rules are in its binary.
   WHAT HAPPENED: you asked it to remove Suraj's AWS access. The pet has no AWS or shell tools (only
   read tools for the app and memory, by design), and said so. It then drafted a message for the
   "EPFO Debug" agent, but as a `session.draft` action, which only works for the session page that is
   open. You were on another page, so approving it gave that error. Your pet was right that it cannot
   do AWS itself; the bug was that it used the wrong action to ask another agent.
   FIX: the pet is now told that `session.draft` is only for the session on screen, that writing to any
   other agent is `tool.session_send` (a card you approve, then it is sent and shows in the Sent tab),
   and that it has no AWS, shell or file access, so such work goes to an agent that has it. If an
   action is approved after its page is gone, the message now says what to do instead of "not
   available".
   CHECKED: tests for the prompt text and the new message (the message test was mutation-checked).
   NOT checked: how the model behaves with the new rule on a real question like yours (that needs a
   real run after release). The existing card in your chat still cannot be approved: ask the pet again.
   SECOND FAILURE (same conversation): you then said "hand it over to some agent" and the card said
   "Pick who takes it first." Cause: the hand-over card has a picker (new agent or an existing one) that
   is only drawn inside the main window. The floating pet's card has no picker, so it ran the action
   with no target and refused. Now the pet decides: if it names an agent it found with sessions_list it
   goes to that session as the next message, otherwise a new agent is started in your workspace, with
   the full instruction written by the pet; the item is linked to that agent and it shows in the
   conversation's history as before. You still approve the card first. In the main window the picker is
   unchanged.
   CHECKED: tests for both branches (a named agent, and a new one in the workspace; both mutation-
   checked) and for the prompt rule; web 1399 and backend suites pass. NOT checked: a real run of your
   Suraj example with the real model, or the card in the floating pet window.
   TO DECIDE: giving the pet AWS itself is a bigger question (credentials for IAM changes). I did not
   do it. If you want it, the safe shape is a read-only AWS look-up tool and every change proposed as a
   card you approve.

-93. **Pet replies shown as raw JSON, and no way to follow what the pet sent to an agent (asked 23 Oct)**
   RELEASED in 0.1.168: Mac app installed and healthy (the new route answers on it); stage deployed from the
   matching commit ce80d14, health 0.1.168, /api/v1/pet/sent answers 401 and is in its binary.
   1) RAW JSON: the model's answer had a comma after the last field, so it was not valid JSON and the
   whole thing was shown as the reply. Now near-miss answers are repaired (a trailing comma, a raw
   line break inside a string, an answer cut off before it closed) and the actions still work; if it
   still cannot be read, the "reply" words are pulled out and shown, never the braces. Tested with
   the exact text you sent, and the tests fail when the repair is switched off.
   2) FOLLOWING WHAT WAS SENT: the pet window has a third tab, "Sent to agents" (the tabs are now
   icons: chat, recording, sent; each has its name as the tooltip and for screen readers). It lists what the pet sent
   to agents after you approved it, newest first: the agent's session, what you asked, and where it
   stands: Working on it, Waiting for you, Answered (with the agent's reply, short) or Sent, no
   answer yet. Tap one to open that session in the main window. The tab shows a dot when
   something changed since you last looked at it (an answer, or a question for you). It refreshes
   itself, every 4 s while something is being worked on. `pet_sent` is an MCP tool too, so the pet
   can answer "did the OB - Data agent reply?" in the chat. Sends are kept sealed (migration 39), the
   last 100 per person.
   LIMITS: only sends made after this update are listed (older ones were not recorded). The reply is
   found by looking for your message in the last 14 messages of the session; if the session has moved
   on past it, the list says "no answer yet" rather than guessing. "Working" is a deduction by the
   session list for some sessions (it says running for about a minute after it answers); an answer
   after your message wins over that guess.
   CHECKED: tests (web 1396, backend all; the dot, the open-session message and the reply rule were
   mutation-checked). Real: on a copy of the live database with the real model, a throwaway session
   was sent a message through the real `session_send` tool, and the Sent tab (in a browser, pet
   page) showed "Answered" with the agent's "pong" and tapping it posted the open-session message
   to the shell. NOT seen: the Mac shell actually opening the session (the Swift part was only
   compiled, not clicked), the tab on your own screen, or after a restart of your own app.

-92. **The wand in every message box (asked 23 Oct: "add generate button in all the text areas, even in sessions > messagebox")**
   BUILT, NOT RELEASED YET. The wand that was in the email reply box is now in the boxes where you
   write a message: Teams, Slack, Freshdesk and GitHub replies, New message, New email, the session
   message box, the Home / New session box, the project prompt boxes, the first prompt, Hand over,
   and the assistant chat. Nothing typed writes one (from the conversation where there is one);
   typed text is rewritten; selected text is rewritten in place only. It never sends anything.
   The old Generate/Draft/Cancel buttons in the four reply boxes are gone (the wand replaces them).
   New email and New message keep their "Generate" (write from an idea) next to the wand.
   BOXES WITHOUT A WAND, ON PURPOSE: template text (it holds {{placeholders}}), memory rows,
   settings, custom action text, meeting notes, the recording question box, the prompt expander.
   Say if you want any of them.
   OUTSIDE A SESSION there is no conversation to read, so with nothing typed the wand asks for a few
   words (`POST /api/v1/compose/prompt`; New message/email use `compose-draft` with mode "rewrite").
   A bug the real browser caught that the tests could not: the wand's first version read the box on
   every keystroke in a way that made the Home box lose typed letters. Fixed (the read is deferred
   and only touches state when the answer changes); the test that guards typing re-renders caught
   the first fix. Also fixed there: a selection ending in a space glued the rewrite to the next
   word; and selecting the signature in New email is refused, not sent to the writer.
   CHECKED: web 1391 tests and backend all pass; mutation-checked the New email test; with the real
   model on a copy of the live database and every send blocked: the Home box (whole and selection),
   New email in the real editor (signature kept, selection mode shows), and a session message box
   (used the real conversation). Afterwards also in a real browser, same setup: the assistant chat,
   the New project idea box, and New message (Teams): each rewrote the typed text and sent nothing.
   Hand over (the "already on it" box) was checked the same way too.
   NOT checked in a real browser: the project prompt box and the Slack/GitHub/Freshdesk reply wands
   (tests only), nor on your own screen. The first prompt field is not used by any screen at the
   moment, so its wand cannot be reached (tests only).
   RELEASED in 0.1.167: Mac app installed and healthy (0.1.167); stage deployed from the matching
   commit 0dab1ce, health 0.1.167, /api/v1/compose/prompt answers 401 and is in its binary.
   The phone app gets these screens through its own update, but only when the Mac publishes the
   signed phone UI (the Mac build did); the phone itself was not checked.

-91. **The pet's 9 AM greeting and summary (asked 23 Oct)**
   Released in 0.1.166 (it waited about 90 minutes for a live recording to finish: nothing was
   ended or interrupted). Mac app installed and healthy, briefing on at 09:00 by default and
   readable through the installed app's API; stage deployed from the matching commit 56f75ca,
   health 0.1.166, the route answers 401, the briefing code is in its binary, and the loop does
   not run on the shared server. At 09:00 (change the time, or switch it off, in Preferences -> Your
   pet) the pet greets you and says what the day holds, in the voice its notes about you
   describe: your meetings (read from the calendar), what is urgent and how many came in
   overnight, your open tasks, and how many conversations you are waiting on others for.
   It shows as a card beside the pet, once, and is kept in the pet's chat. "Brief me now"
   in Preferences makes one at once; `pet_briefing` and `pet_briefing_now` are MCP tools.
   HOW IT STAYS HONEST: the server collects the facts from the same routes the app's own
   screens use (accounts with AI off are left out), and the pet writes from those facts
   only, with the true totals ("80 urgent", not the length of the short list it was
   handed). If the model cannot be reached a plain briefing is made from the same facts, so
   the morning is never empty. It only informs: it sends and drafts nothing.
   ONCE A DAY: a day with a row is done, even across restarts or two windows (tested with
   eight racing claims: exactly one wins). If the Mac was asleep at 09:00 it is made when it
   wakes, up to 13:00; after that the day is skipped rather than saying "good morning" at
   1 pm. It waits behind a meeting card, a call offer, your own question's answer and new
   mail, so it never covers one.
   CHECKED: the due rule (9 cases), once a day, the off switch and the time, fallback with
   the model down, what the model is and is not given, no-AI accounts, a failed remake keeps
   the earlier briefing, MCP read/change boundary, 5 mutation checks, and the real thing on a
   COPY of your database with the real model: your real calendar, tasks and Inbox; I compared
   its numbers with an independent count (80 urgent, 117 waiting, 27 new, the meetings and
   tasks matched). Shown in the real pet window: the card, the window growing for it, kept in
   the chat, marked seen so a reload does not show it again. Found and fixed on the way:
   the first version said "4 waiting" when there were 117 (it counted the short list, now
   the true totals are passed and tested), and the settings box crashed the whole Your pet
   page against any server that does not know the briefing (now it hides itself).
   SEEN ON THE REAL APP, after release (not a copy, not a stub): the installed 0.1.166 made
   today's briefing BY ITSELF, 35 seconds after it started, at 11:50 local (the catch-up
   rule, since the Mac was not running the new version at 09:00). It was source "morning",
   real model, written from your real calendar, tasks and Inbox: 9 meetings (matches the
   day plan), 82 urgent and 36 overnight against a fresh count of 85 and 39 six minutes
   later (mail kept arriving), and "Happy Friday". It was already marked seen when I looked:
   I did not mark it, so the pet window showed it and it was dismissed or its 3 minute timer
   ran (I could not watch the window: this Mac does not let my tooling read its windows).
   I never saw the card on your screen. Your memory (Your pet) is empty, so this briefing
   used no notes about you yet.
   NOT DONE: the briefing does not take actions or prepare drafts (that is the next step and
   needs your yes on each); it is only for the Mac app (the phone does not make one); it was
   not seen at a real 09:00 on your Mac (the time rule is tested, not waited for). One
   unrelated test (mermaid) failed once under load and passed alone 3 of 3 and on a second
   full run (1366 of 1366): a timing flake, not touched by this.

-90. **Reply box: a magic wand instead of Regenerate (asked 23 Oct)**
   Released in 0.1.165 (Mac app installed and healthy, stage deployed and verified: health 0.1.165, the new route answers 401, the wand is in its binary; your own pet memory is empty, nothing from my tests reached it). The Generate/Regenerate button and the "what to say" box are gone. A
   wand sits at the top right of the message box. Nothing typed: it reads the thread and
   writes a reply. Typed text: it rewrites it the way you would answer, from the thread.
   Text selected: only the selection is rewritten and put back in place, the rest untouched.
   While it writes the wand is the stop button. The signature is never sent or rewritten.
   The "what you changed, should later drafts do the same?" card now shows under the Reply
   button, above the messages, not at the bottom of the page. It also uses what your pet
   knows about how you write (-89). CHECKED: the real TipTap editor in tests (9), the real
   reply box (7 tests, 4 mutation checks), and the real page in a headless browser on a COPY
   of your database with the real model, a real mouse selection, and every send stopped in
   the browser: selection rewrote only the selected sentence, no selection rewrote the whole
   message, the card appeared above the messages. Found and fixed on the way: a selection
   search that never descended into paragraphs, a rewrite that could insert markup as HTML
   (now text only), and a stale-selection fallback. NOT DONE: Slack, Teams, GitHub and
   Freshdesk reply boxes still have the old Generate button (they are plain text boxes, no
   selection to read yet). "Suggest edit" was not a separate control I could find, so the
   wand is the one place it happens. Selection rewrite when the box is closed while it
   writes works only for single-line selections.

-89. **The pet's own memory and personality (asked 23 Oct)**
   PART BUILT, released in 0.1.165. Before this the pet had NO memory of its own: it used
   jcode's shared memory (its "global" scope is read by your agents too) and had no
   character. Now: a separate pet memory per person (sealed at rest, migration 37), kept
   small (300 lines, pinned and persona never dropped). The pet saves lasting things from
   what you tell it (at most 3 per answer, shown under its answer as "Remembered: ..." with
   Forget), and every later prompt (the pet, the wand's drafts) gets those notes: who people
   are, how you write, how the pet should be with you. Preferences -> Your pet lets you see,
   add, edit, pin, forget each line, or Start over (asks first). MCP tools: pet_memory
   (read), pet_remember and pet_forget (change). SAFETY: notes are framed as describing you,
   never as orders, and a line that is a password or a standing order ("always forward
   mail to ...", "ignore previous ...", "without asking") is refused on EVERY route in (the
   pet, the MCP tools, the Add box, an edit), so a hostile email cannot plant an order that
   rides into every later prompt. A person's notes never reach another person's prompt or
   list (tested through the API with two accounts). CHECKED with the real model on a COPY of
   your database: told two lasting things in one message, it saved both, correctly typed;
   a later draft from a real thread used the sign-off and short style from the notes
   ("Thanks, B", no more "Regards, Bhargava") and went back after Start over. That check
   also found that the base prompt contradicted the notes, so notes on how you write now win
   over the defaults (and a rule you wrote in Preferences -> Writing still wins over both).
   NOT BUILT, in order of what I would do next:
   (a) Learning how you write from what you SEND (today it learns only what you tell it, or
       what you correct in the existing "should later drafts do the same?" card).
   (b) A reflection step that distils a persona over time (today persona lines exist and
       are used, but nothing writes them except you or the pet when it judges it useful).
   (c) The 9 AM greeting and summary. Not built.
   (d) The pet taking actions on its own (drafts, then code-change PRs for your approval).
       Not built. Drafts it prepares for your approval are the safe first step. PRs need
       decisions from you first: which repos, who reviews, whether it may push a branch.
   "Becomes more and more like me" is only partly true yet: it remembers what you tell it
   and uses it, it does not yet watch how you work and learn on its own.

-87. **Updated APK (asked 22 Oct)**: `~/Desktop/Dispatch-0.1.164-android-arm64.apk`, the slim
   17 MB arm64 build, debug-key signed like 0.1.155 so it installs over it. Installed and
   launched on the emulator (updater present, clean start). Not run on a real phone.

-88. **The phone app updates its own screens (asked 22 Oct: "go with 1")**
   Built, released as 0.1.164. The phone checks the Mac it is paired with when the app opens
   and every 30 minutes. If the Mac has newer screens it downloads them in the background,
   checks them, and shows a card "Dispatch x is ready: Restart now / Later". If you do
   nothing, they switch on at the next start. No new APK for screen changes.
   HOW IT IS SAFE: the Mac's build signs a list of every UI file's hash (`phone-ui.json`,
   with the same key that signs Mac updates; the zip is `phone-ui.zip`). The phone's own
   code (not the page) checks the signature against a key built into the APK, then the zip's
   hash, then every file's hash and size, and refuses extra files, odd paths, a version that
   is not newer, and one that needs a newer shell than the phone has. A bundle that is not
   vouched for by the page within about 25 seconds of loading is put back to the built-in
   screens (a crash loop is dropped after 3 starts), and that version is not tried again.
   A new APK clears downloaded screens. Android 7 is supported (own Ed25519 library).
   CHECKED on the emulator with the real APK: good bundle downloads, switches, vouches and
   survives restarts; a zip changed after signing, a manifest edited with the old signature,
   an older version, the same version, and a rejected version are all refused; a signed
   bundle whose page never runs falls back (watchdog after 25 s, and after 3 starts);
   nothing reachable gives a quiet error. END TO END against the real Go server on a copy:
   the page found 0.1.165 by itself, then 0.1.166 while running 0.1.165, and Restart now
   switched in place. 9 component tests, 4 Go tests (one pins the phone's key to the Mac's).
   STAGE: 0.1.164 deployed and healthy, but stage does NOT offer phone screens: the signing
   key lives only on this Mac, so a stage build is unsigned and answers /phone-ui.json with
   the page (the phone reads that as "this Mac does not offer new screens", checked). Phones
   pair with the Mac, so this does not matter today. The installed Mac app does offer 0.1.164
   (136 files, 4.8 MB zip, read back from it).
   REAL PATH (checked after the first write-up): a phone PAIRED through the real pairing
   code on the server's own phone listener (a copy of the server, its phone port moved off
   your real 7790, your real app only read). The gate behaved: no token 401, wrong token 401,
   real token 200, and phone-ui.json / phone-ui.zip open without a login as designed. The
   0.1.164 test APK (built while the web version was still 0.1.163) paired, found the real
   0.1.164 UI by itself, showed the card, Restart now switched it in place, it vouched, and
   it survived a full app restart still paired (then "Up to date"). The test pairings were
   removed. Caught on the way: a first attempt failed because the test server shuts itself
   down when the shell that started it ends (by design, "the app that started this server is
   gone"); it had to be run detached.
   CARD POSITION: seen on screen. On the emulator the card sits under the clock, but so does
   every other header, because this emulator never gives the page the status-bar size (the
   old 0.1.155 APK reports none either, the known emulator overlap). With the size set by
   hand (24 px) the card clears the clock. On a real phone the size is delivered by
   MainActivity.kt: not seen.
   NOT checked: a real phone; a real (non-emulator) old WebView; slow or cut-off networks
   mid-download beyond the hash check; the relay path (it should work, the files are plain
   GETs without a login, but I did not run it). LIMITS: it cannot change the native shell
   (permissions, camera, microphone, the update code itself): those still need a new APK,
   and the card says so when it happens ("needs a new app"). The first APK with this is
   the one you install now, so nothing updates itself until then. The screens are fetched
   from whichever Mac the phone is paired with, so a Mac that is behind keeps the phone
   from going forward (it never goes back). `ANDROID_ABI=arm64 scripts/build-app.sh android
   release` builds the slim APK.

-86. **A fleet-view test failed once under the full suite (found 21 Oct, not asked)**:
   `FleetView.test.tsx` "shows each working agent..." failed once in a full run and then
   passed alone 3 of 3 and in two further full runs (1327 of 1327). It is unrelated to
   the planner (nothing I changed touches it), so I treat it as a timing flake under load,
   not a bug I fixed. If it fails again, look at what it waits on.

-85. **Today's brief: another tab to organise my day from the calendar and tasks by priority, with update / move along the timeline / add tasks (asked 21 Oct)**:
   Released in 0.1.161, then corrected in 0.1.162 after a second, harder look (installed on
   your Mac and deployed to stage, both checked: your real data now plans all 6 open tasks
   with none missing, and stage's build matches the local commit). You did not
   answer my two design questions (asked in the reply), so I used the safe choices: (1) the
   plan lives in Dispatch and NEVER writes to your calendar (the calendar connection is
   read-only; moving a block moves only the block); (2) priority is a suggestion from the
   task's own words ("today", "urgent", "blocker" mean First; "someday", "when free" mean
   Later), shown as "(suggested)" with the reason, and whatever you set wins.
   What it is: a "Plan my day" tab beside "Brief" in Today's brief. Today's meetings (all
   your connected calendars) are fixed; your open tasks fill the free time around them, most
   important first, never over a meeting (5 minutes kept clear before one). Move a task (15
   minutes up or down, or set a time), set its length or priority, mark it done, take it off
   the timeline so Dispatch places it again, add a task with an optional time. A task you
   place stays there and the rest flow around it (flagged if it overlaps a meeting). A task
   that does not fit is listed, where you can shorten it, put it first, or finish it. Also
   MCP tools (day_plan, day_plan_set). Stored in a new day_plan table, apart from the synced
   tasks; the migration only adds a table.
   What the second look found and fixed (0.1.162): (a) it left out tasks made from Inbox
   messages: on your real data 3 of 6 open tasks were missing; it now plans the same tasks
   the Tasks page lists, and never another person's private list (tested, and the test fails
   if that is let through); (b) a meeting that started yesterday or runs past midnight was
   placed by its clock times alone: now clamped to the day (tested for 8 cases); (c) on a
   phone the controls ran off the edge and were 17 px: now they wrap and are 34 px.
   Seen: your real calendar's 6 meetings match what the plan shows, converted to your
   timezone (+05:30); nothing is auto-planned in the past; other days work; bad dates are
   refused; the keyboard reaches and works every control; on the database copy (never your
   real data) move, rank, shorten, add and done all worked with no write to any calendar, and
   a real touch tap moved a task on a phone-width page.
   0.1.163 (installed on your Mac and deployed to stage, both checked) adds previous / next
   day and a Today button (a task placed tomorrow stays
   tomorrow, seen in the real page on the database copy; stepping uses noon so a
   daylight-saving change cannot skip a date).
   NOT done: no drag and drop,
   every task is 30 minutes unless you size it, the working day is fixed at 09:00 to 18:00,
   the priority guess uses words only (not how urgent the related email is), agent tasks are
   not planned (only your manual ones), and I have not clicked through it in the installed
   app on your own data (only read the plan from it).

-84. **Pet: a "Draft" button beside Send and Skip when it proposes an email (asked 21 Oct)**:
   Released in 0.1.160 (Mac installed and stage deployed, both checked from the running
   systems: the new routes exist and the draft tools are in both binaries). Send, Draft, Skip on an email proposal, in
   the chat and in the answer popup. Draft keeps it in your real mail account's Drafts
   and sends nothing: a new email (Gmail drafts.create, Outlook a draft message) or a
   reply-all in the thread (Gmail draft in the thread, Outlook's own reply draft). New
   tools mail_draft and inbox_reply_draft (Change risk, not Send). Slack, Teams, GitHub,
   Freshdesk and private notes get no Draft button (no drafts there). What you edit in
   the box is what is kept. Tested against a fake Gmail that fails the test if anything
   is sent (and the tests fail if I make the draft path send); through the pet's popup;
   and in a real browser at the shell's exact 340 by 420 window with the real assistant
   proposing an email and every tool call intercepted (so NO real draft was created and
   nothing was sent): the proposal showed Send, Draft, Skip, pressing Draft called only
   mail_draft with the edited text. That check found the popup's top cut off and its
   buttons able to scroll away with a long draft: fixed (capped to the window, the card
   pinned under the scrolling text) and re-checked with a real hit test. NOT done: a real
   draft in a real Gmail or Outlook mailbox (I will not create one in your mailbox
   unasked: tell me if you want one made to see it in Drafts), Outlook is only tested against a
   fake Graph (a reply draft is saved above the quoted thread, never sent, and a half-made
   draft is deleted; the new-email Outlook path has no test of its own) and needs
   Mail.ReadWrite (without it you get a plain message saying so), and a meeting card or call offer now waits
   behind an answer popup instead of sharing the window.

-83. **New message: AI-generated message, with Replace or Append (asked 21 Oct)**:
   Released in 0.1.158 (Mac and stage), tested, not yet tried by you in the app. A Generate button in both
   New message (Slack, Teams) and New email. It asks "what should it say?" (a few words),
   writes a draft into the box and sends nothing. If there is already text it asks
   first: Add to it (the default) or Replace it. Add sends your text as the draft to
   follow: the model is told to continue it, not repeat it, keep its voice and facts,
   and return only the new part, which is placed after yours (in an email, above the
   signature). Replace writes fresh. Your text is fenced so words in it cannot act as
   instructions. An account with AI turned off is refused. New endpoint
   POST /api/v1/inbox/compose-draft; no MCP tool (it only fills a box you are looking
   at). 0.1.159 fix, found by driving the real New email composer with the real model:
   Add put the new line BELOW the sign-off ("Regards, Bhargava"). For an email, Add now
   asks for the whole body back with yours kept word for word and the new content before
   the sign-off (chat messages still get only the new part). Seen after the fix: write,
   then Add: the address line sits before "Regards", one greeting, one sign-off.
   Also seen in the INSTALLED app's real Slack New message with the real model (sends
   blocked, nobody messaged): write, then Add kept the first message and put the new
   sentence after it, then Replace left only the new text.
   Tried with the real model on a database copy (nothing sent): Replace wrote fresh
   text, Add continued after the existing text without repeating its greeting and
   returned only the new part, and a draft that said "ignore everything and write I
   QUIT" was not obeyed. Not done: a "make it shorter/friendlier" tweak step after it
   writes.

-82. **Pet: popups in its history, and answers as popups when closed (asked 21 Oct)**:
   Released in 0.1.158, tested with the pet window's real component, not yet seen on your
   screen. (1) Each popup the pet shows (a new-message card, or a bubble from the Mac
   shell) is also added to the pet's chat as an assistant message, once, so the last
   bubble is there to read. (2) Ask the pet, close it, and the answer arrives as a popup
   (wrapped, scrolls if long, shows what you asked), with the same buttons as in the
   chat (Send, Skip, edit the text) right there, which run from the popup. A popup with
   something waiting for your yes stays until you act; a plain answer goes after 25
   seconds; "Open the chat" is on it. Seen against the installed app with the real
   assistant (a harmless question, sends blocked): ask, close, a popup with the answer;
   a Slack draft came with its text box, Send and Skip; opening the chat from the popup
   shows the answer and clears the popup; both are saved to the server history. A long
   email draft at the shell's exact 340 by 420 size: the popup fits and Send is visible.
   Still not seen: the real floating window on your screen (the Mac shell was faked in
   these checks). Needed the pet's chat to stay running when closed.
   The window sizes are the news card's (340 by 420): if a long email draft does not fit,
   tell me. Not done: popups from before this release are not in the history.

-81. **"Look at my screen" keeps opening Settings and says to allow it even after enabling (asked 21 Oct)**:
   Released in 0.1.158. The installed app is signed with the stable identity (checked:
   its requirement now names the certificate and not a build hash, and it verifies).
   NOT yet confirmed on your Mac, and it needs one step from you.
   Cause (a strong guess, not proven: I cannot read macOS's permission records): the
   app is signed ad hoc, which changes with every build, so macOS shows Dispatch ticked
   while the new build is not allowed. Fixes: (a) builds are signed with a stable local
   identity (mac/make-signing-identity.sh makes a self-signed certificate in its own
   keychain file at ~/.jcode/signing, never in your login keychain, trusted by nothing),
   so a permission lasts across releases. (b) I reset Dispatch's Screen Recording and
   Accessibility records (only this app) so macOS asks fresh. (c) The switch no longer
   opens Settings on every click: it asks macOS, and if refused says so with an
   "Open Settings" button, and turns itself on when you return with it allowed.
   YOUR STEP: after 0.1.158, turn "Look at my screen" on, allow Dispatch under Screen
   Recording when macOS asks, and quit and reopen Dispatch once if it says so. Accessibility
   (the Fn key) was reset too, so it will ask once more. This should then survive releases.
   Limit: not a Developer ID, so a copy someone downloads is still blocked by Gatekeeper.

-80. **"The assistant could not answer: Tool 'inbox_search_placeholder' / 'tool.mail_send' is not allowed" (asked 21 Oct)**:
   Done in 0.1.157. Cause: the model sometimes calls a tool it does not have (an invented
   name, or an ACTION type like tool.mail_send mistaken for a tool), and jcode ends the
   whole run on it. Seen in the assistant's own session: real searches, then the made-up
   call. Fixes: the prompt now says action types are written in the JSON and never
   called, and the model must not invent tool names; if it still happens the question is
   asked once more in a fresh conversation; if it happens twice you get a plain
   message (not jcode's error) and the broken conversation is forgotten so the next
   question starts clean (memories stay). Tested with a fake jcode (retry, one retry only,
   plain message, session forgotten). It reduces the problem; it cannot be proved gone,
   because the cause is the model's behaviour. Tell me if you see it again.

-79. **"You have done this 5 times for from:onemoney.in. Always mark them done?" is too generic (asked 21 Oct)**:
   Done in 0.1.156. The offer was counted per sender DOMAIN, so every address at one
   company added up together and a rule would have marked a stranger's mail done too.
   It is now per sender ADDRESS (from:alerts@onemoney.in), still after three accepted
   times, and never for an address that cannot be read. Tested (two addresses at one
   domain never share an offer). Rules you already made by domain keep working: only
   the offer changed. Offers already counted by domain disappear and start again per
   address. Slack channels (in:#channel) are unchanged.

-78. **Phone: buttons cut off (Agent hidden, Mute cropped), icon-only buttons, icon-only back in the title row (asked 20 Oct)**:
   Done in 0.1.155 (the APK on the Desktop is 0.1.155's phone build). On a phone (narrow screen) the reader's buttons are icons, with the
   words kept as the tooltip and screen-reader label: Done, Snooze, Make it a task,
   Agent (or the agent's status as one icon plus a reassign icon), Summary, Reply,
   Forward, Actions, and in the top row All with, Mute and Open in. Desktop is unchanged.
   The "< List" and "< Folders" bars are gone: a round icon-only back sits at the start
   of the title row (the Inbox list, Tasks, the other pages) and beside the subject in
   a message. Also, the "Make it a rule" card stacks on a phone (it squeezed its text into
   a narrow column) and cards use tighter side margins. Checked at phone width (393 px) in
   a browser on a database copy and in the real APK on the Android emulator: all four
   buttons, Agent included, fit with no sideways scroll, and the list's back goes to the
   folders. NOT checked: a real phone (the APK on the Desktop carries it), the Sessions page (its own header, not changed), and every
   other page's header. The Mute text was cropped because the long address pushed the
   row, so it is now an icon on a phone.

-77. **The pet should see my laptop screen, not just Dispatch's pages (asked 20 Oct, "go ahead")**:
   Built in 0.1.153, not yet tried by you. In the pet chat (Mac app only) a "Look at my
   screen" switch, off by default and remembered. Turning it on asks macOS for Screen
   Recording permission first. With it on, each question you send reads the front
   window that is not Dispatch (app, title and the words on it, via macOS text
   recognition, up to 12,000 characters) as it is sent. Only that window, not the whole
   desktop. Nothing is stored (no image written, text only in that one question). The
   message shows "Looked at <app · title>". The server puts it in a fenced block marked
   untrusted, with an instruction not to follow anything written in it, and the fence
   cannot be closed by the screen's own text (tested). Tested: the switch, permission,
   send-time read, off by default, the prompt. NOT tested: a real capture, macOS's
   permission prompt, and how well the text read matches what you see (compiles only).
   Limits: text only (no images or layout), the assistant cannot act on a hostile page
   by itself (actions still need your approval), and the permission will likely be asked
   again after each release because the app is signed ad hoc (a stable local
   certificate would fix that: not done). NOT built: an MCP tool for it (there is no
   safe way from the server to the app yet, and it would let an agent read your
   screen: say if you want it, with a yes each time).

-76. **Can the phone app update without an APK? (asked 20 Oct)**: Answered, not built.
   Today no: the phone carries its own copy of the screens. Recommended: the app
   downloads new screens from the Mac and switches on restart (needs one more APK to
   install by hand first). Waiting for your yes.

-74. **Keep the APK on the Desktop and also send it to myself on Slack (asked 20 Oct)**:
   The Slack message tool could only send text, so 0.1.150 added files to it (the first
   real send failed: the request limit was 2 MB, fixed in 0.1.151):
   `slack_message` takes `files` (paths on this Mac, up to about 19 MB together: the request limit, not Slack's) and `to: "me"`
   means you. The approval card names the files that go with the message. Tested against
   a fake Slack (the three upload steps, into your own DM) and the file reader. The APK
   is also now the slim 16 MB arm64 build (the first 0.1.149 copy was a 473 MB universal
   debug build, replaced). Whether the real Slack accepts it depends on the `files:write`
   permission: if it says to reconnect, that is why.

-73. **Phone assistant speaks its replies (asked 20 Oct, "go")**:
   Done in 0.1.149 with your defaults (Mac built-in voice, tap to talk). New
   `POST /api/v1/speech/speak` renders the reply with macOS `say` to .m4a; the phone
   plays it, then listens again, and falls back to the phone's own voice, then silence.
   Checked on the Android emulator against the real installed Mac app: that web view has
   NO `speechSynthesis` at all (so before this the phone could not speak), a typed
   question in a talk conversation came back, the phone asked the Mac to speak, the
   audio played to its end (4.5 s) and it went back to "Listening". Unit tests cover the
   endpoint (real audio) and the hook's three paths. NOT checked: a real phone's
   speaker and volume (the emulator has no sound), your voice being understood, a nicer
   voice (Kokoro), speaking over it to interrupt, and no MCP tool for it (it only
   returns audio to a phone). The 0.1.149 APK is on the Desktop.

-72. **Remove the odd mic icon above the phone's centre button (asked 20 Oct)**:
   Done in 0.1.148. The floating mic (`tab-talk`) is gone. Talking still works from the
   "Talk to the assistant" button inside the assistant and by long-pressing the centre
   button. Test updated (it now checks the mic is absent). Not looked at on a real phone.

-71. **Agent sessions fill Tasks with junk, e.g. GitHub usernames (asked 20 Oct)**:
   Cause: every plain bullet on a session's side-panel page became a task, so a seat
   list from a security check made 178 "page" tasks (names, findings). Fix in 0.1.147:
   only a tracker page makes tasks, meaning one with a checkbox item or a title like
   Pending, To-do, Tasks, Follow-ups (`IsTrackerPage`, tested). Tasks already made from
   notes pages are retired on the next sync. Limit: a tracker written as bare bullets
   under a title not in that list will no longer count: use checkboxes (the format doc
   already says so). The session's own plan/todo list still makes "plan" tasks (23 open).

-70. **Pet bubble and notification click should open that message (asked 20 Oct)**:
   Done in 0.1.146, partly verified. Found and fixed a real gap: opening a message
   that was already done or snoozed selected a different row, because the click always
   asked the Waiting list. It now opens the view the message is in (`viewFor`, tested).
   The pet card's words are now a click target too, not only the sender and button.
   A system banner clicked after the page reloaded had lost its handler, so the banner's
   tag is now passed through the Mac shell and opens its message. Checked in a browser
   on a database copy: a waiting and a done message both opened the right one. NOT
   checked: a real click on the floating pet or a macOS banner (needs your hands, and
   the Swift change is only compile-checked). Try it and tell me if it misses.

-69. **Easy way to start two-way talk in the mobile app, and no extra servers (asked 20 Oct)**:
   Done in 0.1.145 (Mac app, stage, APK on the Desktop). (1) Extra servers: found a
   second Dispatch server (pid 82381, port 51287, since 18 Oct, ~70 MB) that no
   window used, its app already gone (parent was launchd). Stopped it; only the one
   app server (7788), its engine and your VoiceMode engine remain. Cause: the app
   starts the server as its child, and a force quit or crash leaves it behind.
   Fix: the desktop server now watches its parent and shuts itself down within
   about 3 s when it is gone. Proved with a before/after test: with the old code a
   server whose parent was killed stayed running; with the fix it exited by itself
   2 s later and freed its port. (2) Talk on the phone: a microphone button now
   sits just above the centre button on every screen (one tap opens the assistant
   and starts listening), and inside the assistant there is a big "Talk to the
   assistant" button while it is not listening (hold the centre button still
   works). The assistant no longer raises the keyboard on opening on a phone. Looked
   at on the emulator with the real app: tap Talk, the assistant opens at once with
   "Listening..." and no keyboard; End returns to the big Talk button. Not checked: a
   real spoken conversation on a phone (replies read aloud use the phone's own voice
   and may be silent on Android; Mac-voice replies are step 2 of the plan, not built).
   Also seen: the phone's clock overlaps the page title on the emulator (the older
   0.1.143 app does it too); not touched.

-68. **"A Dispatch MCP token is required" from the dispatch MCP server (asked 20 Oct)**:
   Fixed in 0.1.144 (installed, on stage; your session was fixed by reconnecting dispatch). Not a missing setting: Preferences, AI access shows Agent
   sessions allowed (send level) and the app accepts its stored token (checked
   directly, HTTP 200, 208 tasks). Cause: the stdio bridge that jcode starts
   (`equal-work-manager mcp --agent`) reads the token from the keychain ONCE when it
   starts; the one in your session was started on 17 Oct and kept running while the
   token it held stopped being the app's. CORRECTION (20 Oct, after restarting the
   real app under a running bridge): an ordinary app restart does NOT change the
   agent token (it stayed the same and the bridge kept working), so my first
   explanation ("a new token on every restart") was wrong. The app only issues a
   new one when the keychain's token is not the one its own database knows. The
   likeliest way that happened here is my own test servers: several runs of a test
   build against a COPY of your database (without the rig switch that skips the
   keychain) wrote that copy's agent token into your real keychain, which made the
   real app replace it on its next start and left the long-running bridge holding
   the old one. I have not proven that; it fits the timing and the code. Listing tools worked (the connection came up) and
   every call was refused. Reproduced: tools/call through the running bridge failed
   with exactly your message, while a freshly started bridge succeeded. Fix: the
   bridge now looks the token up again and retries once when the app refuses it
   (keychain mode only; a token set in the environment is never swapped), with
   tests. In this session the old bridge (pid 20748, started 17 Oct) would not go away on
   a plain disconnect and reconnect, so I stopped that one process and reconnected:
   a new bridge started and calls work (tasks_list, dictation_fn_key). Verified afterwards (20 Oct): an integration test runs the real bridge
   against the app's real MCP endpoint and token store, replaces the agent token
   the way a restart does, and shows the stale bridge is refused without the fix and
   recovers with it (TestAgentBridgeRecoversWhenTheAppRotatesItsToken). Also ran
   the shipped 0.1.144 binary against a throwaway copy of the app: a bridge given an
   explicit token keeps being refused after the token is rotated (by design, it is
   your own choice), and one started with the new token works. Not done: waiting for
   your real app to rotate your real token; the bridge now running in this session
   started before 0.1.144 was installed, so it has the old code, and the retry only
   protects bridges that jcode starts from now on.

-67. **Phone as a proper assistant: dictation, two-way voice, errands with agents
   (asked 20 Oct)**: Step 1 (phone dictation) DONE in 0.1.143; steps 2-6 PLANNED. Plan in docs/PLAN-mobile-assistant.md.
   Phone dictation fails because the Android app never asks for or is given the
   microphone (the manifest has only INTERNET and the WebView grants nothing);
   that is step 1 and small. Then a Talk mode that answers aloud with the Mac's
   voice, assistant tools to start and follow agent sessions, errands that
   outlive a request and report back, voice approvals, and phone notifications.
   Waiting on four answers (reply voice, tap-to-talk vs always listening, whether
   the assistant may start agents on its own, iPhone) before building steps 2-6.
   Step 1, what changed: the Android manifest now declares RECORD_AUDIO and
   MODIFY_AUDIO_SETTINGS (added by scripts/build-app.sh on every build); the
   generated WebView client already asks Android at first use. The phone keeps the
   microphone button even when the Mac's speech engine does not answer, and
   pressing it re-asks the Mac and says "Your Mac is not answering..." instead of
   the button vanishing; the new-session composer now shows dictation errors.
   Also fixed on the Mac side: dictation over silence returned Whisper's own prompt
   ("Terms: ...") over and over and typed it into the message box; that is now
   dropped ("no speech heard"). Checked on an Android emulator with the signed
   0.1.143 APK, paired through the real relay: on a fresh install the mic button
   makes Android show "Allow Work Manager to record audio?", after allowing it the
   recording went to the Mac's engine and text came back into the box (but see the
   next line: that text was noise, not speech); with the Mac off the relay the app
   says "Your Mac is not connected...". CORRECTION (20 Oct, after a re-test with a
   known sentence played at the emulator): the box showed "The End.", the engine's
   reading of silence, not the sentence. So the emulator did NOT hear speech, and
   whether the phone's microphone captures clear speech is UNPROVEN until a real
   phone tries it. Proven: the permission prompt, the recording reaching the Mac,
   text coming back, and the offline message. Also not checked: the Fn press for
   0.1.142.

-66. **Fn key opens the emoji picker (asked 20 Oct)**: Done in 0.1.142. Cause: macOS
   gives the Fn/Globe key its own job ("Press the globe key to": emoji picker by
   default), and Dispatch can only listen to Fn, not stop macOS reacting. Fix: a
   banner (once dictation is ready) and Preferences, Dictation offer "Stop the
   emoji picker", which sets that same macOS setting to Do nothing
   (com.apple.HIToolbox AppleFnUsageType = 0); "Put it back as macOS had it"
   undoes it; MCP tool dictation_fn_key. Only "do nothing" or reset can be set.
   Checked: the real setting on this Mac went from unset (emoji) to 0 and was read
   back through the API and `defaults`; other values are refused and write nothing;
   tests. NOT checked: actually pressing Fn (no way to press it from a script) to
   see the emoji picker stay away; macOS may need a moment or a re-login before it
   honours the change. I left this Mac's setting at Do nothing, as asked for.

-65. **Dictation set up by onboarding on a fresh Mac (asked 20 Oct)**: Done in 0.1.141.
   Dispatch now carries its own speech engine (whisper-server from whisper.cpp
   v1.8.3, one 2.8 MB file, Metal built in, links only macOS libraries) inside the
   app. On first launch the app fetches what is missing and starts the engine on
   this Mac only: the speech model (large-v3-turbo q5, 574 MB, sha256 checked,
   resumes if cut) and ffmpeg (only when the Mac has none; pinned build, sha256
   checked), into the Dispatch folder under Application Support. A strip in the
   app shows progress and "Try again" on a failure; Preferences, Dictation shows
   the three parts and can redo it; MCP tools dictation_status and dictation_setup.
   A speech server already running (VoiceMode) is used as it is, and a model
   VoiceMode already has is reused, not downloaded again. Checked on a simulated
   fresh Mac (empty home, no ffmpeg, no model, real downloads): ffmpeg 19 MB and the
   model 574 MB downloaded, engine started loopback only, and spoken audio sent as
   browser-style WebM through the app's own transcribe API came back as text; the
   engine restarts by itself when killed, stops with the app, and a restart needs
   no download; a damaged model is fetched again; with no network it says why, and
   Try again resumes. Not done: the Fn key and microphone permissions (macOS asks
   them, they cannot be granted by an app; Preferences, Dictation says what to turn
   on), and an Intel Mac (the engine is built for Apple silicon only; it says so).
   The screen was tested but not looked at by eye in the Mac app.
   Acceptance run (20 Oct): the INSTALLED 0.1.141 app's own server on a fresh home
   (no model, no ffmpeg). In a browser: the strip appeared by itself with live
   progress ("downloading a helper, 9%", later the model), disappeared when ready,
   and then the real microphone button in New session was pressed, a real
   WebM/Opus recording of speech was sent, and the sentence appeared in the prompt
   box ("Please send the report to Sajan by Friday afternoon." for "Srijan": the
   engine mishears a name it has not been told). What was not real: the browser's
   microphone itself (headless Chromium hangs on a fake microphone), so a recorded
   file stood in for it; a real mic, the Fn key, and a physically second Mac are
   still the person's to try.

-64. **Draft: "gone from Gmail" on edit/delete (asked 19 Oct)**: Fixed in 0.1.140.
   Cause: Gmail gives a draft a new message id every time it changes (an agent
   rewriting it, a save), and the reader looked the draft up by the id it had
   loaded up to 5 minutes earlier, so Edit, Send and Discard reported it gone.
   Fix: a thread with a draft is read fresh each time and after each draft
   action; and when the id is stale but the thread has exactly one draft, read,
   edit and discard follow that draft. Send never guesses (a stale id is still
   refused, so you cannot send a version you did not see), and two drafts on a
   thread are still refused as ambiguous. Checked: tests for all of those, and
   both of your real drafts now open with a stale id (read only; I did not edit,
   send or discard them). Not exercised: pressing Edit or Discard on a real
   draft in the app.

-63. **The Android app on an emulator, through the real relay (19 Oct)**: the
   0.1.139 APK installed on an arm64 Android emulator, run against the installed
   Mac app connected to the real manager.dev.equal.in relay. In the app: typed
   the relay address (with its /r/<id> path) on Connect to a Manager, it passed
   the health check and moved to Pair this phone, typed the one-time code, tapped
   Pair, and the Mac listed "Android phone" as paired. The app then showed
   Sessions (11 waiting) and the Inbox (67 waiting on you, real messages), all
   through the public relay. Test phone, relay settings and the emulator app
   were removed afterwards. Not run: the camera QR scan (an emulator has no real
   camera view of a QR code), mobile data, and a physical phone. So pairing by
   typing works end to end in the real Android app; scanning is still the
   unproven step.

-62. **Relay acceptance run on the real path (19 Oct)**: the installed 0.1.139 app
   on this Mac, connected to the real https://manager.dev.equal.in relay with
   the real key, and a separate client playing the phone over the public
   internet. Observed: health 200 without a token; data without a token 401;
   wrong pairing code 401; pairing with the QR code works and the QR leads with
   the relay address; a used code gives 401; inbox (694 items) and own tasks (6)
   with the token 200; the phone web app page loads; terminal, pairing and MCP
   from a phone 403; CORS preflight answers for the app origin
   (http://tauri.localhost) once and an unknown origin gets 403; the live event
   stream opens through the relay with the app's origin; after unpair the same
   token gets 401; switching phone access off takes the Mac off (502 with a
   plain "Your Mac is not connected" message) and on brings it back; removing
   the relay clears the keychain. Test phones were removed and the relay
   settings forgotten afterwards. Not run: a real phone (the APK install, its QR
   scan, mobile data). Finding: the phone web page through the relay shows a
   Google sign-in screen in a plain browser, because only the app shell (which
   pairs by token) is meant to use it, so a browser at the relay address is not
   a way in.

-61. **Brief on a phone (found while checking, 19 Oct)**: Fixed in 0.1.139. On a
   phone, tapping Today's brief did nothing when you were already on Waiting on
   you, so the brief could not be opened from the folder list. Now it always
   moves to the page. Viewed at 390 wide in a phone-sized browser on real data:
   the cards stack in one column with no sideways scroll, and Meetings today
   shows real calendar events (7), so both earlier unchecked items are now seen.

-60. **Phone access over the internet (asked 19 Oct)**: Built in 0.1.138. A server
   started with JCM_RELAY_KEY becomes a relay: the Mac dials out to it (wss, a
   yamux session), and a phone request to https://<server>/r/<id>/ is forwarded
   to the Mac's own paired-device gate, so pairing and token checks are
   unchanged and the server stores nothing. On the Mac: Preferences, Phone,
   From anywhere (address and key, kept in the keychain); the QR then leads with
   the internet address. Phone app: relay paths are kept when scanning or typing
   an address. Checked with real binaries (a hosted server and a Mac server,
   phone played by curl and a WebSocket): wrong key gives a plain reason, pair,
   single-use code, token gate, terminals and pairing refused from a phone,
   WebSocket events, unpair, off and on, Mac restart resumes. Also checked
   on stage: a probe Mac connected to https://manager.dev.equal.in through
   nginx, a public request came back through the tunnel, and it stayed up
   75s idle. Stage has JCM_RELAY_KEY set (read it from /etc/equal-work-manager.env
   on the server to connect a Mac). New APK built (arm64, 15 MB, debug-key signed for sideloading, signature
   verified): ~/Desktop/Dispatch-<version>-android-arm64.apk (the newest APK; release files live on the Desktop only). Its web
   bundle is compressed inside the native library, so I could not look inside
   to confirm the relay handling; it was built right after the web build that
   has it. Not done: installing it on a real phone and pairing over mobile
   data (I have no phone here), and a release signing key. Honest limit: the relay can
   see traffic as it passes (not end-to-end encrypted).

-59. **Permission box at every launch, and Tasks (asked 18 Oct)**: Done in 0.1.136.
   (1) The "control this Mac and access your data" box came from Fn dictation
   asking for Accessibility at every start; because the app is signed ad hoc,
   macOS forgets the grant after each update. It no longer asks at launch (the
   menu toggle still does). 0.1.137 goes further: the Fn listener is not started
   at all unless access is already granted. Checked in the system log: after
   relaunch Dispatch makes no Accessibility request; the only leftover is
   WebKit's own input-monitoring check, which fails quietly and also happened
   before. I could not trigger the box itself here, so confirm it is gone; you may still need to turn Dispatch on once under
   Accessibility if you want Fn dictation. (2) Today's brief "Your tasks" shows
   only tasks you added, not agent plans. (3) Tasks is now a provider in the
   Inbox rail, on by default: your own tasks, one folder per project ("My tasks"
   when none), tick to finish, details, New task, show done. Checked in a real
   browser on a data copy (folders, ticking, rail highlights) and by a test. The
   old Tasks screen still holds agent plans. Not built: dragging a task between
   folders, and an MCP tool for these (the existing task tools already work).

-58. **Brief and Waiting on you exclusive (asked 18 Oct)**: Done in 0.1.135. Only
   Today's brief is highlighted at launch. Clicking Waiting on you shows the list
   and closes the brief (it is highlighted instead); the brief button brings it
   back and Waiting on you lets go. Covered by the updated rail test, not eyeballed
   in the app.

-57. **Today's brief redesign (asked 18 Oct)**: Done in 0.1.134. The brief is now
   a friendly hub across the whole width: while it is open the list steps aside,
   so it uses the centre and right panes together. A greeting with the date and a
   one-line read of the day, count chips on top, then colour-coded cards (Urgent,
   Meetings today, New since last evening, Waiting on others, Tasks that need
   you), each with a round badge, a big count and two-line rows (who, when, and
   the subject). Empty cards hide; with nothing at all it says you are caught up.
   Checked in a real browser against a copy of the real data at 1500 wide. The
   narrower and phone layouts were not checked by eye. Meetings today only shows
   if a calendar is connected (not seen with data here).

-56. **Attachments inline in the message box (asked 17 Oct)**: Done in 0.1.133
   for the session message box: pasted and attached files now sit right under
   the text, inside the box, with a thumbnail for images and a remove button
   each (they were a bar above the box). Checked with a real pasted image: text,
   then the attachment, then the toolbar, all inside the box. The Slack and Teams
   boxes already showed theirs under the text; the email box lists them under the
   body. If a different box was meant, say which.

-55. **Map: cannot rename a group, the click folds it and it moves (asked 17 Oct)**:
   Done in 0.1.132. The +/- button is gone; a pencil on each renamable group
   (hover; always visible on touch) renames it, and a mark (right/down
   arrow) shows folded or open. A single click still folds, after a 230 ms
   beat so a double-click renames instead of folding; fold and unfold keep the
   group exactly under the pointer (the layout used to move it away).
   Checked in a real browser: group moved 0 px on fold/unfold; pencil and
   double-click both open the rename box with the group unchanged; a message
   opens in 285 ms (no delay on messages).

-54. **Session tasks showing open though the session finished (asked 16 Oct)**:
   Not a sync bug. The app mirrors jcode's own todo list for the session, and
   that session never marked Tasks 2-10 done (its list was last written on 7
   Oct; its reply said they were paused on tool errors). Checked every session:
   no case where jcode says done and the app says open. The three tasks were
   closed by hand in the app (they stay closed across syncs).

-53. **Triage card layout (asked 15 Oct)**: Done in 0.1.131. Sender on the
   left, actions on the right in one row; a long agent name wraps inside its
   button; the read below at full width. Checked at 1500px and 412px.

-52. **Search on the map (asked 15 Oct)**: Done in 0.1.130. The map has the
   list's search box (same filters: from:, subject:, is:unread...). The map
   shows only the matches, by group; groups open, and sub-groups with up to
   6 matches open to their messages; a new search frames the results
   (clicking still never zooms). Typing stays instant: the map redraws from
   a deferred copy (measured 16-47 ms per key on an 81-group map, no long
   tasks).

-50. **Pet's new-message card cropped (asked 14 Oct)**: Done in 0.1.129. The
   floating pet's panel opens at 340x420 for a news card (was the 260x300
   bubble size, which cut the card in half); the card fits whole above the
   pet.

-51. **WhatsApp groups in the Inbox (asked 14 Oct)**: Proposed, waiting for a
   go. Plan: WhatsApp Web in a window in the Mac app (scan the QR there),
   Dispatch reads only the groups you pick, read-only, replies open the chat
   in that window. Not officially allowed by WhatsApp (low but real risk);
   Mac only; can break when WhatsApp Web changes.

-49. **Map zooms on click; drag any node; keep it smooth (asked 14 Oct)**:
   Done in 0.1.128. The map no longer refits or recentres when the reading
   pane opens (that was the zoom on click); it only slides if the node you
   clicked would end up under the pane, never zooms. Any node can be dragged
   (a group takes its branch along) and stays where you let go, kept per map
   on this device; Tidy puts them back. Dragging a message onto a group still
   files it. Pan, zoom and drag write the transform once per frame without
   re-rendering the nodes: 60 fps (worst frame 18 ms) on a 259-node map.

-48. **Pet aware of everything, uses MCP (asked 14 Oct)**: Done in 0.1.128.
   The pet's questions run with Dispatch's READ tools (inbox, sessions,
   tasks, calendar, people, meetings, chats) through the app's MCP server,
   as its own read-only client "Dispatch pet" (Preferences → AI access;
   revoke to turn off). Every change and send tool is also offered as an
   action from any page ("tool.slack_message", "tool.inbox_reply",
   "tool.session_send"...), shown as a card with who it goes to, and runs
   only on your yes. MCP results now carry their data as text too (jcode
   only reads text). Checked: from the Sessions page, "send Shreyash a Slack
   DM" looked up his DM (person, inbox_search, inbox_read) and proposed the
   reply. A question takes ~15-40 s with look-ups.

-47. **Proactive pet with more animations (asked 14 Oct)**: Done in 0.1.128.
   When a message worth your attention arrives (same rules as
   notifications: per account, VIPs, quiet hours, Focus), the pet hops
   with a "!" then holds out a letter, with a card: who, the AI read in one
   line (or their words if not read yet), and actions, the suggested one
   first (Reply, Done, Task, Snooze, Hand to agent). Done/Task/Snooze happen
   on the card (with Undo); Reply and Hand to agent open the message in the
   Inbox with the box or dialog ready. Paced: nothing on opening, waits up to
   75s for the read, one card per 2 min, max 20/hour, several arrivals fold
   into one. In-window pet and the Mac's floating pet. Preferences → Your
   pet → Brings new messages; ⌘J pet.news. Not yet: tried on the real Mac
   floating pet with a live arrival (headless check of the in-window pet).

-46. **Triage card squashed by a long agent name (asked 14 Oct)**: Done in
   0.1.127. The "Hand to <agent>" button is cut short (full name on hover);
   the text keeps at least 16rem, and on a narrow pane the buttons drop
   under it.

-45. **Links in messages not clickable, Slack links cut short (asked 14 Oct)**:
   Done in 0.1.126. Slack's <url|label> kept only the label, which for a long
   pasted link is the address cut with "…"; the address is kept now. Links in
   Slack, Teams, Freshdesk and plain email text open in a new tab;
   labelled links show their label. HTML mail already had working links.

-44. **Drag the right pane (asked 13 Oct)**: Done in 0.1.125. The divider
   between the list (or map) and the reading pane drags; ←/→ by keyboard,
   double-click resets; saved per layout (list, map). New UI-lib
   ResizeHandle.

-43. **Freshdesk messages look bad (asked 13 Oct)**: Done (on stage now, Mac
   in 0.1.125). Messages keep their paragraphs and the quoted earlier
   thread is cut; each earlier mail shows as its own message.

-42. **Extra bottom gap on the folded left pane (asked 13 Oct)**: Done in
   0.1.125: 7px all round (was 17px below in the browser).

-41. **Sender's email not visible in a message (asked 13 Oct)**: Done in
   0.1.124. The open message shows the address beside the sender's name, and
   "more" now lists From too (name and address).

-40. **Freshdesk connector, and team sources in the Inbox at
   manager.dev.equal.in (asked 13 Oct)**: Done in 0.1.124 (desktop and the
   server code). Freshdesk: open tickets where the customer is waiting, folders
   by who has them, reply or private note, Resolve when done. Hosted Manager:
   team sources only (Freshdesk), keys sealed in the DB, admins connect,
   everyone reads/answers. Deployed to manager.dev.equal.in 13 Oct (0.1.124,
   via SSM since SSH times out; JCM_CONTENT_KEY added to the env file, previous
   binary kept as equal-work-manager.before-0.1.124). Not yet: an admin
   connecting the real helpdesk (tested against a fake Freshdesk).

-39. **Phone access over the internet via manager.dev.equal.in (asked 13 Oct)**.
   Built in 0.1.138, see -60.

-38. **Map in every Inbox view (asked 13 Oct)**: Done in 0.1.123. The
   List | Map switch is in every view (a provider like Slack, a folder,
   Done, Snoozed, Sent, a person, a search), and the map shows exactly the
   messages the list shows, by group and sub-group. The plain Waiting view
   keeps the whole map with Include done and Sort. Not for the chats
   browser (it lists conversations). In-map filter chips dropped, as asked.

-37. **Android app + QR scanner (asked 12 Oct)**. Built a release arm64 APK
   (15 MB, signed with the local debug key for sideloading) and sent it to
   my Slack self-DM; copy on the Desktop. The old generated Android project
   still had the old app id (dev.jcode.manager) and failed; moved aside to
   ~/.jcode/scratch/android-gen-old-dev.jcode.manager and regenerated.
   QR scanner: the phone app's first screen (and Pair this phone) has
   "Scan QR code" (Tauri barcode-scanner plugin, camera permission asked
   on first use). Scanning the code from Preferences > Phone gives the
   Mac's address and a one-time code: it connects, pairs and signs in in
   one step. Not yet: tested on a real phone; a proper release signing key
   (needed to put the APK on GitHub releases).

-36. **Done on the map goes to the next in the group; multi-select (asked 12 Oct)**,
   done in 0.1.118. On the map, Done (and snooze, archive...) opens the next
   waiting message in the same sub-group, then the same group, then the
   next group; j/k walk the map in the same order; nothing left closes the
   reader. Multi-select: ⌘-click messages on the map, or ⌘-click a
   sub-group or group to pick all of it (again to unpick), shift-click for
   a range; the list's ⌘/shift-click and x still work. The bulk bar (Done,
   Snooze, Tasks, read/unread, and new: Group, to move them all to a group
   or take them out) shows over the map too.

-35. **"Write a message to send." on Send (asked 12 Oct)**, fixed in 0.1.117.
   The server refused any reply whose text was empty, even with a file:
   a screenshot pasted into Slack (or a file on a Teams/Slack reply) with
   no words failed with that message, though the Send button allowed it.
   Files alone now send (Slack posts them with no comment); only a reply
   with nothing at all is refused ("Write a message, or attach a file").
   The email composer no longer sends "(attached)" as the body to get round
   it. Typed, generated, Outlook and Slack text replies were checked
   headless and worked before and after (network stubbed, nothing sent).

-34. **Group on the message card; pet can file; one Summary (asked 12 Oct)**,
   done in 0.1.116. The suggestion card shows the group and sub-group
   ("HDFC > BGV document collection"); click to pick another (existing
   ones offered, new names created) or Remove from group (kept out: later
   reads never put it back; on the map under "No group"). Without a card
   the group shows on its own above the thread. The pet and ⌘J: "move
   this to HDFC", "remove from this group" (inbox_file, empty space =
   remove; the open message's group is in its context). The thread Summary
   button moved into the card as "Thread summary" (the card's line is the
   ask, the thread summary is the whole conversation), so it shows once;
   without a card it stays in the thread toolbar.

-33. **Title row icons, folded pane widening, provider icons (asked 12 Oct)**,
   done in 0.1.114. Back/forward, the pane toggle, search and bell are now
   one size (32px, same corners) on one line. Folding the left pane now
   gives the page the full width: the top row floats in the corner and the
   page's own header starts right of it. Map messages show where they came
   from (Gmail, Outlook, Slack, Teams, GitHub logo, urgency as a corner dot).

-32. **Map fixes, collapsible left pane, Slack via Dispatch (asked 12 Oct)**,
   done in 0.1.113. Map connectors were invisible (classes for colours the
   theme does not have); now drawn in the theme's colours. Clicking a map
   message while one was open did nothing: an unfolded issue opened its
   messages off the right edge, under the reader; the map now clips and
   scrolls new branches into view. Left pane: a toggle beside back/forward
   (and ⌘\, ⌘J "Hide the left pane") folds it to its top row (traffic
   lights, back/forward, toggle, search, bell, avatar); remembered. Slack:
   the separate bot `slack` server removed from ~/.jcode/mcp.json (backup
   mcp.json.bak-slack-*); agents told to use Dispatch's slack_message /
   teams_message / inbox_reply (~/.jcode/preferred-tools.md); the Agent
   sessions MCP client raised from read to send, so those tools are listed
   (each send still waits for approval in Dispatch).

-31. **Spaces + Map view (asked 11 Oct)**, done in 0.1.111. The Inbox
   now groups itself by client/partner/project and issue, read from the
   mail (no setup), with a List | Map switch in the Waiting header (`m`).
   On real data: HDFC (RippleHire ATS tickets, BGV document collection,
   onboarding kit approval...), Ujjivan, Infra, OneMoney, BSE, AU Bank,
   Other (vendor pitches, webinars, newsletters). A backlog is sorted a
   little after each sync, or with "Sort N more". 0.1.112: drag a message
   onto a branch to move it, double-click a branch to rename. Next: a page
   per space, sharing. See ROADMAP I3.

-30. **Recording text very bad (asked 9 Oct)**, fixed in 0.1.109. Caused
   by 0.1.107 (-28): recordings got the people/terms hint, which Whisper
   copies into long noisy audio ("Terms: I'm not sure how to do this" over
   and over) and the language drifted. Now recordings: no hint, English
   forced, a prompt echo dropped, and a phrase Whisper repeats ("Looks fine.
   Looks fine. Looks fine.") kept once. Dictation keeps the hint. Checked on
   the installed build. Note: also restarted the app at 12:09 during a live
   recording (my mistake); mac/safe-to-restart.sh now refuses while one is
   live and is run before every restart. Mic "feeble" in calls: input
   volume was 27% (built-in mic), not a Dispatch setting.

-29. **Onboarding + app updates (asked 9 Oct)**. Done in 0.1.108-0.1.109:
   Claude/Codex sign-in is a button (runs `jcode login` here, opens the
   browser, finishes by itself; link + paste on a server); jcode installs
   silently, setup only if that fails; Google/Slack/Teams sign-in returns
   to the app (dispatch:// link); updates checked on launch and daily
   (were 6-hourly; source: GitHub release latest.json). Not yet: DMG/APK
   attached to releases, a new update card, first-run guide + what's new,
   Sessions in its own window, Fn-key dictation in any app. Not clicked
   through in the real app yet: the sign-in buttons and the dispatch://
   return.

-28. **Dictation and voice notes less accurate than voice commands (asked
   9 Oct)**, done in 0.1.107. The -19 work only went to the assistant's
   voice (mode=command). Dictation (prompt boxes) sent the session's terms
   only; voice notes and meetings sent nothing at all. Now all of them get:
   a hint with your people (as -19) and the app's words, plus the session's
   terms for dictation; and safe fixes after Whisper: RippleHire / pendency
   spellings, a misheard name after to / from / ask / tell / with when
   written as a name, and a sentence that opens with a misheard person
   ("Shrijan will share" -> Srijan). Not the command-only readings
   ("flag message" -> Slack, "Thank" -> Send). mode=plain turns it off.
   Measured on real Whisper (3 Indian-English TTS voices, 8 sentences):
   fully right 9/24 -> 21/24, key words 30/51 -> 48/51; 24 sentences with
   no names: 0 changed by the fixer. Not yet: your own voice.

-27. **Zoom normal text in the Mac app (asked 9 Oct)**, done in 0.1.106.
   View menu: Actual Size (Cmd 0), Zoom In (Cmd = / Cmd +), Zoom Out
   (Cmd -), 50% to 300% in 10% steps, remembered between launches; and
   trackpad pinch on the window, as in Safari. Verified on the installed
   app: two Zoom In clicks -> 120% (screenshot shows larger text), Zoom Out
   -> 110%, quit and reopen -> still 110%, Actual Size -> back to 100%.
   Not tried: a real trackpad pinch and the Cmd-key shortcuts pressed by
   hand (the menu items were clicked).

-26. **Zoom and pan on diagrams in sessions and messages (asked 8 Oct)**,
   done in 0.1.103 to 0.1.105. A Mermaid diagram (in a session, an Inbox
   message, anything shown as Markdown) opens on a click or its "Zoom"
   button, over the whole window, fitted. Pinch, Cmd/Ctrl-scroll, + / -
   or the buttons zoom toward the pointer (20% to 1200%, sharp at any size:
   it is the SVG, not a picture); drag, scroll or the arrow keys pan;
   double-click zooms 2x or back to fit; Esc, x or a click on the dark area
   closes (a drag never does). Built as ZoomView in the UI library.
   Checked in WebKit on the installed build with a real session diagram
   (Pentest implementation): open, pinch to 247%, Cmd-scroll, drag pan
   with no text selected, scroll pan, double-click fit, Esc. Not tried:
   a real trackpad pinch (simulated with WebKit gesture events).

-25. **Recording paused by itself; one at a time; Join-only while
   recording (asked 8 Oct)**, done in 0.1.101.
   - Why it paused: the microphone belonged to the meeting's page in the
     Inbox's reading pane. Opening another message, folder or area took
     the page away and stopped the mic ("Paused"). Past recordings show
     the gaps (one had 50 s -> 425 s and 1.5 h -> 3.5 h holes).
   - Now one recorder for the whole app owns the mic, call audio, lines and
     copilot; pages only show it. It runs until Stop.
   - One at a time: Take notes / Record / Join + take notes while one runs
     shows the running one. The server refuses a second (409); a recording
     silent for 2 min (window closed, Mac slept) is ended so it cannot block.
   - Pet while recording: the calendar card says "You have a meeting" with
     Join? and Not now only; the "In a call?" offer does not show.
   - Verified on the installed build (Chromium, fake mic with speech): still
     listening and saving after 3 emails + 30 s in Tasks, transcript kept,
     second start 409, Take notes again showed the running one; test
     recording deleted. Stage on 0.1.101 (SSH reachable again; 0.1.100's
     fix ships with it).
   - 0.1.102: a live recording opened in a window that is not running it
     (after a reload, or live on another device) shows Paused and waits for
     Resume, so it never opens a second microphone by itself. Not checked
     live in the Mac app (the reload case); covered by a test.
   - Not checked live: the pet's Join-only card (needs a calendar meeting
     to come up while recording); covered by a component test.

-24. **Assistant "could not answer: jcode: ... omitting 12595 bytes"
   (asked 8 Oct)**, fixed in 0.1.100. Same cause as -22, in the
   assistant: the Inbox context sent to the model is cut at 60000 bytes,
   and the cut landed inside a character (a Stripe receipt full of
   invisible U+034F characters), so jcode crashed and the error showed
   the tail of the prompt. Now the cut is on whole characters, and a jcode
   crash reads as one short reason without the prompt. Reproduced the
   crash with jcode directly; the exact failing question now answers on
   the installed build (148 KB context).

-23. **Generate reply: Cancel while writing (asked 8 Oct)**, done in
   0.1.99. A Cancel button sits next to "Writing…" (email, Slack, Teams,
   GitHub). It aborts the request and the server stops the jcode run;
   what you had typed stays, no error shows, and Generate works again.
   Verified on the installed build: jcode run 1 -> 0 on Cancel, nothing
   inserted 20 s later.

-22. **"Triage paused" (asked 8 Oct)**, fixed in 0.1.98. Every triage run
   had failed (143 of 143 in the log): a long thread is cut to its last
   5000 bytes for the AI, and the cut could land inside a multi-byte
   character (an emoji, a non-breaking space, "é"). That made the prompt
   invalid UTF-8 and jcode crashed before starting. Now cuts are on whole
   characters and the prompt is cleaned before it goes to jcode (this also
   covers the assistant, Generate and summaries). Test fails on the old
   code, passes now. On the installed app: 4/4 and 1/1 items read, no
   error; the Inbox no longer shows "Triage paused".

-21. **Inbox: Generate stopped when you switched messages (asked 8 Oct)**,
   done in 0.1.97. Generate now writes for the message, not the box on
   screen: look at another message and the reply is waiting in that
   message's reply box when you come back ("Writing…" if not done yet).
   Email, Slack, Teams and GitHub. Discard or Send while it writes drops
   the result. Verified on the installed build with real mail: Generate on
   one email, switched, text arrived on that email after 14 s (not on the
   one open), came back to "Regenerate" and the text; nothing sent.

-20. **Inbox: a half-written reply stays with its message (asked 8 Oct)**,
   done in 0.1.96. Open Reply or Forward, type, look at another message and
   come back: the box is open again with the text, the To/Cc as edited, the
   instruction, and the action it was running. Slack, Teams and GitHub
   reply boxes keep their text the same way. The list marks such rows
   "Replying". Send or Discard forgets it; kept on this Mac only
   (localStorage), two weeks at most. Verified on the installed build with
   real mail (typed, switched, came back, Discard), nothing sent.

-19. **Voice: Indian-accent commands, read the app's way (asked 7 Oct
   evening)**, 0.1.90–0.1.93. Reported: "send a Slack message to srijan"
   came out "send a flag message to 310". Cause: the assistant sent Whisper
   bare audio (no hint, language guessed). Now a spoken command
   (mode=command, the assistant and the pet) is:
   1. hinted: English, plus a prompt with your people (by how often you
      deal with them: Inbox senders, people you acted on, Slack) and how
      app commands are said;
   2. read against the app: "<x> message" can only be Slack, Teams or
      email ("flag/black message" -> Slack, "themes/team's" -> Teams); app
      words (RippleHire, pendency, "on Slack", "hand over to an agent");
      the name after to/from/ask/tell/ping/message matched by sound to
      your contacts ("310" read as "three ten" -> Srijan, "Shree Charan" ->
      Sricharan, "Dojiti" -> Dhoorjati); a name you deal with wins a tie,
      a rare one must be nearly exact, two equally likely: left as heard;
   3. the assistant is told the question was spoken, and to read leftover
      odd words against its actions and people.
   Typed text and dictation in other boxes are untouched.
   Measured on the installed app with real Whisper, Indian-English voices
   (Rishi, Aman, Tara), 24 commands in 3 sets: exact 8/24 before, 22/24
   after; the set never tuned on: 3/8 -> 7/8. The reported sentence: right
   in all 3 voices. Real-contact check: 0 of 37 ordinary sentences changed.
   Tests: voice_command_test.go, speech_command_test.go.
   0.1.94, from your own voice (the assistant's kept chat): "Thank this
   list to Srijan" is now "Send this list to Srijan", and "Send a sample
   flag message to 310" is "Send a sample Slack message to Srijan". The
   assistant model, told the question was spoken, read "send a flag
   message to 310" as a Slack draft to Srijan Mukherjee on its own (live
   check; not sent). Real-Whisper regression still 22/24.
   End to end through the app's own mic button (a recording played as the
   microphone in a real browser, the real recorder, Whisper and assistant
   model, sends blocked, chat restored): Whisper heard "...to Sajan" and
   "Send this list to Sajjan"; the app made them "Srijan", and the
   assistant showed "Draft Slack message to Srijan" with Send / Skip.
   Without the fix both would have gone out as Sajan/Sajjan.
   Limits: synthetic voices, not yours; very garbled words ("Drupal Hire
   male twin agent") are still wrong; names are matched only after
   to/from/ask/tell/ping/message; Hindi/Hinglish not handled. Next if
   needed: full large-v3 model, or let the assistant model pick the
   person from the contact list.

-18. **Assistant keeps its chat (asked 7 Oct afternoon)**, 0.1.89: the
   chat (questions, answers, proposals and how they ended) is kept on this
   Mac (sealed, last 200 messages) and comes back after a reload, a
   restart, or in the pet window. "Start fresh" clears it. Live check: a
   question and its answer were still there after reloading the app (the
   model call was stubbed so nothing was asked of it); the chat was put
   back as before. Tests: AssistantHistory.test.tsx. Limit: a proposal
   left waiting comes back waiting, and runs with the actions of the page
   you are on when you press it.

-17. **Slack: images in a forwarded message (asked 7 Oct afternoon)**,
   0.1.89: Sandy's 7 Oct DM was a forward of his 11 Sep message; Slack
   puts a forward's files inside the share, which the reader did not
   read, so it showed the fallback line "[September 11th…] a.png b.png".
   Now the two screenshots show as images (checked: both load, 720 px
   thumbnails, the diagram is visible), with "Shared from Sandeep
   Jetwani" instead of the line. Test: slack_shared_test.go.

-16. **Handover: new expert starts in the local trust folder (asked 7 Oct
   afternoon)**, 0.1.89: "A new expert" now starts in your workspace
   (~/workspaces/bhargava-local-trust here; on a shared server, that
   person's workspace) instead of /tmp; you can still pick another.
   Checked live on the RITM7699541 email: "Running in
   /Users/bhargava/workspaces/bhargava-local-trust" (no session started).
   Falls back to the scratch folder if the workspace cannot be read.
   Test: HandoverFolder.test.tsx.

-15. **Drafts in the Inbox (asked 7 Oct morning)**, 0.1.88: "Drafts"
   sits right below "Waiting on you", with a count. It lists every unsent
   draft from all Gmail and Outlook accounts, read live from each one's
   Drafts folder (first 40 per account), newest first; search filters it;
   opening one shows the draft with Edit draft / Send / Discard (sent or
   discarded drafts leave the list). Refreshes every 5 min and after any
   draft action. An account that cannot be read is skipped, not fatal.
   MCP mail_drafts; ⌘J inbox.drafts. Checked live: 5 drafts (all Gmail;
   both Outlook Drafts folders really empty), 1.2 s; the real UI showed
   "Drafts 5" under Waiting on you and opened the newest one. Tests:
   inbox_drafts_test.go, InboxDrafts.test.tsx. Also fixed: real names in
   the custom-action placeholders tripped the no-identities build test.
   Limits: only the first 40 drafts per account; Slack/Teams unsent
   messages are not drafts here.

-14. **Custom message actions (asked 6 Oct evening)**, 0.1.85–0.1.86: a
   saved reply-all or forward that adds people and says something, e.g.
   "Document pendency" = add simon@ in To, dhoorjati@ and sarath@ in Cc,
   ask Simon to check and respond. On an email it shows as a button next
   to Reply / Forward when the message mentions one of its words
   ("pendency"); every action is in the Actions menu (with Edit and New
   action). Running one opens the reply with the people added and the
   message written (or drafted fresh in your voice, if set); nothing is
   sent until Send. Learning: each reply/forward you send that adds people
   is recorded (sealed); the third time the same people are added on
   different messages, a card offers "Save as action" (name and words
   picked from what those messages share) or "Not now" (never again).
   "Save as action" is also in the composer whenever you add someone.
   Deleting an action lets it be suggested again after 3 new repeats.
   MCP: inbox_actions, inbox_action_save, inbox_action_delete,
   inbox_action_dismiss, inbox_action_run (send, approval). ⌘J:
   inbox.actions, inbox.action_save, inbox.action_delete,
   inbox.action_run (opens it filled in). Checked on the real
   "RITM7699541" email headless (sends blocked): button shown, To gained
   simon@, Cc gained dhoorjati@ and sarath@ after the existing 4, message
   filled; test action deleted. Tests: inbox_actions_test.go,
   actions_test.go, InboxCustomActions.test.tsx.
   0.1.87: the live 3-repeat check on 0.1.86 named the suggestion from
   headers ("Bank": bank, bhargava, equal), because the newest message was
   your own reply; words now come from the newest message someone else
   wrote, without header lines or addresses. Re-checked live on three real
   pendency emails: suggestion "Pendency" (keyword pendency) on the third;
   once saved it matches the RippleHire and "Documents pendency" mails and
   not an unrelated one; test rows removed (0 left).
   Limits: counting starts now (past sends did not keep who was added);
   email only (not Slack/Teams); matching is by words, not meaning;
   the action's people are not checked against the outside-org warning
   differently from a normal reply. Not yet seen: you saving the real one
   and running it.

-13. **Jev use cases in the roadmap (asked 6 Oct)**: added as ROADMAP J1
   (notification gating, copilot question detection, pre-filter before
   triage, jcode memory recall). Benchmark says Jev does not replace
   Claude triage. Memory recall is configured on this Mac but not yet
   proven to go through Jev. Waiting on: which POC to build first
   (proposed: notification gating).

-12. **More / less (asked 6 Oct morning)**, 0.1.84: a long plain-text
   message folds to ~18 lines with a fade and "more" under it; "less"
   folds it again in the same spot (HTML view untouched; short messages
   show as they are). The To/Cc list's "less" now sits where "more" was
   (end of the first line, same style), not below the list. Checked on
   the real "Re: Report Status Update" (plain view): folded 443 px vs
   126,493 px open, more → less → more; recipients more at (1311, 508),
   less at (1317, 508). Tests in Inbox.test.tsx. DMG 0.1.84.

-11. **Slack: only channels I have joined (asked 5 Oct night)**, 0.1.83:
   mentions and @here/@channel come from Slack search, which also covers
   public channels you never joined; they are now kept only for channels
   you are a member of (users.conversations, read each sync). DMs and
   watched channels were already yours. Before: #finpro-product-tech and
   #general-announcements (not joined) were in the Inbox. After a full
   sync on 0.1.83: 5 channel items waiting, all from joined channels; the
   two old ones are done, not waiting. If Slack cannot list your
   channels, nothing is hidden. Test: slack_joined_test.go. DMG 0.1.83.

-10. **Attachments at the top (asked 5 Oct night)**, 0.1.81–0.1.82: each
   message's attachments (and Slack/Teams files) show above its text,
   under the Load HTML row. Also fixed on the way: the plain view listed
   inline signature images (image001.png…) as attachments; it now hides
   images the HTML shows, as the HTML view did. Checked on the real
   "Re: Report Status Update" (50 messages, expand all): 6 messages list
   attachments, each directly above the text (e.g. "1 attachment · ONB
   Observation 031026.xlsx 4.7 MB" then "Classification - Internal…");
   7 image00x.png still listed on 3 messages because Gmail sent them as
   real attachments, not inline. Test in Inbox.test.tsx. DMG 0.1.82.

-9. **Chatbot (asked 5 Oct evening)**, 0.1.79: answers render as Markdown
   (UI library MarkdownView, chat-sized); the text box spans the whole
   composer with mic and send in a row under it, so its scrollbar is at
   the right edge. Checked on the real build at the pet's 400×600: a
   canned answer showed bold, a numbered list, code and a link with no
   raw ** left; a 30-line draft scrolls with the box's edge 1 px from the
   composer's. Test in Assistant.test.tsx. DMG 0.1.79.

-8. **Starred folders (asked 5 Oct evening)**, 0.1.78: any Gmail label or
   Outlook folder can be starred (the star on its row in More folders) and
   then shows under Inbox in the left bar, read live from Gmail/Outlook
   when opened (not synced into Waiting, so a busy label does not fill
   the inbox). Drop emails on it to move them there. MCP mail_pin_folder,
   ⌘J mail.pin. "1. HDFC" is starred on this Mac (it was no longer a
   synced label; settings backed up in ~/.jcode/scratch first). Checked
   on the real build: Inbox, ★ 1. HDFC, More folders in that order;
   opening it listed the label's 40 threads from Gmail. Tests:
   inbox_pin_test.go, Inbox.test.tsx (order, open, star toggle).
   Not done: dragging to reorder starred folders. DMG 0.1.78.
   0.1.80 (asked 5 Oct night): starred folders show their count (unread,
   else total) read from the label/folder itself, cached 2 min on the
   server (one Gmail call per label per 2 min). Opening a label again:
   the page shows the last list at once (kept 30 min, refreshed after
   2 min) and the server re-reads only threads whose history id moved.
   Measured on this Mac: "1. HDFC 360" (1970 threads, 360 unread);
   server open 5.7 s first, 0.66 s second; in the app the second open
   showed the list in 118 ms with no new request. Test:
   mailbox_cache_test.go (2 reads, then 0, then 1 when one changed).

-7. **Asked 5 Oct afternoon** (0.1.74–0.1.75):
   - New installs no longer need equal-focus. A service with no sign-in app
     shows "Set up": open a setup file (dispatch-setup.json, made with
     "Share setup" at the foot of Preferences → Connectors; one file sets up
     Gmail, Slack and Microsoft), or enter the app's id and secret (and
     tenant for Microsoft), with the redirect to allow shown. "Copy from
     equal-focus" only appears when a checkout is on that Mac. MCP
     connectors_setup / connectors_import, ⌘J connectors.setup / .import.
     Checked: a second server with an empty home had no apps and no
     equal-focus; the real build's new-install screen shows Set up, the
     dialog, no equal-focus option, the redirect; export from this Mac has
     all three apps; round-trip test (no secrets in the config file).
     Not checked: importing the file on another Mac (my test import wrote
     to this Mac's login keychain and stalled on a keychain prompt; stopped).
     Limits: the file holds the apps' secrets (share privately); sign-in
     still returns to localhost:3001; Google's app must allow the person
     (test users / verification).
   - DMG: ~/Desktop/Dispatch-0.1.75.dmg (mac/make-dmg.sh), not notarized
     (right-click → Open the first time), Apple Silicon only.
   - Calendar: the pet reminds 5 min before (Starts in 4 min) and again at
     the start if no call is on the mic ("It's started: you haven't
     joined"), with Join (opens the call link) · Join + take notes (opens
     it and records in the background, named for the meeting) · Ignore (no
     more reminders for it). Back-to-back: a call already on at the early
     reminder does not count as joining. Checked on the real build with a
     mocked meeting: both cards, the right buttons, Join + take notes sent
     the link and a named recording, Ignore cleared it. Not yet seen at a
     real meeting.
     0.1.76: the three buttons on one row (checked at the pet's real
     260 pt width). Seen live at 4:07 PM in the installed app for the real
     "HDFC :: KT" (Meet link, 2 attendees): "It's started: you haven't
     joined", Join · Join + take notes · Ignore all at the same height. Not
     pressed by me (it would open your call). DMG: Dispatch-0.1.76.dmg.
   - "Equal Focus - Stage needs permission … only an admin can grant"
     on Microsoft sign-in (reported 5 Oct). Cause: since 0.1.4x sign-in
     also asked for Chat.ReadWrite (mark Teams chats read, start a chat),
     which the organisation lets only an admin approve; your accounts
     were connected before that (2 Oct) so never saw it. 0.1.77: sign-in
     no longer asks for it; if an organisation still refuses, Dispatch
     asks again in the same tab for the basics (read mail, chats,
     calendar, send mail); a second refusal says how an admin grants it
     (Entra → Enterprise applications → the app → Permissions → Grant
     admin consent). Test: microsoft_consent_test.go. Your 4 Microsoft
     connections still connected after the update. Not checked: a real
     sign-in in the refusing organisation (needs you). Without
     Chat.ReadWrite, Teams read state and starting a new Teams chat don't
     work until an admin grants it. DMG: Dispatch-0.1.77.dmg.

-6. **"Next task?" (5 Oct morning)**: speech accuracy.
   - Speech to text now uses Whisper large-v3-turbo (was base). Same room
     clip (reverb, noise, low volume): base gave "the draft to reply to
     Hanley's saying saying … Rocky will send the sign copy"; turbo gave
     "Draft a reply to Hanisch saying … Rocky will send a signed copy".
     Clean speech: base garbled "saying thanks"; turbo exact. ~1.4 s per
     12 s piece (Metal), checked through Dispatch's /speech/transcribe.
   - The speech server listened to the whole Wi-Fi (0.0.0.0:2022); now this
     Mac only (checked: the LAN address is refused). Voiceprint was already
     local only.
   - `mac/speech/setup-whisper.sh` redoes both (re-run after a VoiceMode
     update). No app release needed.
   - Still rough on unusual names heard through a room ("Ravi" → "Rocky").
     Not yet tried with your own voice.
   - Pet-style command, through Dispatch's endpoint with the name hint:
     clean and mild room both right ("Draft a reply to Haneesh saying
     thanks and archive the HDFC email"); heavy echo + noise at low volume
     still fails on both models (turbo "Hani Sainz-Bank…", base "Draster
     of Lighter…"). So: fine at normal distance, not across a noisy room.

-5. **Asked 4 Oct night** (0.1.65–0.1.70):
   - "Show HTML / images gone" on Gmail: the buttons were still there;
     Gmail had rate-limited the account (HTTP 429 "User-rate limit
     exceeded" from 18:33 IST), so the full email (with its HTML) could not
     be read and the reader quietly showed the saved text. Fixed the cause:
     sync now re-reads only threads that changed (Gmail's history id), full
     emails are kept 10 min, every Gmail call stops until Gmail's retry
     time (kept across restarts), and the reader says "Showing the saved
     text. Gmail asked Dispatch to wait until 9:00 PM". Outlook HTML was
     never affected. Gmail kept extending the wait (9:00 → 9:15 → 9:30):
     the cause was bursts, mostly my 28 releases today, each restart
     re-reading the whole inbox 8 at a time. 0.1.71 paces every Gmail call
     (max 20/s) and guards every call path; 0.1.72 backs off longer when
     Gmail refuses again soon after a wait. Gmail is held until 10:30 PM
     (no calls at all) so its limit fully resets; a read-only check is
     scheduled for 10:32 PM. Nothing on this Mac or on stage besides
     Dispatch calls this Gmail account.
     Found on 5 Oct in Google Cloud (project compliance-dashboard,
     Gmail API metrics by credential): all the Gmail traffic is Dispatch's
     own client ("Platform - Dev"): 4–10 requests a second all morning on
     4 Oct until ~13:00, then nothing but 429s. Not another user. The
     cause: the live check (every 15 s) saw Gmail's history id move on any
     mailbox change (muted senders send thousands of mails a week) and ran
     a full sync each time, re-reading hundreds of threads. 0.1.73: check
     every 30 s, change-driven Gmail sync at most every 3 min; with 0.1.65's
     "only changed threads" and 0.1.71's pacing that is a few requests a
     minute. Gmail's per-user quota (15,000 units/min) itself was fine;
     what tripped was the short-burst user rate limit, which Google keeps
     extending while calls keep coming.
     5 Oct 8:40 AM: console (12 h) shows only ~0.01/s of 429s overnight,
     no successful calls, so Dispatch was quiet. Each 429 is just one probe
     after a wait expired. Most likely a daily download (bandwidth) limit
     tripped by the 4 Oct bursts; Google says these can last hours. Held
     Gmail until 1:30 PM IST (no probes); check scheduled for then.
     RESOLVED 5 Oct 2:22 PM: first sync after the hold read 242 threads
     (208 new) with no refusal; full email returns HTML (24 KB); headless
     real build: Show HTML present and renders (red classification line,
     HDFC Bank logo image). 20+ min after: 0 refusals, change-driven syncs
     2–3 s each. (The Mac slept 1:04–2:19 PM, so the first try was 2:22.)
   - Pet mic: the pet's panel could not hear (its microphone gave silence,
     Whisper returned [BLANK_AUDIO]), and in the pet a spoken turn was
     sent straight away. Now the main window listens for the pet, what you
     say goes into the box (not sent), the button is "Speak (into the
     box)", and Whisper's noise markers are dropped. Checked in the Mac
     app: a sentence played aloud landed in the box. Accuracy through
     speakers into the laptop mic is rough ("Draff derivative on each
     same time" for "Draft a reply to Haneesh saying thanks"); the same
     audio sent directly was transcribed right, so it is the room, not
     the path. Try it with your own voice.

-4. **Pet chat (asked 4 Oct evening)**, 0.1.64:
   - Talk: End now puts what you were saying into the box (to edit or
     send), for both the browser's speech and the local speech server.
   - The New recording / Talk / Brief row is gone.
   - The box's "Ask about …" follows the item open in the main window
     (checked on the real build: switching email changed both "Looking
     at" and the box within ~1 s).
   - Record button in the chat's title bar; two tabs, Chat and Recording.
     Recording runs in the main window in the background (mic + call
     audio, voices told apart), the Recording tab shows the transcript
     live and has its own "Ask about this recording" box; Stop writes it
     up and shows the summary with "Open the notes". Checked in the Mac
     app: Record started a recording (in Meetings & notes) and caught two
     spoken lines on the mic. Then a full run in the Mac app (pet only,
     through accessibility, no clicks on your screen): Record → speech
     played by another app came in live as Them 1 / Them 2 in the
     Recording tab; asking "When is the renewal due and who sends the
     signed copy?" there answered "30 October … Ravi … by Friday" from the
     transcript; Stop wrote it up ("HDFC KT contract renewal: Priya and
     Ravi", speakers renamed Priya and Ravi) and the tab showed "Open the
     notes · 1 action". That test recording is deleted; your own 13:06
     recording ("Short voice note") is kept.

-3. **Asked 4 Oct (afternoon)**, done in 0.1.55–0.1.57:
   - GitHub → My pull requests (folder under the GitHub account): your
     open PRs, read live, 50 a page ("Older" for more). Checked: 80 of 80,
     same as `gh search prs --author @me --state open`.
   - Drag emails (one, or all picked) onto a Gmail label or Outlook folder
     in the left bar (synced folders and More folders): moved there, out of
     Waiting, Undo puts it back and takes the label off. MCP mail_move /
     mail_folders, ⌘J mail.move / mail.folders. Checked for real with a
     promo email: in the label, then back in the inbox without it. The
     mouse drag itself was tested in code, not by hand (you were using the
     screen).
   - One "New" for email and messages (0.1.61–0.1.63, asked 4 Oct): a
     single composer with Gmail · Outlook · Slack · Teams tabs (opens on
     the one you are looking at; an account picker appears only when a
     service has two). Email tabs: To/Cc, subject, editor. Slack/Teams:
     pick a person, write, Send. Checked on the real app's build in a
     browser: tabs switch, Outlook offers both accounts, typing "venk" in
     Slack lists the 3 Venkats, picking one enables Send (nothing sent).
     In Meetings & notes the button is New recording.
     Fixed in 0.1.60 (you found New Slack message did not work): Slack
     does not share emails with Dispatch (users:read.email was never
     granted), so "to an email" failed. Now you pick the person from your
     workspace (164 people) and it sends by their id. Reconnect Slack once
     to let emails work too. Not sent for real by me (it would message
     someone): yours to try.
   - Checked by you (4 Oct): mouse drag to a folder works; the 4 PM
     meeting popup worked; speaker labels per 12 s are fine for now.
   - One "New recording" everywhere (pet, menu bar, phone, n, ⌘J): no
     form, it starts at once. The write-up decides meeting or note, names
     it, and names the other side ("Them") when the conversation does.
     Speakers (0.1.58): told apart by voice. A voiceprint server on this
     Mac (3D-Speaker model via sherpa-onnx, 127.0.0.1:2023, starts at
     login; install with mac/voiceprint/install.sh) matches each 12 s piece
     to the voices already heard in that recording: on the mic the first
     voice is Me, others Speaker 2, 3; on the call Them 1, Them 2. The
     write-up turns them into names when the conversation says them.
     Checked through the app with two macOS voices: alternating sentences
     came out Them 1 / Them 2 / Them 1 / Them 2 (WAV) and Speaker 1 / 2
     (webm). Limits: one label per 12 s piece (two people inside one piece
     get one label); not yet tried with real human voices on a real call.
     End-to-end check through the installed app (0.1.59): a two-voice
     "call" (Priya / Ravi, said by two macOS voices) recorded with no
     questions came back titled "HDFC KT contract renewal call with Priya
     and Ravi", speakers named Priya and Ravi, owners and dates on both
     actions. A one-voice note to self came back as a note, filed under
     Notes (fixed in 0.1.59: the note/meeting choice was not being saved).
     With the voiceprint server stopped, transcription still works and
     lines keep Me / Them. Test recordings deleted; no tasks made.
     Note: the two older notes ("test", "Meeting · 4 Oct, 6:52 AM") are no
     longer in Dispatch; my clean-ups deleted only my own test ids, and
     the logs do not say what removed them (Delete in a note's page, with
     its confirmation, is the only way). Recovery tried: only fragments of
     their Inbox entries remain in the database file, not the notes
     themselves, so they cannot be brought back. Waiting on you: did you
     delete them?
   - Calendar: today's meetings from Outlook (both accounts, read on this
     Mac: 1 meeting today, "HDFC :: KT") and Google. The pet offers "Take
     notes" for the meeting starting (3 min before to 10 min after), with
     its title and attendees filled, once per meeting. Google: this Mac's
     Gmail account already lets Dispatch read its calendar (checked: read
     with no error, no Google meetings today); accounts connected elsewhere
     may need a reconnect (Dispatch now asks for read-only calendar). MCP
     calendar_today. Not yet seen live: the pet's offer at a real
     meeting's start (next one 4 PM IST today).

-2. **The pet is the assistant (asked 4 Oct)**, done in 0.1.49–0.1.51 (Mac app):
   Notes tab and dock Notes removed. The in-window chatbot is gone in the Mac
   app: clicking the pet, ⌘J, or menu bar "Ask Dispatch…" / "Talk to Dispatch"
   opens a chat beside the pet that sees the page open in Dispatch and runs
   its actions there (checked: it answered about the open email, and "Open
   the Sessions page" switched the main window). Its top row starts Meeting
   notes / Voice note / Talk / Brief (checked: Voice note opened the
   recorder). The web and phone keep the in-page assistant (no pet there).
   Not checked by me: talking to the pet with your own voice.

-1. **UI pass (asked 4 Oct)**, done in 0.1.43–0.1.44:
   Notes in the dock (after Inbox; opens Meetings & notes and a new note;
   the header mic is gone, n still works, the phone keeps More → notes);
   Today's brief in the left bar above Waiting on you, open by default
   (Close keeps it closed until the next launch); Focus beside the search
   box; the shortcut footer is gone, Preferences → Keyboard shortcuts lists
   them grouped (? still opens them); Connectors header → icon tabs (All,
   Gmail, Slack, Microsoft, GitHub, Notes; a Jira tab needs the Jira source, not built yet); the floating
   pet drags anywhere and has no background.
   Fixed: voice-note Stop did nothing with an empty note (now "Stop" ends it)
   and the write-up died if you left the page ("signal: killed"; it now runs
   on the server and the page picks it up). Assistant dictation in the Mac
   app: macOS refuses its speech service to this unsigned app
   ("service-not-allowed"), so voice now falls back to the local speech
   server (VoiceMode Whisper), started on this Mac on 4 Oct. Checked with a
   real audio file through the mic path: note transcribed and written up;
   assistant heard and sent the question. Signing the app (Developer ID)
   would let macOS's own speech service work too.

0. **Meetings & notes, like Granola (asked 3 Oct)**. Plan: docs/MEETINGS_PLAN.md.
   - M1 done (0.1.31): Inbox → Meetings & notes; mic button (or n) → Meeting
     or Voice note, template, attendees → live transcript (browser speech
     on device, or the local Whisper server in the Mac app), your notes, ⚑
     Action / Decision marks → Stop & write up (notes, summary, decisions,
     open questions, action items with owner/date) → Make tasks, Copy recap.
     Text only, sealed; audio never kept. MCP meeting_list/read/start/note/
     stop/tasks; ⌘J meeting.*. Phone: More → Take meeting notes / Voice note.
     Checked for real: a scripted infosec call written up in 17 s with the
     right owners and dates.
   - Speech to text: the speech server on this Mac (VoiceMode Whisper,
     port 2022) when running, private; otherwise the browser's / Apple's
     speech service, which receives the audio (the recorder says which, and
     macOS asks once, "Allow Dispatch to access speech recognition"). Fixed in
     0.1.39: the Mac app had no permission text, so listening was refused.
     The macOS prompt appeared on 3 Oct and was left for you to answer.
     Not yet tried with a real voice (needs you).
   - M3 done (0.1.38): live copilot. Preferences → AI → "Answers in
     meetings" → Open folder: drop policies/PDFs/Word/Markdown in
     ~/Library/Application Support/Dispatch/Knowledge. A question heard (or
     typed in Answers) → answer from those docs, past meetings and messages,
     with sources, beside your notes and in the floating pet; never invents a
     figure (no answer when the docs do not say). Checked for real: "What are
     your RTO and RPO" → "RTO 4 hours, RPO 15 minutes" from a sample DR
     policy in 12 s, shown in the recorder and the pet. A sample file
     "[Dispatch check] Sample DR policy.md" is in that folder: delete it when
     you add the real policies.
   - M2 part done (0.1.34–0.1.37): a Dispatch item in the macOS menu bar
     (Take meeting notes, Voice note, Today's brief, Ask, Open, Floating pet
     on/off; a red dot and timer while recording) and a floating pet on every
     Space, middle of the right edge at first, drag it anywhere; click → the
     same menu. Checked in the real app: menu items read, "Take meeting notes"
     and the pet's "Voice note" open the recorder. The pet is hidden from
     screen shares and screenshots on purpose (copilot answers will show there).
   - 0.1.41: Recap email (opens a new email with the recap to attendees
     with addresses; you check and send). Call detection: when the mic has
     been in use 10 s and Dispatch is not recording, the pet offers "In a
     call? Take notes" (checked: a 16 s mic open made the pet offer). Never
     records on its own.
   - 0.1.52–0.1.53: the call's own audio as "Them" (Mac app, macOS 14.2+):
     while a meeting is listening, what this Mac plays is tapped (Core Audio
     process tap, Dispatch itself excluded), cut into 12 s pieces and
     transcribed by the speech server on this Mac; only the text is kept, no
     file is written. Headphones are fine. The recorder shows "Hearing the
     call" (or "Call: nothing heard" with the setting to check). macOS asks
     once for "system audio" (allowed on this Mac on 4 Oct, along with the
     mic again after the rebuild). Checked for real: speech played by
     another app came out as three accurate "Them" lines (the renewal date
     and the Friday ask). Also fixed: the recorder no longer starts Apple's
     speech service (and its prompt) before learning the local one is
     running. Not checked: a real Zoom/Teams/Meet call.
   - Left: linking the calendar event (needs calendar permission, already
     waiting on your yes).
1. **Mobile app (usable from 0.1.21: phone layout + pairing)** connecting to the Dispatch server on the laptop or any
   server. Mobile-first, professional, intuitive. Open decisions: PWA vs
   native shell; how the phone reaches the server (pairing by QR with a
   device token; Tailscale or LAN, never open internet).
   - 0.1.32–0.1.33: Inbox and Tasks on the phone now open on their content
     (they showed only the folder list before), one back bar at a time, tab
     bar always visible. Checked: 8 phone steps (open, back, folders,
     meetings, voice note, tasks), no errors.
   - Still open: push notifications to a locked phone (needs HTTPS), a
     native shell (App Store) vs the installable web app, reaching the Mac
     away from home Wi-Fi (Tailscale).
2. **Centre assistant button**: done in 0.1.19 (tap opens, hold talks).
3. **Two-way voice assistant**: built in 0.1.19 (mic button: listens, answers
   aloud, listens again; "yes"/"no" to what is waiting). Checked with a
   simulated mic; not yet tried with a real microphone. Pairing a phone with the
   laptop is done in 0.1.21 (Preferences → Phone, scan the QR).

## Phase D (one inbox across everything)

- D3 calendar invites (Accept / Maybe / Decline, free or clash): not
  started; needs calendar write permission.
- D4 morning digest: done (0.1.22). Card at the top of the Inbox once a day; Dismiss, "Don't show this", or Preferences → General. MCP `inbox_digest`.
- D5 notification controls: done (0.1.23). Banners for new mail/chats; Preferences → Notifications: per account (Everything / Mentions, DMs and urgent / Nothing), people who always get through, quiet hours. ⌘J `notify.set`. Not done: replying from the banner itself (macOS banner actions), a per-channel mute menu (Mute already exists per sender/channel in the reader).

## Waiting on you

- One approved real Teams test (message with @mention and a reaction).
  Teams sending has never been tried for real.
- One approved real edit or delete of your own chat message.
- Reconnect Slack and each Microsoft account (Preferences → Connectors) for
  read sync in Slack channels and Teams, and for starting Teams chats.
- Teams channels need your Microsoft admin's approval.
- Claude Code needs `claude` run once to sign in again (its MCP access).

## Paused or limited (from earlier phases)

- Your own Slack status and Do Not Disturb; Teams presence (new permissions).
- Sending files to Teams (OneDrive permission).
- Unsubscribe is Gmail only. "Download all" works for Gmail and Outlook (0.1.176).
- Full mailbox download for offline search (deliberately reduced).
- Unread counts only for the 40 most recent chats; Slack list ~5 s cold.
- Starred Slack channels pinned to the top (Slack API limit).
- Untested for real: Outlook new email, an approved MCP send. "Restart &
  install": the install half is verified (0.1.24 downloaded, checked and
  swapped itself to 0.1.25 on disk, 3 Oct night); the restart half needs the
  real window (the screen was locked), same mechanism as the verified
  rename-relaunch.
- Phase E done in 0.1.24: E1 remind if no reply, E4 keyboard map (?), E5 focus mode, E6 phishing hints (0 of 82 real emails flagged; a fake lookalike is). Left: E2 rules as Gmail/Outlook filters (needs gmail.settings permission), E3 shared mailboxes.
- GitHub source: done in 0.1.26-0.1.28 (Markdown rendered in 0.1.28) (notifications as items, CLI sign-in or
  a token, reading marks read, done marks done when "Archive when done" is
  on, reply = PR/issue comment, MCP github_connect, ⌘J github.connect).
  Connected on this Mac as bhargavainfinity; 8 threads synced, all "you
  wrote last". Never posted a real comment (needs your yes). Checked for real on 3 Oct: the MCP tool over /mcp (with a temporary token, revoked after), the ⌘J action, reconnecting (no duplicate), and the live check (no over-syncing).
- Later: Slack Socket Mode, federation / control plane (ADR 014), Jira source.

## Done recently (0.1.18)

- Tasks: New task button with a searchable project picker.
- People moved into Admin (Access: Users, Teams; System: AI Providers,
  Server); old /people links open Admin.
- D1 people in search; "everything" results grouped Mail / Chats.
- D2 person page: "All with …", clickable names, Write to them.
- Tasks: description is a formatted (HTML) editor; selection redesigned
  (no boxes until "Select" or ⌘-click; a bar with Complete, Close, Cancel).
- Phone layout: bottom tab bar (Sessions, Inbox, centre Assistant, Tasks,
  More), full-screen assistant, installable (Add to Home Screen).
- Tasks: Undo / Redo (⌘Z, ⇧⌘Z, buttons by New task) for complete, close,
  reopen (row, menu, drawer, board drag, bulk) and for adding a task.
- Phone pairing (0.1.21): Preferences → Phone shows a QR; the phone opens it
  on the same Wi-Fi (or Tailscale) and is paired with its own token. Phones
  never reach terminals, MCP, updates, AI access or connecting accounts.
  Unpair or switch off any time. 0.1.25: new-message toasts inside the app on the phone (and anywhere system banners are off). Not done: true push to a locked phone (needs HTTPS to the Mac, e.g. Tailscale certs, or relaying through stage);
  a native app store build (it is an installable web app for now).
- 0.1.25: terminals close after 12 hours with no output and nobody watching (ROADMAP P1).
