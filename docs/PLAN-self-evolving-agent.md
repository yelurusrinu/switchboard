# Plan: a pet that evolves from how you work

Asked 24 Oct: "I want my agent to evolve itself based on my conversations in sessions, inbox
responses and every action I take in the app."

Status: DRAFT. Part 1 is a measured inventory. Part 2 is a proposal that depends on the
answers to the questions in Part 3. Nothing here is built yet.

## Part 1. Everything you do in the app

Counts are from your own installed app on 24 Oct (not a sample).

### A. Inbox (Gmail, Outlook, Slack, Teams, GitHub, Freshdesk)

| What you do | Recorded today? | Notes |
|---|---|---|
| Mark done / reopen | Yes (`inbox_activity`) | 1,177 done, 16 reopened. The strongest signal in the app. |
| Reply (typed, wand, assistant draft) | Yes, the fact of it (189) | The reply TEXT is not kept. Only that you replied, and how. |
| Forward | Yes (57) | |
| Snooze | Yes (32) | |
| Mute / leave out a sender | Yes (31) | |
| Hand over to an agent | Yes (40) | With which session. |
| Make a task | Yes (6) | |
| Mark read / unread | Yes (11) | |
| Open an item, and how long you stayed | Partly (`open`, `secondsOpen`) | Almost none stored, only kept when long. |
| "Why did you suggest that?" | Yes (28) | A direct signal that a suggestion was off. |
| Summary requested | Yes (6) | |
| Edit a drafted reply before sending | Partly | `learn` stores the before/after as style RULES you approve, not as raw examples. |
| Send a new email or message | No | Not logged as an action. |
| Move to folder, archive, star, trash, pin folder, unsubscribe | No | Done, but not recorded. |
| React on Slack, edit or delete a chat message | No | |
| Create or run a custom inbox action | No | |
| Sort or rename spaces and issues | No | |
| Search the inbox | No | What you look for is not kept. |

### B. Sessions (agents: jcode, Claude Code, Codex, Terminal)

| What you do | Recorded today? | Notes |
|---|---|---|
| Start a session (folder, runtime, first prompt) | Session list only | 127 sessions, about 342 MB of transcripts, held by the agents themselves. |
| Send a message to an agent | In the agent's own transcript | Not in Dispatch's own log. |
| Steer or queue a message | Same | |
| Approve or deny a tool the agent asks for | By the agent | Not in Dispatch. |
| Open, resume, close, archive, rename, group | Metadata only | |
| Use the wand in the message box | No | Not even that you used it. |
| Hand over from the Inbox | Yes (inbox side) | |
| Read what an agent answered | No | Whether you read it, acted on it, or told it it was wrong. |

### C. Tasks, calendar, meetings

| What you do | Recorded today? |
|---|---|
| Add, complete, reopen, close a task | The tasks themselves, not as behaviour |
| Plan my day (accept, drop, reorder) | The plan, not your edits to it |
| Join a meeting, record, stop, take notes | Meeting records, with transcripts and your notes |
| Ask about a recording | No |

### D. The pet itself

| What you do | Recorded today? |
|---|---|
| Ask a question | The chat history (kept so you can scroll back) |
| Approve, edit, skip a proposed action | State shown in the card, not kept as a learning signal |
| Approve a draft unchanged vs edit it first | No. This is the best "did the pet get it right" signal and it is lost. |
| Say "remember this" / forget a note | Yes (`pet_memory`, 0 notes today) |
| Morning briefing: read or ignore | Seen/not seen only |
| The Sent tab | Sends and hand overs (new, 0.1.170) |

### E. Everything else
Preferences, connector setup, notification settings, dictation, the wand, layout choices.
These are settings, not behaviour to learn from.

### What the inventory shows
1. The Inbox is well recorded. 1,593 actions, mostly "done".
2. Writing is barely recorded. We keep rules you approved, not what you actually write.
3. Sessions are the biggest source (342 MB) and the least connected. They live in the agents'
   transcripts and Dispatch does not read them for learning.
4. The best signal is missing: for every draft the pet makes, did you send it as is, edit it,
   or throw it away? That tells it directly how close it was.
5. Today the pet's memory is empty (0 notes) and the only learning path is you telling it.

## Part 2. Proposed plan (to be reshaped by your answers)

### Principle
The pet should get better by watching, but it should never change on its own in a way you
cannot see or undo. Everything it learns is a short, readable note you can read, edit, pin or
delete. Nothing learned becomes an order. Nothing secret is kept.

### Stage 1. Record the signals (no learning yet, safe)
One small event log of your own actions, with the same sealing as the Inbox:
- Add the missing actions in A to the existing activity log (send new, move/archive/trash,
  search, wand used, custom actions).
- Record, for every pet or wand draft: shown, sent unchanged, sent edited (and how much),
  discarded.
- Record, for every pet proposal: approved, edited, skipped.
- Record for sessions: that you sent a message (not the text), which pet or wand helped, and
  the outcome you gave (kept going, corrected it, closed it done).
Result: a measured picture of you, before any model touches it.

### Stage 2. Reflect (the pet learns, you see it)
A scheduled reflection (once a day, quiet hours, like the morning briefing):
- Reads the new events and a few of your sent messages and session turns, in a bounded window.
- Proposes at most a few notes ("Closes Freshdesk digests without reading", "Replies to Usha
  in two lines, no greeting", "Wants infosec questions sent to the OB agent").
- Each is a card in the pet: Keep, Edit, Not true. Kept notes go into the existing pet memory.
- The pet also keeps a short description of its own character that moves slowly.

### Stage 3. Use it
- Drafts and the wand copy your voice from notes plus a few real examples of your sent mail.
- Triage and "what needs me" use your done/snooze/hand over habits.
- The pet picks the right agent by remembering who handled similar work.

### Stage 4. Act ahead of you (only after Stages 1 to 3 work)
- Prepare drafts and hand overs ready for one tap, based on what you usually do.
- Later, and only with your decision: code-change branches and pull requests.

### Safeguards (apply to every stage)
- Sealed at rest, on your Mac only, never in the shared server's database.
- A "what the pet has learned about me" screen, with delete and "forget everything".
- Secrets, passwords, and anything marked private are never stored.
- A per-account "no AI" switch is respected, as it is for drafting today.
- Each stage is shipped and checked on a copy of your real data before the next starts.
- A way to measure it: a weekly number such as "drafts sent unchanged", so we can see if the
  pet is actually getting better and not just changing.

## Part 3. Questions
See the end of the chat message that introduced this file. Answers will be written back here.
