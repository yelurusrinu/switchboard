# 002. The harness API is the integration boundary

**Status:** accepted
**Date:** 2026-08-18

## Context

jcode exposes `jcode api-bridge`, a versioned harness API over a Unix socket,
which ships in the released binary specifically so external clients do not need a
Rust toolchain. The reference client is the TypeScript SDK
`@1jehuang/jcode-sdk`, whose published type definitions are the wire contract.

The alternatives were the internal daemon socket, which is undocumented, and the
CLI, which is human-oriented.

## Decision

Protocol v1 over the harness socket is the only integration path. The documented
CLI is used only for `jcode version`, with the wrapper flags `--quiet`,
`--no-update`, and `--no-selfdev`.

The exact contract was derived from the SDK's shipped `.d.ts` files and then
**verified against a live jcode** with three probes, because the published types
are necessary but not sufficient. Verification found three things the types did
not say:

1. `create_session` is per-connection, not per-directory.
2. `attach_session` with an unknown id returns whatever is already attached.
3. `connection_phase` is emitted but absent from the SDK's known-event list.

## Consequences

Every harness-touching feature has a row in `HARNESS_API_MAPPING.md` backed by
observed behaviour. Re-running the probes is a required step after any jcode
upgrade, and that document is the first thing to go stale.
