# 001. The Manager does not fork or modify jcode

**Status:** accepted
**Date:** 2026-08-18

## Context

The Manager needs session state, streaming output, tool activity, and provider
information. All of it lives inside jcode, and jcode is a fast-moving project.
Forking it, vendoring its source, or reading its internal state files would all
give quicker access to that data.

## Decision

The Manager treats jcode as an external service reached only through its official
harness API. It does not fork jcode, copy its source, parse TUI output, or read
undocumented state files.

## Consequences

Good: jcode upgrades do not require a merge, and the Manager cannot corrupt jcode
state, because it never writes it.

Bad: the Manager can only do what protocol v1 exposes. Session deletion, context
limits, cost, MCP visibility, and event replay are all unavailable, and the
honest response is to document each gap rather than reach around the API.

This trade is what the whole product depends on: a management layer that breaks on
every upstream release is worse than one that is missing a feature.
