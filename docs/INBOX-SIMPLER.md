# A simpler Inbox

Asked 14 Nov: a first-time user finds the app too complex. Study how mail clients are laid out, and design a simpler Inbox.

This is a proposal. Nothing in it is built yet except what the last section lists as done.

## What I looked at, and how far to trust it

Gmail, Outlook, Apple Mail, Superhuman, HEY, Spark, Shortwave, Missive, Front. Four web searches in one turn, so this is a survey and not a teardown.

- Strong: Gmail, Outlook, HEY, Superhuman (several independent pages each).
- Thin: Apple Mail (one line about its categories), Front and Missive (only how reviewers describe them: shared team inboxes), Shortwave (one description).
- Biased: many of the pages are written by competing products (Agentys, AI Emaily, Superhuman's own blog). I used them for what a product does, not for who is better.
- Not done: I did not open any of these apps myself, so nothing here is about how they feel to use.

## What the mail clients agree on

1. **Sort mail into very few lanes, and show one by default.**
   Gmail has five tabs (Primary, Social, Promotions, Updates, Forums). Outlook has two (Focused, Other). Spark has three (Personal, Notifications, Newsletters). HEY has three (Imbox, Feed, Paper Trail). Superhuman uses 3 to 7 splits. The newest and most liked are the smallest: two or three.
   Dispatch has four tabs (All, You, Mentions, Other) on top of six views in the left bar.

2. **One plain list, few buttons.**
   Superhuman's layout is described as one list of conversations, few buttons, no ads, and its speed as a design problem of removing small decisions. Dispatch's reader header alone has nine actions.

3. **Hide, do not delete.**
   Outlook says nothing is deleted, the rest sits in Other. HEY moves mail "out of sight until you want to see it". The risk is real: people complain that important mail hides in Other. So the hidden lane needs a visible count and an easy way to say "this one belongs up front".

4. **Teach in steps, not all at once.**
   HEY's own reviewers say the meaning of Feed and Paper Trail "isn't immediately obvious" and that the menu shows every feature at once. One wished it taught the Screener first and the rest as they arrive. This is the same complaint as "too complex on first login".

5. **Let people choose density and reading position.**
   Outlook offers Compact, Cozy and Roomy rows, and the reading pane on the right, at the bottom, full screen or in its own window. Dispatch has one row height (I found no density setting in the code) and a fixed list-beside-reader layout. This one I would leave for later: it adds a setting, and the aim is fewer.

6. **Team inboxes are a different product.**
   Missive and Front are built around several people on one inbox (assigning, SLAs). Spark and Superhuman are built around one person. Dispatch is one person's inbox plus agents. It should copy the personal ones.

## What Dispatch looks like today

From the code, and from screenshots of the real data at 390, 820 and 1280 wide:

- Left bar, all open at once: Bookmarked, My views, Inbox (6 views), Meeting notes, Tasks (5 rows, which is also the Tasks tab in the dock), source chips, then every account and folder. About 45 controls. The dock under it has 5 icons with no words.
- List header: title, count, a 3-way layout switch, New, Undo, Redo, Sync. Then four tabs, search, filter help and Focus. About 14 controls before the first message.
- Reader header: Mute, Star, Archive, Delete, Done, Snooze, Make a task, Agent, and "All with <person>". Nine.
- Phone, 390 wide: the title is cut to "Waitin...", the count wraps over two lines, and 7 controls share the header.
- First launch used to land on Sessions (fixed: it now opens on the Inbox). On a database with no accounts the Inbox page is a list of nine "Connect" cards.

The numbers are a rough count: I could not confirm my measurement was taken with a message open, so treat them as the right size, not exact.

## The proposal: Simple by default, Everything one tap away

Principle: a new person sees only the question "what needs me?", and every other feature is still there, found on purpose.

### Left bar (4 rows, not ~45)

```
Waiting on you        263
Later                  (snoozed)
Waiting on others     344
Done
More                  v   (Drafts, Saved, Bookmarked, My views, Meeting notes, Accounts and folders, Sources)
```

Tasks leave this bar (they are a dock area already). The dock gets words under the icons on a wide screen: Inbox, Agents, Tasks, Library.

### List header (one line)

```
Waiting on you  263        [For you] [Other 92]        + New    ...
[ Search                                              ]
```

- Two tabs, like Outlook: **For you** (you were named, a person wrote to you, or it is urgent) and **Other**. "You" and "Mentions" become one. "All" is a setting, not a tab.
- `...` holds layout, Undo, Redo, Sync, Focus and filter help.
- The Other tab always shows its count. **New, to build:** a one-tap "Always show this sender in For you" on a row in Other (today there is nothing like it in the list: a "VIP" exists, but it only decides who sends a notification). That is what answers the "important mail hid in Other" complaint, so Other must not ship without it.
- Today's split is by rule, not by learning: **You** is mail addressed to you, **Mentions** is mail that names you further down, **Other** is everything else, with kind chips inside it (lists, automated, announcements). So "For you" is You plus Mentions, and Other keeps its chips.

### Reader (three actions, plus More)

```
Reply        Done        Hand to agent        ...
```

Reply, Done and Hand to agent are what Dispatch is for. Snooze, Task, Star, Archive, Delete, Mute and "All with" go under `...`. Keyboard shortcuts do not change.

### A guide that teaches in steps

Four cards, one at a time, each pointing at the real control (not a slideshow):
1. "This is what needs you." (the list)
2. "Press Done or Reply, then the next one opens." (the reader)
3. "Hand it to an agent." (the third action)
4. "Everything else is under More."
Each card shows once, can be skipped, and Help reopens them.

### Small screens

- One column. Header is one line: back arrow, title, count on the same line (it wraps today), `...`.
- Rows get a tap target of 44 px and two lines of text, not three.
- Reader actions become a bottom bar (Reply, Done, Agent, More) within thumb reach.
- Tablet (820): the left bar collapses to a thin strip that opens over the list, instead of sharing the width and squeezing the brief title into five lines.

### Keep, do not cut

Nothing is removed. Every view, tab and action stays, one tap further away. A "Show everything" switch in Preferences brings back today's layout for anyone who wants it.

## Open decisions (they change what gets built)

1. Simple as the default for everyone, or only for a first-time user? (Recommended: for everyone, with the switch.)
2. Two tabs (For you / Other), as Outlook has, or three (For you / Notifications / Newsletters), as Spark has? Dispatch's Other already holds both kinds as chips. (Recommended: two, with the chips kept.)
3. Words under the dock icons: always, or only on a wide screen? (Recommended: wide screens.)

## Where the rest of the 14 Nov request stands

- Done and committed: Inbox before Agents (dock, phone bar, first launch); icon and title on one row everywhere.
- Gmail signature: feasible. The connected Gmail account already allows reading it (the send-as list answered, with a 480-character signature) and Dispatch has a signature box, empty on all three accounts. Not built.
- Inbox guide: designed above. Not built.
- Small screens: designed above. Not built.
