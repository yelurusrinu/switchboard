# The pending page format

A session can keep long-lived notes beside its conversation, which jcode stores
as markdown under `~/.jcode/side_panel/<session-id>/`. The Manager shows those
pages in the session's details panel, and reads a tracker as a checklist:
groups, a tick per item, and the detail behind each one.

This file says how to write such a page so it is read exactly as intended. It is
worth reading if you are an agent maintaining one, or a person setting up a
convention for a project.

## The short version

````markdown
# Pending — HDFC

Owner shorthand: B = Bhargava, A = agent, RH = RippleHire.

## Open now
- [ ] Prod DRY RUN unexplained @B
      Windows 29 Aug 10:35 and 3 Sep 12:07; anything else was silently suppressed
- [ ] (waiting) Vendor NOC for RITM7481806 @Sid
- [ ] (blocked) Payload recovery — S3 is 403 for readonly-script-user

## Done
- [x] PR #350 `ignorePriorResult` flag — merged `280062d6`
````

Every part of that is ordinary markdown. It reads correctly in jcode, in an
editor, and on GitHub, which is the point: a format only the Manager understood
would be a format that rots the first time it is opened somewhere else.

## The rules

**A heading starts a group.** `##` or `###`, and a bold line on its own
(`**Done**`) counts too. The group's name is shown as written, so name it for
what a reader is looking for: "Open now", "Waiting on others", "Done".

**A task is a checkbox item.** `- [ ]` is outstanding, `- [x]` is finished. The
checkbox is the only thing that decides done or not done, so an item is never
misread because of a word inside it.

**`(waiting)` and `(blocked)` refine an unchecked item.** Written at the start,
after the checkbox. They separate "nobody has done this yet" from "this is with
someone else" and "this cannot proceed", which are three different things when
you are deciding what to pick up. The marker is not shown in the text.

**`@name` at the end names the owner.** Shown as a small tag beside the item
rather than inside the sentence.

**An indented line under an item is its detail.** Hidden behind "More" until
asked for, so the list stays scannable. Put the timestamps, the ticket numbers
and the reasoning here rather than in the headline.

**Prose under a heading stays prose.** A paragraph that is not a list item is
shown as the group's note and never counted or ticked. This is where standing
context belongs.

## What is inferred, and what is not

The state comes only from the checkbox, the `(waiting)`/`(blocked)` marker, a
table's state column, or the group heading. **It is never guessed from the item's
own wording.**

That was tried and it is not sound. An item reading `Fields absent by 4 Sep`
contains the word "sent" and was marked done; `Sid to send the screenshot` was
too, when it is plainly waiting on somebody. A tracker that reports open work as
finished is worse than one that reports nothing at all, because it is trusted.

So: say the state, do not imply it.

## Pages written before this existed

The Manager still reads them, and there is no need to rewrite a tracker that has
been maintained for weeks in order to be displayed. A page using tables is read
by its column headers:

````markdown
## Open now

| # | Item | Owner | State | Next action |
|---|---|---|---|---|
| 1 | Prod DRY RUN unexplained | B | not investigated | 29 Aug 10:35 |
````

The columns are found by name, not by position, because two tables on one page
rarely agree on their shape. `Item`, `Task` or `What` carries the headline;
`Owner`, `Who` or `Assignee` the owner; `State`, `Status` or `Waiting for` the
state. Anything left over becomes the detail.

Bare bullets work too, taking their state from the heading above them: a bullet
under "Done" is done.

Whatever is not recognised is kept and shown rather than dropped, so an
unfamiliar page loses nothing. The structured form above is simply the one that
needs no interpretation.

## Ticks are not controls

The Manager shows the state; it does not let you click it. These files belong to
the agent and are rewritten as the work moves, so a checkbox the user could tick
would be undone by the next turn. An affordance that lies about what it does is
worse than no affordance. To change a page, tell the agent.

The page as written is always one click away, under "Open full page", because a
reading of a document can be lossy and the original is the source of truth.
