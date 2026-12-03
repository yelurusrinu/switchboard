# Custom Views: an Inbox shaped by who you are

Asked 5 Nov: "creating custom views. Today's brief is also a custom view, but might not be useful for all personas. A sales person wants a CRM view of emails, messages, meeting records and meeting prep. A job seeker needs a different one. Views are created only by talking to an agent. A view is a shareable doc we already have. If I make a doc with an agent, I should be able to pin it to the Inbox, and Refresh should regenerate it with new data."

Status: design only. The collapsible left bar (Inbox and Tasks groups) shipped first because it makes room for this.

## 1. The idea in one paragraph

A **View** is a Doc plus a **recipe**. The Doc is what you see (versioned, shareable, already built). The recipe is what made it: the plain-language brief the person agreed with an agent, the sources it reads, and how fresh it should be. **Pin** puts it in the left bar under Views. **Refresh** runs the recipe again and saves a new version of the same Doc. Sharing a view shares the recipe, so the person who receives it gets the same view built from THEIR mail, chat and meetings, not a copy of yours.

Today's brief becomes the first view, on by default, removable. Nothing else about it changes.

## 2. Who needs what (personas)

The test for each: what do they open the app to decide, and which sources does that decision cross? Dispatch already holds all of these in one place (Gmail and Outlook, Slack and Teams, GitHub, tickets, meeting recordings and notes, calendar, tasks, agents), which no mail client and no CRM does.

| Persona | The question they open the app with | The view | Sources it crosses |
|---|---|---|---|
| Sales rep / founder selling | Who needs me today, and what do I say? | **Pipeline lens**: one block per account: last touch, what they asked, who owes whom a reply, next step, meeting prep | mail, Slack, meetings, calendar, tasks |
| Job seeker | Where does each application stand? | **Search board**: roles by stage, recruiter replies waiting, interviews this week with prep, follow-ups due in 5 days | mail, calendar, tasks |
| Recruiter | Who is stuck in my funnel? | **Candidates by stage**, no-reply for N days, interviews to schedule | mail, calendar, tickets |
| Engineering manager | What is blocked and who is waiting on me? | **Review queue**: PRs waiting on me, incidents, reports' 1:1 topics | GitHub, Slack, meetings, tasks |
| Support lead | What is about to breach? | **Escalations**: tickets by age and customer, repeat contacts | tickets, mail, Slack |
| Customer success | Which accounts are quiet or at risk? | **Account health**: last contact, open asks, renewal date, sentiment shifts | mail, meetings, tickets |
| Executive / chief of staff | What needs a decision, what is on fire? | **Decisions and delegations**: asks of me, what I delegated and its status, tomorrow's meetings | mail, Slack, calendar, agents |
| Consultant / agency | What do I owe each client? | **Per client**: deliverables due, unanswered asks, hours-worthy threads | mail, Slack, meetings, docs |
| Investor / BD | Who did I promise an intro or a reply? | **Promises and intros**: what I said I would do, to whom, since when | mail, meetings |
| Student / researcher | What is due and what did I read? | **Deadlines and reading**: course mail, due dates, notes | mail, calendar, tasks |

The same shape repeats: a **list of things grouped by an entity** (account, role, client, project, person), a **staleness signal** (no reply in N days, due soon), a **next step**, and **prep for the next meeting**. That repetition is the product: one engine, many personas, and the persona is chosen by conversation, not by a settings screen.

## 3. What exists in the market (so we copy what works and avoid what failed)

- **Inbox splits and smart views.** Shortwave describes splits as inbox views powered by search queries, filled by AI labels. Superhuman has split inboxes and CRM integrations (HubSpot, Salesforce, Pipedrive). Notion Mail had custom Views. These are all filters on MAIL. None crosses chat, meetings and tickets, and the person builds them from a settings form.
- **Notion Mail is closing** (announced for 22 September) and its custom views and auto-label rules did not transfer anywhere. Lesson: a view that lives only inside a product is a trap. Ours is a Doc: exportable as markdown or HTML, versioned, and the recipe is plain text.
- **AI-native CRMs** (Day.ai, Attio, Folk, Clarify, Lightfield) capture email, calendar and meetings automatically, so nobody types records. Day.ai builds a context graph from them and its answers cite the call or message behind them. They are a second place to go. Our advantage is that the view lives where the work already arrives and the same screen can act (reply, snooze, hand to an agent). We should copy "answers cite their source".
- **Claude live artifacts** (Cowork, April 2026, and artifacts that call MCP connectors per view since July) are the closest model: dashboards that refresh when opened, saved with version history. Two design choices to copy: the viewer's OWN connectors supply the data, so a viewer only sees what they may see, and live data is not shared through a public link. Their limit is that the page is one static HTML file with no backend. Ours can be better: part of a view can be real native lists, not generated HTML.

What nobody does well, and where Dispatch can be first: **a persona-specific workspace built by conversation, across mail, chat, meetings and tickets, that is a portable document you can hand to a colleague and that runs on their data.**

## 4. The architecture

### 4.1 View = Doc + Recipe

```
doc          the rendered result (existing: versions, html or markdown, share link)
recipe       { brief: the agreed prompt, in plain text
               sources: which tools it may read (inbox, calendar, meetings, tasks, github, tickets)
               blocks: the sections, each "query" or "agent" (see 4.2)
               freshness: manual | on open if older than N | scheduled | when something new arrives
               owner agent: the session that refreshes it }
pin          { where: left bar > Views, order, icon }
```

Pinning is one action on a Doc ("Pin to Inbox"). Refresh runs the recipe with READ tools only (it never sends, posts or changes a message) and saves a new version with the same doc id. The old version stays, so a bad refresh is one click to undo.

### 4.2 Two kinds of block, because most of a CRM view is not AI

- **Query block**: a saved filter in the search box's language (`from:acme.com`, `in:#deals`, `is:unread`), grouped by something (sender domain, group, label, person), rendered NATIVELY as real rows. It is instant, free, always current, and every row has the usual actions and opens the real message. This is the same filter language routines now use, so "save this search as a view block" and "make a routine for this view" are the same filter.
- **Agent block**: text the agent writes from the query results (a summary of an account, what to say next, meeting prep). It costs tokens, so it is cached and only regenerated when its inputs changed (a hash of the rows it saw). If nothing changed the refresh says "nothing new since 9:02" and spends nothing.

A view is a stack of blocks. A Pipeline lens is query blocks (accounts and their threads) with an agent block per account for the next step. This is what makes it fast, cheap and trustworthy.

### 4.3 Sharing recipes, not data

- A shared view is the doc snapshot PLUS the recipe. The receiver sees a preview, then **"Run on my data"**. Their refresh reads their own sources. They see a screen first that says exactly what it will read ("your Gmail from the last 30 days, your calendar, your meetings") and can edit the brief before the first run.
- Never shares: the sender's messages. A snapshot shared as a doc shows what the sender chose to share, marked as a snapshot.
- Same server, same people: an in-app share link. Different people: export the recipe as a file, import it in another Dispatch.

### 4.4 Building by conversation only

- The builder is an agent (the pet or a session) that **interviews**: who are you, what do you decide each morning, which accounts or roles matter, what counts as "stale", what do you want to see first. It reads a few real items to ask concrete questions ("I see Acme and two other clients writing weekly. Is each one an account?").
- It shows a **draft view on your real data** after three or four answers, then you steer: "make stale 7 days", "add a block for renewals", "group by owner". No form, no schema editor.
- The first time, the pet offers persona openers as conversation starters ("I sell", "I am job hunting", "I manage engineers"), never as a fixed template list.
- Starter recipes ship as examples a person can see and copy, and they are also the test cases for the builder.

### 4.5 Where it shows

- Left bar: a **Views** group (collapsible, the same fold as Inbox and Tasks), reorderable, with a count when the view has something that needs you. Today's brief is the first entry.
- Center: the view opens like the brief does now, with a Refresh button, "updated 9:02, 3 new", version history, and Share.
- Docs: any Doc gets **Pin to Inbox**, so a doc an agent made for a session can become a view.
- Phone: the same list, since the left bar already collapses to a page.

## 5. More ideas worth building after the core

1. **Meeting prep as a view type**: next meeting, who is in it, the last threads with them, open tasks and promises, three suggested points. Refreshes 15 minutes before the meeting starts.
2. **Promises tracker**: "I will send this by Friday" found in sent mail and meeting notes, shown as who, what, since when. Closes the loop that CRMs miss.
3. **Entity lenses**: any person, account or project becomes a view in one click (person pages exist already). A "client" lens for a consultant is the same engine.
4. **Attach a routine to a view**: anything that newly enters the view runs a routine (mark done, ignore, snooze, make a task, or hand to an agent). Views decide what is relevant, routines decide what happens.
5. **Stale and at-risk signals** computed from queries (no reply in N days, renewal in 30), with the agent only adding judgement.
6. **Cites its source**: every line in an agent block links to the message or recording it came from, so a person can check it in one click. This is the trust feature.
7. **Daily and event refresh**: scheduled (the brief at 9), on open if older than an hour, or when a new message arrives that matches a block's filter.
8. **Voice**: "refresh my pipeline" and "pin this" through the pet.
9. **Team views**: on a shared server, an admin publishes a view (for example "Support escalations") and each person runs it on their own data.
10. **Marketplace later**: a gallery of recipes by role, reviewed, with the data-it-reads list shown up front.
11. **Cost guard**: a refresh budget per view and a visible "this refresh used about N tokens", and skip-when-unchanged by default.
12. **Export**: a view leaves as markdown or HTML (the doc) and as a recipe file, so it is never trapped, which is the lesson from Notion Mail.

## 6. Safety and trust

- Read only. A view's agent has the read tools and `doc_save`. It cannot send, reply, post, mark done or delete. (Routines attached to a view are separate, visible, and have their own limits.)
- AI-off accounts are respected: a message from an account where AI is off is never sent to a model. Query blocks still list it (they use no model).
- Before the first run, and before a shared view's first run, the view says what it reads. Changing the sources asks again.
- Every refresh is a version, with who and when, and a one-click restore.
- A shared view never carries the sender's data, only their snapshot if they choose to share it.

## 7. Build order (each step useful alone, each tested on a copy of real data)

0. **Done:** collapsible Inbox and Tasks groups in the left bar.
1. **Pin and Refresh (what was asked):** `views` table (doc id, recipe, freshness, pin, order). "Pin to Inbox" on any Doc. A Views group in the left bar with Today's brief as the first. Refresh runs the recipe through the pet or the owner session and saves a new version. "Updated 9:02" and a spinner. Manual refresh only.
2. **Conversational builder:** the interview, the draft on real data, the steer-and-save loop, the persona openers.
3. **Query blocks:** native live lists grouped by an entity, with the normal row actions. "Save this search as a view block" from the search box.
4. **Freshness:** on open, scheduled, on new match, and skip-when-unchanged with the cost note.
5. **Sharing:** share the recipe, the preview and "Run on my data", the reads-list screen, export and import.
6. **Extras:** meeting prep, promises tracker, entity lenses, routines attached to a view, voice, team views.

## 8. Questions for you (these change the build)

1. **Who refreshes?** A session of its own per view (visible, can be steered, costs a session), or the pet in the background (quiet, one place)? My lean: the pet runs refreshes, and "Edit with an agent" opens a real session when you want to change the recipe.
2. **What may a refresh cost?** Manual only to start, with the token note, then opt-in scheduling? My lean: yes.
3. **Sharing scope first:** inside one Dispatch server (an in-app link), or files you can send to anyone? My lean: the file first, since it works with no server, and the in-app link next.
4. **Is Today's brief a view you can delete?** My lean: yes, it is the first view and removable.

## 9. What I could not verify

The market notes come from search results (vendor pages and third-party write-ups), not from using the products. Claude's live artifact details are second-hand. The persona table is my analysis, not interviews: the first real test is whether the interview builder produces a view you would keep for your own work, then for a salesperson and a job seeker.
