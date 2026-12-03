# ADR 011: Multi-user isolation, teams and workspaces

Status: accepted, unimplemented
Date: 2026-09-10

## What was asked for

Three roles, per team, with Operator as a **real security boundary**:

- **Admin** — everything, plus user management, audit trails and server logs
- **Developer** — works on sessions with write access, clones repositories
- **Operator** — read-only access to the files of projects assigned to them

Plus teams (a user belongs to several), each a logical set of projects, and
workspaces: a directory per team and a directory per user.

## What exists today

Nothing is user-scoped. There is no `user_id` on any table: sessions, groups,
tags, notes and favourites are global, and every account sees and can act on
all of them.

Underneath that, the Manager holds **one** `harness.Supervisor`, created once
in `NewService`, which starts **one** `jcode api-bridge` on one socket as the
user running the server. Every session belongs to that bridge. Sessions are not
even the Manager's own records: they are listed from the bridge, so "whose
session is this" is a question the current architecture cannot answer.

## The decision that shapes everything else

Operator must be a real boundary, so **enforcement cannot live in the Manager**.

An API-layer check refuses a write in the Manager and changes nothing about the
agent, which is a process running as one Unix user with full access to that
user's disk. An Operator would ask it to fix a test and it would fix the test.
A permission the UI displays and the runtime ignores is worse than no
permission, because people rely on it.

So the boundary is the operating system: **one Unix user per Manager account,
one bridge per Unix user**.

## Verified, not assumed

Run on the deployment host before writing any of this down:

- A second `jcode api-bridge` starts as another Unix user on its own socket.
  The socket is created `srw-------`, owned by that user.
- A third user dialling that socket gets `PermissionError: [Errno 13]`.
  The socket permission is the access control, and it works.
- That user cannot write into another user's workspace: `Permission denied`.
- A read-only bind mount is honoured: reads succeed, writes fail with
  `Read-only file system`. This is what makes Operator real — the project is
  mounted read-only into their view, so *no* agent under their bridge can
  modify it, whatever it is asked to do.
- jcode is a launcher script that resolves its own directory, so a plain copy
  to `/usr/local/bin` breaks. It must be a symlink into a build directory that
  is world-readable.

## Design

```
Manager (one process, root or a privileged service user)
  |
  +-- account: alice@equal.in   -> unix user jcm-alice -> bridge -> sessions
  +-- account: bob@equal.in     -> unix user jcm-bob   -> bridge -> sessions
```

**Sessions become owned.** A `sessions` row keyed by the bridge that owns them,
so "my sessions" is a fact rather than a label. The Manager lists from the
caller's bridge, so another user's sessions are not filtered out of the
response: they were never in it.

**Teams** are a new concept, deliberately not the existing `session_groups`. A
group is a folder in the sidebar for arranging sessions; a team is a set of
people. Overloading the word in the schema would make every future query
ambiguous.

```
teams(id, name, slug, workspace_path, created_at)
team_members(team_id, user_id, role)      -- role per team, as asked
team_projects(team_id, project_id, access) -- read | write
```

**Workspaces** are directories, owned by the Unix users:

```
/srv/work-manager/users/<slug>/     owned by jcm-<slug>, mode 0700
/srv/work-manager/teams/<slug>/     group-owned by team-<slug>, mode 2770
```

An Operator's session gets the team workspace bind-mounted read-only into their
own space. A Developer gets it read-write through group membership.

## Consequences, stated plainly

**The Manager needs privilege it does not have today.** Creating Unix users and
mounting filesystems requires root. That is a significant change to the threat
model of this process, and the mitigation is that it does the privileged work
through a narrow, audited helper rather than being root throughout.

**Sessions do not migrate.** Existing sessions belong to the bridge that owns
them, which is `ubuntu`. They stay there, visible to admins, and new sessions
are created under the new scheme.

**This does not sandbox the network.** An agent that can read a repository can
also make outbound requests. Isolation here is filesystem and process, not
egress.

**Provider credentials are per Unix user.** Each user signs jcode in to their
own provider account, or an admin places a shared credential in each home. The
second is simpler and means one person's key pays for everyone's usage.

## Phasing

1. Teams, per-team roles, `created_by` on sessions, Mine/All in the UI. No
   privilege change. Honest about being organisational, not a boundary.
2. Unix users, per-user bridges, workspaces, read-only mounts for Operators.
   This is where Operator becomes real.
3. Audit trail, server logs, user management UI.

Phase 1 is useful on its own and is a prerequisite for phase 2: there is no
point provisioning Unix users before the Manager knows who owns what.
