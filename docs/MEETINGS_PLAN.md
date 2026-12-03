# Meetings: notes, summaries, action items and a live copilot

Asked 3 Oct 2026: record a note or a live meeting, summarise it, make action
items (like Granola), reachable from anywhere on the Mac (a floating pet or a
menu-bar icon), kept in the Inbox, and later listening to the meeting and
suggesting answers from what Dispatch already knows ("what is our RTO / RPO?"
→ the answer from our policies, in the pet). Same features on the phone.

## What the good apps do (research, Oct 2026)

| App | What to take | What to avoid |
| --- | --- | --- |
| Granola | No bot: listens to the Mac's own audio. You type a few bullets, it "enhances" them with the transcript. Templates ("recipes": 1:1, client call, standup). Ask questions across all meetings; MCP access. Keeps text, not audio. | Action items don't go anywhere (copy by hand). History limits. |
| Otter | Live transcript on screen; speaker names that learn; ask any past meeting. | Bot in the call by default. |
| Fireflies | "Live Assist": answers from your own knowledge base during the call. | Visible bot. |
| Cluely | Translucent overlay only you see, hidden from screen shares; suggests what to say. | 4–7 s per answer, only when asked, generic answers, ethics. |
| Fathom / Krisp | Recap email drafted at the end. | |

Dispatch's edge: it already has your mail, chats, tasks, people and agents. A
meeting becomes one more conversation in the Inbox, action items become real
tasks, a follow-up email is one click, and live answers can come from your own
mail, docs and policies, not the internet.

## Feature set

**Capture**
- Start from anywhere: menu-bar icon (● when recording), the floating pet, ⌘J
  "take notes", a global shortcut, the phone's centre button (hold).
- No bot. On the Mac: your microphone (Me) and what the Mac plays (Them) as
  two tracks, so "who said it" is right without guessing.
- Notices a call starting (Zoom, Teams, Meet in a browser, Slack huddle uses the
  mic) and offers "Take notes?". Never records without a press.
- Linked to the calendar event: title, attendees, agenda come from it.
- Quick voice note: the same thing for a thought on the move (one track).
- Text only is kept, never audio (as Granola): less to leak, less to store.
- Transcribed on the device (Apple's speech engine on the Mac, the browser's
  on the phone). Nothing leaves the device to transcribe.

**During**
- A small live pane: running transcript, your notes beside it (type bullets),
  mark a moment ("⚑ action", "⚑ decision") with one key.
- Pause / resume / stop; a timer; a red dot in the menu bar the whole time.

**After (seconds after Stop)**
- Notes: your bullets expanded with the transcript (Granola's "enhance").
- Summary, decisions, open questions, action items (owner, due date).
- Action items → tasks in one click (yours "needs you", others "waiting on").
- Draft a recap email to the attendees (Gmail / Outlook), held for approval.
- Templates: General, 1:1, Client call, Standup, Interview, Sales; your own.
- The meeting is an Inbox item (source Meetings): searchable, snoozable, hand
  over to an agent, link to the person pages of everyone who attended.
- Ask across meetings: "what did HDFC say about TAT last month?" (assistant,
  MCP `meeting_search`).

**Live copilot (later phase)**
- Listens to Them for questions ("what is your RTO and RPO?").
- Looks in what Dispatch has: policies and docs you add (a Knowledge folder),
  past meetings, mail, chats, tasks.
- The pet says it quietly: a short answer with where it came from; tap to
  copy, expand, or "not now". Never speaks aloud, never sends anything.
- The floating panel is hidden from screen shares and recordings.

**Phone**
- Same Meetings list in the Inbox, same note page.
- Record: the centre button's long press → "Voice note / Meeting". The phone
  hears the room through its mic (one track; for calls on the phone itself
  iOS does not allow listening to the other side).
- Live answers appear as a banner on the note page.

**Privacy**
- Consent line at Start ("Let people know you are taking notes"); a setting to
  post a one-line notice in the meeting chat.
- Per-meeting "no AI" switch; retention follows Preferences → Privacy.
- Every action is an MCP tool and a ⌘J action.

## UI

- **Menu-bar icon**: Dispatch mark; click → small menu: Take notes · Voice note
  · Ask · open Dispatch. Recording: red dot + timer; click → Stop / Pause /
  Open notes.
- **Floating pet** (the existing pet, outside the window): sits at a screen
  edge, drag anywhere, all Spaces, never takes focus. Click = start/stop; it
  shows a speech bubble for suggestions and "Notes ready".
- **Live pane**: a narrow floating panel (pinned beside the call): transcript
  above, your notes below, ⚑ buttons, Stop.
- **Meeting page** (in the Inbox reader): title, time, attendees; tabs Notes ·
  Transcript · Actions; buttons Make tasks · Draft recap · Ask.

## Phases

- **M1**: meetings in the Inbox: store, note page, transcript in by API,
  summarise + action items + tasks, recap draft, phone/web recording (mic, on-device
  browser speech), MCP + ⌘J.
- **M2 (Mac)**: menu-bar icon, floating pet panel, Me/Them capture (Core Audio
  tap + mic), Apple on-device transcription, call detection, calendar link.
  Status (0.1.53): all done except the calendar link; Them is a global
  process tap (Dispatch excluded) transcribed by the local Whisper server.
- **M3 (copilot)**: Knowledge folder (policies, docs), question detection,
  retrieval across Dispatch, pet bubble, hidden from screen share.
- **M4**: templates of your own, speaker names, ask across meetings, recap
  sending rules.
