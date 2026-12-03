# WhatsApp in the Inbox (read only)

Asked 5 Nov. Route A of three: WhatsApp Web in a window of the Mac app. Personal number, so the rule is: nothing that
could put it at risk.

## The rule

Dispatch does only what a person looking at the window does. It never sends, reacts, types, forwards or deletes, and the
page is not driven in the background. **One exception, added 19 Nov, only when the person presses "Load older messages" on
a chat they picked:** it opens that chat (a click on its name in the list) and scrolls the conversation up, a step every 2 to
4 seconds, until the date they chose, the start of the chat, 120 steps or 10 minutes, whichever is first. They can stop it
at any time. Opening a chat marks it read in WhatsApp, as opening it yourself does, and the button says so. WhatsApp may not
like automated scrolling on a personal number: that risk is the person's to take, so it is never automatic.

This exception is its own script (`mac/whatsapp/loader.js`) so the reader, which runs all the time, stays look-only.
`web/src/lib/whatsappLoader.test.ts` fails if the loader does anything beyond clicking a chat title in the list and
scrolling the open chat to its top. Each request is recorded in the audit trail (area whatsapp, action load-older). WhatsApp sees a normal WhatsApp Web session that the person
signed in to themselves, on a browser engine it accepts (WebKit, as Safari is).

This is enforced, not promised:

- `mac/whatsapp/reader.js` runs in its own script world and only returns text. `web/src/lib/whatsappReader.test.ts`
  scans it and fails on any click, focus, scroll, key or input event, network call, timer, storage write or eval.
- The backend has no function that sends to WhatsApp. Answering an item is refused with a plain message
  (`api/inbox.go`, `whatsappReadOnly`), and the page shows no composer.
- The page can ask the window for six things only: show, start, stop, forget, load older messages (one picked chat) and stop that
  (`web/src/lib/whatsappBridge.ts`).

## What is kept

Only chats the person picks. The names of the chats seen are kept (so they can be picked); no text is kept for any
other chat, and that is checked at the write, not by a clean-up afterwards (`store/whatsapp_test.go`). Text is sealed
at rest. Disconnecting deletes all of it and signs the window out.

For a picked chat: the latest line from the list, who wrote it, unread count, and the messages that were on screen while
the person had that chat open. WhatsApp's own history is longer: the conversation says "this is what Dispatch saw".

## How it works

1. Connect (Preferences → Connectors → WhatsApp) records the connection and shows the window. The person scans the QR
   code with their phone, once. The sign-in lives in a data store of its own, so it survives restarts.
2. The Mac app reads the page every 5 s while the window is on screen, every 20 s when not, and posts only when
   the text changed (a heartbeat every 60 s). Only to this Mac's own server, and the server refuses a post from
   anywhere else.
3. The person picks chats in the connector. Each picked chat is an Inbox item (`whatsapp-<hash>`), waiting on you when
   someone else spoke last, done when you did (the ticks on the latest line), back when a new line arrives.

## What I measured (not assumed)

- WhatsApp Web refuses a plain WKWebView ("works with Safari 15+"). With the Safari version token it loads. The window
  sets it.
- The real sign-in page is read as `qr` (checked against the live page; my first guesses for the QR markup were wrong and
  would have shown "loading" for ever).
- WebKit throttles a hidden page's timers to about 1 in 10 and sets `visibilityState` to hidden whatever the window state
  (off screen, ordered out, minimised, alpha 0) and whatever the process-suppression preference. So a window nobody can
  see sees new messages late. The reader runs from Swift on a timer instead, which is not throttled, so reading does not
  depend on the page's own timers; WhatsApp's own page may still be slow to receive a message while hidden.

## Checked on the real thing (0.1.223)

The shipped `WhatsAppWindow` class, compiled into a small app bundle that carries the reader, run against live
WhatsApp Web and a real Dispatch server on a copy of the real database: it shows the window, reads "loading" then "qr"
and posts it (the server's state endpoint then says "qr"), stops, starts quietly (as after a restart), forgets. Against
a server that refuses the first two posts with 500 and then accepts, the same look is posted again until accepted; with no
server it keeps running and posts once one is there. The connector card was read in real Chrome from the built bundle
on the copied data (icon, account line, status words, picker). The resume-at-launch decision was run on the real
server's own `/inbox/state` answer.

## The reader against WhatsApp's own code (0.1.224)

`docs/WHATSAPP-REAL-MARKUP.md`: the chat list and message components were read from WhatsApp Web's shipped source, and the
reader's first version was compared with them. It was wrong in three ways that would have shown only after sign-in: your own
last line (the tick markers are `wds-ic-read`, `wds-ic-delivered`, `ic-schedule`, not the `msg-*` icons I used) so a chat you
had answered stayed "waiting on you"; the group sender (the author and its ":" are separate elements) so the sender was lost;
and an unsent draft or a "typing..." line was taken as the latest message. It also did not know the "Unread" dot or "999+".
All fixed, with 47 reader tests (mutation-checked), and the shipped reader was run in real WebKit on a page of that markup.

## NOT checked (needs a signed-in WhatsApp)

Everything that appears only after sign-in: the chat list's real markup (the selectors for names, previews, ticks and
unread badges are written from how WhatsApp Web is laid out and tested on a page built that way, not on the real
thing), the open conversation's markup, and whether a hidden window keeps receiving messages. If WhatsApp changes its page
the reader finds no rows: the connector then says "signed in, but could not read the chat list" instead of claiming to
read. Seeing it work needs the person to sign in once.

## Not done

- Replying from Dispatch. On purpose.
- Media, reactions and replies-to.
- History older than what was on screen is only loaded when asked (Load older messages), never by itself.
- Hosted/shared server: your chats stay on your Mac.
- Another Mac or the phone app: the window is on this Mac.

## Parked: an agent that adjusts the page reading (asked 20 Nov, plan written 21 Nov, NOT started)

**Why.** The reader and the loader are fixed code against a page WhatsApp changes without notice. In one week the same few
things went wrong in turn: the chat name (the header's first title is the member list), the scroll box (a short chat does not
overflow), "Loading..." taken as a message, a reply stored as the replier saying the quote, a file with no text dropped, a
photo with no readable preview, and a UTC date comparison that doubled the last message. Each was found by looking at the live
page by hand and fixed by a release. The ask: let an agent do that looking and adjusting when something stops working.

**What stays fixed (not the agent's to change).** The rules in "The rule" above. The reader only looks, the loader only presses a
chat row and scrolls, nothing is sent, nothing is kept for a chat that was not picked, every request is audited. The agent changes
only the page-reading scripts, never these rules, the server, or what is stored.

**The shape.**
1. **A detector, not a guess.** The server already knows when reading has gone wrong: `ready` with 0 rows, an open chat read as 0
   messages, "noread", "noscroll", an open chat whose name was not found, a file or photo marker with no content. Each is a
   health signal the Mac app can raise ("WhatsApp reading looks broken: <which>").
2. **A probe the agent can run.** The dev loop already exists (`~/.jcode-manager/dev/`, `wa-probe.js`): the agent runs a
   structure-only probe on the live page (tags, roles, test ids, lengths, no message text) and gets JSON back.
3. **A proposed change, not an applied one.** The agent edits a copy of `reader.js` or `loader.js` in the dev folder, which hot-loads
   into the window. The repo's own tests run against it (the forbidden-pattern scan, the live-page fixture, the fixtures from the
   probe). Only if they pass is it shown as a diff to the person: "Reading looked broken because <x>. Proposed change: <diff>.
   Tests: 101 passed." The person accepts or discards.
4. **Accepted means released.** An accepted change is committed and goes out through the normal release, so every Mac gets the
   same reviewed script. Nothing the agent writes runs on a Mac without that step. (Until then it runs only in the dev loop on the
   Mac where it was proposed.)

**What it must never do.** Send, react, type, forward or delete in WhatsApp. Open chats other than the one the person asked
for. Loosen a test to make a change pass (the forbidden-pattern scan and the loader's safety test are read-only to it). Read
message text beyond what the reader already reads. Run without the person starting it.

**Decisions needed before building** (none made):
- Who starts it: only the person ("Reading looks broken. Fix it?"), or automatically when the detector trips? Recommended: the person.
- Which agent runtime: a jcode session started from Dispatch (the "Hand to agent" path), with a fixed brief and these limits.
- Where the diff is reviewed: an Inbox item "WhatsApp reading needs a fix" with the diff and the test result.
- Whether a Mac without the dev loop enabled may take an accepted fix without a release (recommended: no).

**First step if go-ahead.** Add the health signals and the Inbox item with no agent at all: that alone replaces "the person
notices, tells me, I probe" with "Dispatch says what looks broken". The agent is then the step that proposes the diff.
