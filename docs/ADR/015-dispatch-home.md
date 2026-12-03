# ADR 015: Dispatch Home, one place for everything the app remembers

Status: proposed, first slice built (0.1.209)
Date: 2026-11-04
Asked: 4 Nov. "Agents are running in `/`. Add a default agent location in Preferences, else a folder
`~/.dispatch/local-trust`. Keep the pet's memory under `~/.dispatch/pet`. Think like an AI memory architect:
the app should remember everything and keep its analysis and artifacts in one place, not random places. And how
does this work for the remote app?"

## 1. What is wrong today (measured on a real install, 4 Nov 2026)

Dispatch writes to **six unrelated places**, chosen by whichever file needed one at the time:

| Where | What | Size | Chosen by |
|---|---|---|---|
| `~/Library/Application Support/jcode-manager/` | the database `manager.db` (all inbox, tasks, docs, routines, the pet's memory, settings), `backups/`, `agent-mcp.json` | 34 MB | `cmd/server/main.go` (`os.UserConfigDir`) |
| `~/Library/Application Support/Dispatch/` | `Knowledge/` (policies for the copilot), `speech/`, `voice/` | 104 MB | `knowledge.go`, `speechsetup` |
| `~/.jcode/assistant/` | the pet's working folder: the files you attach in chat, its `.mcp.json` | 1.9 MB | `AssistantDir()` in `assistant.go` |
| `~/workspaces/<you>/` | the "workspace" agents may work in on a shared server | 19 MB | `workspace.go` |
| `~/.config/work-manager/` | `connectors.json`, `dispatch.json`, the update signing key | 12 KB | `main.go`, `sign-update` |
| `~/.jcode/` (not ours) | jcode's own sessions, its memory (`memory/global.json`, `memory/projects/*.json`) | | jcode |

And agents that Dispatch starts on its own have **no home at all**. The Inbox hand-over used the folder picker's
root as the agent's folder (`web/src/components/Inbox.tsx`, `api.browse().root`). Before 0.1.208 that root was
`~/workspaces/<you>`. Since the desktop app may browse the whole Mac, that root is `/`. So a session titled
"HDFC ticket RITM7894491…" started with working directory `/` on 4 Nov 09:48. Two bugs hide in that one line:
the web guessed a server decision, and "browse root" was overloaded to mean "default agent location".

Consequences a memory architect cares about:

- **No single answer to "where is X"**: the pet's learned facts are in the database, its attachments are under
  `~/.jcode`, the docs agents write are in the database, jcode's project memories are in `~/.jcode/memory`.
- **Nothing a person can back up, move, inspect or delete as a unit.** "Forget everything about me" is five
  different procedures. A new Mac needs a hunt.
- **Throwaway agents scatter output** into `/tmp`, `~/workspaces`, a repo, or `/`, then it is lost or leaks into a
  real checkout.
- Fixing this by moving files is dangerous (the database holds sealed secrets; jcode owns its own folders), so the
  design must say what moves, what is mirrored, and what is deliberately left alone.

## 2. Principles

1. **One home, one layout, one owner of each file.** Everything Dispatch *owns* lives under one root. Things other
   tools own (jcode's sessions, repos, the Keychain) stay where their owner keeps them, and Dispatch records a
   *pointer*, never a copy that can drift.
2. **The database is the source of truth for structured memory; files are the source of truth for artifacts.**
   Rows (facts, tasks, drafts, runs) belong in SQLite: transactional, sealed at rest, queryable. Things a person or
   an agent opens as a *file* (a doc, an attachment, a report, a transcript export, a knowledge document) belong
   on disk, because tools read files. Nothing is stored twice as the primary copy.
3. **Readable mirrors for what an agent must see.** An agent cannot query our database. Memory it should *use* is
   written as plain Markdown under the home (`pet/MEMORY.md`), regenerated from the database after every change
   (a mirror, one way: database to file). An agent reads it, never writes it back; changes go through tools.
4. **Layers by lifetime and trust**, so a person can reason about them (section 4).
5. **Scoped by person.** On a shared server each account has its own home subtree; nobody's pet reads anyone
   else's (this already holds in the database, and the folder layout now matches it).
6. **Moves are reversible and verified.** A migration copies, checks, switches, and leaves the old copy until the
   next release. Nothing is deleted on the first run.
7. **A location is a setting with a default**, never a constant spread through code: one `dispatchhome` package
   answers every "where".

## 3. The home

Default `~/.dispatch/` (override: `DISPATCH_HOME`, or Preferences → Storage). One tree:

```
~/.dispatch/
  README.md                      what this folder is; safe to back up as a whole
  home.json                      layout version, created-at, the migration ledger
  local-trust/                   DEFAULT WORKING FOLDER for agents that Dispatch starts by itself
    <yyyy-mm>/<slug>-<id>/       one throwaway folder per task (hand-overs, routines, "no folder" sessions)
    agents/                      (reserved) long-lived agent scratch
  pet/                           the pet's own memory and everything it made
    MEMORY.md                    mirror of what it learned: facts, preferences, people, habits, voice, persona
    persona.md                   who the pet is, in its own words (mirror)
    briefings/                   the morning brief it wrote, one file per day
    files/                       what you attached in its chat (moved from ~/.jcode/assistant/files)
    sent/                        a short record of each hand-over it made
    .mcp.json                    the Dispatch tools it may call
  artifacts/                     things agents and people produced, kept with their provenance
    docs/                        a file copy of each Doc as saved (markdown or html) + version history
    reports/                     analyses written by routines and hand-overs
    exports/                     transcript and data exports
  knowledge/                     policies and documents the copilot answers from (moved from Application Support)
  memory/                        mirrors of structured memory other tools may read
    projects/<project>.md        what Dispatch knows about each project (from the Library, tasks, docs)
    people.md                    contacts and how you write to them (mirror)
  inbox/                         attachments downloaded for mail, per account (cache, safe to delete)
  data/
    manager.db                   THE database (moved; see 6)
    backups/
  logs/                          server and agent-run logs
  cache/                         anything safe to delete
```

What does **not** move, and why:

- `~/.jcode/` sessions and `memory/*.json`: jcode owns them and rewrites them; two copies would drift. Dispatch
  *reads* them and records a pointer in `home.json`. (Section 7 describes the one-way mirror into
  `memory/projects/` so a non-jcode agent can read what jcode learned.)
- The Keychain items (the server secret, connector tokens): the operating system's vault is the right place.
- Repos and projects you pick: they are yours; Dispatch never relocates them.
- The signing key `~/.config/work-manager/update-signing.key`: a release tool, not app data.
- Speech models (`~/.voicemode/...`, 574 MB): shared with another app; Dispatch links to them.

## 4. Memory layers (the part that makes the app "remember everything")

An AI memory architect separates memory by what it is for, how long it lives, and who may change it:

| Layer | What it holds | Where | Lifetime | Written by | Read by |
|---|---|---|---|---|---|
| **L0 Working** | the current turn, the open thread | process memory | seconds | the app | the app |
| **L1 Episodic** | what happened: runs, drafts sent, hand-overs, decisions, corrections | database (`routine_runs`, `pet_sent`, `inbox_activity`, `assistant_history`) + `pet/sent/` | months, then summarised | the app, automatically | the pet, the Executions list, audits |
| **L2 Semantic** | stable facts about you and your work: preferences, people, projects, how you write | database (`pet_memory`, `contacts`, `group_notes`) → mirrored to `pet/MEMORY.md`, `memory/` | until you delete it | the pet, with your edit rights | the pet, and agents via the mirror |
| **L3 Procedural** | how to do things: routines, filters, templates, skills, group rules | database (`routines`, `group_rules`, `templates`) | until changed | you | the engine |
| **L4 Artifacts** | what was produced: docs, reports, files | `artifacts/`, `pet/files/` + the database index | until you delete | agents and you | you, agents, share links |
| **L5 Knowledge** | documents you gave it to answer from | `knowledge/` | until you delete | you | the copilot |

Rules that follow:

- **Consolidation**: L1 is summarised into L2 on a schedule (a weekly pass: "what did the corrections this week
  teach us?"), each lesson written as a *proposed* fact you can accept. Nothing is promoted silently.
- **Provenance on everything**: every L2 fact and L4 artifact records where it came from (item id, session id, the
  routine that ran), so "why does it think that?" has an answer and deleting a source can retract its facts.
- **Decay and caps**: the pet's memory is already capped (`PetMemoryMax`); episodic detail past 90 days is
  summarised and the detail archived, never grown without bound.
- **One index.** A single full-text index over L2, L4 and L5 (SQLite FTS5 in the same database) answers "what do
  we know about X" in one query across mail, docs, notes and agent reports. That is what "remembers everything"
  means in practice: one place to ask, not six to search.

## 5. Where an agent runs (the bug, fixed properly)

A single function on the server decides, in this order, and the web never guesses:

1. The folder **you named** for this work (a project you picked, a session you resumed).
2. Your **Default agent location** from Preferences → Agents, if set and it is an ordinary folder.
3. `<home>/local-trust/<yyyy-mm>/<slug>-<id>/`, created fresh for the task, so throwaway work never touches a
   repo and never lands in `/tmp`.

A guard refuses to start an agent in `/`, a system folder (`/System`, `/usr`, `/etc`, `/private`, `/Library`,
`/Applications`), the home folder itself, or anywhere under `~/.ssh`/`~/.jcode`, and falls back to step 3, with a
log line saying why. That guard is what makes "any folder is allowed" safe: you can *choose* a system folder to
look at, but an agent is never started there by accident.

## 6. Moving without breaking

Order, each step reversible, each verified by a read-back before the next:

1. **Create the home** and `home.json` (nothing moves yet).
2. **New writes go to the home** (agent folders, pet mirror, artifact file copies).
3. **Copy** `pet files`, `Knowledge/`: copy, compare checksums, switch the setting, keep the old for one release.
4. **The database** moves last and only with the app stopped: copy with SQLite's backup API (consistent even
   with WAL), verify `PRAGMA integrity_check` and row counts per table, switch, keep the old as
   `manager.db.moved-<date>` until the user confirms. The file's encryption key is in the Keychain, so a moved
   file still opens. *Not done in the first slice, on purpose.*
5. Anything the old locations still reference (the sandbox's allow-list, `agent-mcp.json`, the Info.plist
   entitlements) is updated in the same release and asserted by a test that greps for the old paths.

## 7. The pet's memory, specifically

Today: `pet_memory` rows (sealed), `pet_briefing`, `pet_sent`, `assistant_history` in the database; attachments in
`~/.jcode/assistant/files`; the pet's agent session is run with `~/.jcode/assistant` as its folder, so **jcode's
own per-project memory for that folder is the pet's third memory** (the one jcode builds under
`~/.jcode/memory/projects/<hash>.json`).

Decision: the pet's folder becomes `~/.dispatch/pet`. The database stays the source of truth for facts; `MEMORY.md`
is regenerated from it after any change (so the pet's agent, or you in an editor, can read it); jcode's project
memory for that folder follows the folder, so it starts fresh under the new path unless it is copied, which the
migration does explicitly (it copies the one project memory file whose project path matches).

## 8. The remote app

There are three deployments, and the layout is the same in each; what changes is **whose disk** and **who may
reach it**:

| | Desktop (local trust) | Shared server (`manager.dev.equal.in`) | Phone / relay |
|---|---|---|---|
| Home | `~/.dispatch/` on the Mac | `/srv/dispatch/<account>/` per account (one unix user each, ADR 011) | none: a phone stores nothing durable |
| Default agent folder | `~/.dispatch/local-trust/` | `<account home>/local-trust/` | the Mac's, via the relay |
| Browse reach | the whole Mac | the account's own home only | the Mac's personal home only |
| Pet memory | the Mac's home | the account's home | reads the Mac's, through the relay |
| Who decides the location | you (Preferences) | the admin (server config); accounts cannot move it | n/a |

Key points:

- **A remote app never has a second memory.** A phone or a browser talking to a Mac (through the relay) or to a
  shared server reads and writes *that machine's* home. There is no sync to design and no merge conflict, because
  there is one home per person per server.
- **On a shared server the home is per account**, rooted at the account's unix home, so ADR 011's boundary (one
  unix user per account) also isolates memory. The default-agent-location setting is **admin-owned** there: an
  account may not point agents at `/`.
- **Moving between machines** is a copy of the home folder (one tree; `DISPATCH_HOME` or a restore). The database
  inside is the only part that needs the Keychain secret, which is exported with the existing recovery flow.
- **What a hosted control plane (ADR 014) may hold**: metadata only (workspace, members, policy). Memory never
  leaves the machine unless a person turns on a backup, and then it is the home folder, encrypted, as one object.
- Not designed yet, and said plainly: a person with two Macs wanting one shared pet memory. That needs sync with
  conflict rules for L2 facts; the layered design allows it (facts are small, keyed, and have provenance) but it is
  a project of its own.

## 9. What ships in the first slice (0.1.209)

Smallest change that stops the bleeding and sets the structure, nothing risky:

1. `dispatchhome` package: one place that answers every "where", with `DISPATCH_HOME` override and the layout
   above created on demand.
2. **Server-side default agent location** with the guard in section 5; the web stops guessing (Inbox hand-over and
   the expert picker ask the server).
3. **Preferences → Agents → Default agent location** (a folder picker, "Use the Dispatch folder" resets it).
4. **The pet's folder moves to `~/.dispatch/pet`** with a safe copy of its attachments, and `MEMORY.md` mirrored from
   the database after every change.
5. Tests: the guard (every refused folder), the three-step choice, the migration (copy, verify, keep old), the
   mirror (regenerated, sealed text never written when the file is a mirror of decrypted facts: see 10), phones and
   shared accounts unchanged.

Later slices, in order: knowledge and artifacts under the home; the FTS index; the weekly consolidation; the
database move; per-account homes on the shared server.

## 10. Risks and the choices made about them

- **Decrypted memory on disk.** The database seals facts at rest; a Markdown mirror is plain text. The mirror is
  written with mode 0600 inside a 0700 home, only for the local-trust desktop user, and can be switched off in
  Preferences. On a shared server the mirror is off by default.
- **Two writers.** The mirror is regenerated, never edited in place; a header says so. A file you edit by hand is
  overwritten, so edits go through the app (the pet's Memory list already supports edit, pin and delete).
- **The old location keeps being used by something we forgot.** Hence the step-5 test that greps the tree for the
  old paths and fails if a new one appears outside `dispatchhome`.
