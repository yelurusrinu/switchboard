# 005. Manager metadata is separate from jcode state

**Status:** accepted
**Date:** 2026-08-18

## Context

Users want favorites, tags, notes, friendly names, and projects. jcode owns
sessions and transcripts and exposes only `rename_session` for anything
name-like.

## Decision

Manager metadata lives in a local SQLite database and is never authoritative over
jcode state. The Manager stores **no transcript**: history is always re-read from
jcode.

Sessions are keyed by (server, session id) and projects by (server, path), so the
same directory on two servers stays distinct once remote servers exist.

## Consequences

The two stores cannot contradict each other, because they describe different
things. Deleting Manager metadata never touches a jcode session, and a session
disappearing upstream leaves harmless orphan metadata rather than a broken view.

Session titles are the one overlap: `rename_session` sets the jcode title, while
`displayName` is Manager-only. Both are supported and kept distinct rather than
merged into one ambiguous field.
