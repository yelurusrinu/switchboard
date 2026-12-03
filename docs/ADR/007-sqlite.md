# 007. SQLite for Manager metadata

**Status:** accepted
**Date:** 2026-08-18

## Context

The Manager needs durable local storage for metadata, projects, preferences, and
user accounts. It is a single-user-machine developer tool that must start with no
setup.

## Decision

SQLite via `modernc.org/sqlite`, a pure-Go driver, with versioned transactional
migrations applied automatically at startup.

## Consequences

No cgo, so cross-compilation and the single-binary goal both survive. No server to
install, and the database is one file the user can delete.

Migrations are transactional so a failure cannot leave a half-built schema, and
reopening an existing database is a tested no-op, which is what every restart and
upgrade does.

Writes are serialized by SQLite, which is irrelevant here: metadata writes are
occasional user actions, while the high-frequency path is streaming events, which
never touch the database.
