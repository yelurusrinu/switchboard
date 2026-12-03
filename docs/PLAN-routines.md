# Routines on an Inbox group, and the pet watching for pending actions

Status: first version BUILT (25-26 Oct 2026, PENDING -112). Answers given: drafts only, in the group and a library, quiet. Defaults chosen: the agent is a session you pick (messaged each time), first mail in a thread only. Part A (what belongs in a group, ask why on a move) is built and released
(PENDING -109). Parts B and C below need decisions from the user before building.

## What was asked

B. A routine on a group of the Inbox. Example: when a new email arrives under "Onboarding follow-ups", analyse
   it automatically and create a draft using the "OB - Data" agent. The pet shows a notification when a routine
   fires and a message when it is done ("draft created").
C. The pet keeps checking sessions for drafts or other pending actions, and asks whether to act on them.

## What already exists and can be reused

- Groups and sub-groups (spaces and issues), with the person's own definitions and lessons (migration 41).
- Hand-over: send an email to a named agent session or start a new one (`inbox.handover`, `session_send`).
- The pet's Sent tab: follows what was sent to an agent, whether it answered or is waiting (`pet_sent`).
- The Ask card: when an agent finishes a turn with a question, the pet shows it (`petasks.go`).
- Drafts: an agent can save a Gmail draft (`inbox_reply_draft`); the Drafts view reads them live from Gmail.
- The pet's approval flow: nothing is sent or changed without an approval card.

## Proposed model

A routine is: WHEN (a new email lands in group X, optionally sub-group Y) -> DO (give it to agent A with
instruction T) -> RESULT (what to expect: a draft, a summary, a task) -> TELL ME (notify at start, at end, or
only when it needs me).

Safety rules that would hold for every routine:
1. A routine can only create drafts, notes, tasks or summaries. It can never send. Sending stays a person's click.
2. Runs one at a time per agent, and at most N per hour (a flood of mail must not start 40 sessions).
3. Each run is recorded (what triggered it, the session, the result) and can be undone or deleted.
4. A routine can be paused with one click, and pauses itself after repeated failures.
5. Mail from accounts with AI turned off never triggers one.

## Where it lives (UX options, for the user to choose)

1. In the group itself (recommended): the group's chip and the map node get a small "Routine" button. Clicking
   opens a short form (When / Do / Tell me). Routines are discovered where the mail is, and the group list in
   Preferences -> Groups shows which groups have one.
2. A "Routines" library under Preferences or the left rail: a list of all routines with last run, pause, edit,
   and ready-made templates ("Draft a reply with agent X", "Summarise and file", "Make a task").
3. Both: create from the group, manage everything in the library.

Recommendation: 3, but ship (1) first with a single template, "Analyse and draft with agent <pick>".

## The pet's part

- Routine starts: a small notice from the pet ("Onboarding follow-ups: working on Mamta's mail with OB - Data").
- Routine done: "Draft ready: Re: Onboarding Kit Not approved" with Open draft / Dismiss. A draft is only ever
  opened, never sent, from here.
- Routine needs me / failed: the same card style as the Ask card, with the reason.
- Quiet by default: one notice per batch, not per mail, and none during focus mode.

## Part C: the pet checking sessions

Status: check 2 below is BUILT (0.1.185, "Draft ready", see PENDING -111). Checks 1 and 3 are not.

There is no flag in jcode for "this session has something for the user". What exists: a turn ended, the last
message, and (for drafts) Gmail's own Drafts list. Proposed checks, every few minutes while the app is open:
1. A session finished a turn and its last message offers a draft, a choice, or a question (extends the Ask card).
2. A new Gmail draft appeared that the user did not write (created by an agent session): show "Draft ready".
3. A session has been waiting on the user for more than a set time: nudge once, not repeatedly.
The pet asks "Want to act on it?" with the same one-tap choices as today. Nothing is done without a tap.
Limit: tool permission prompts inside a session are not visible to this check (known gap in the Ask card).

## Questions for the user (blocking for part B and C)

1. Where should routines live: in the group, a library, or both (recommended)?
2. Should a routine ever be allowed to SEND, or drafts only (recommended: drafts only)?
3. Which agent is "OB - Data": a saved session to message, or a new session started each time from a template?
4. How loud: notify at start AND end, or only at end and on problems?
5. Should a routine re-run when a thread gets a new message, or only for the first mail in it?
