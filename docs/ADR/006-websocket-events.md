# 006. WebSocket for events, with Manager-assigned sequence numbers

**Status:** accepted
**Date:** 2026-08-18

## Context

Agent output must reach the browser as it is produced, and one harness event may
be needed by several tabs at once. Protocol v1 supplies **no event ids and no
sequence numbers**, and offers no replay.

## Decision

A single WebSocket at `/ws` carries normalized Manager events. The Manager assigns
its own monotonic `seq` to every event on publish. Events are batched on a 40ms
tick, or flushed immediately once 256 are pending.

Because there is no replay, recovery is: reconnect, re-attach, re-read
`get_history`. When the backend drops events for a slow client it reports the
count, and the browser refetches history rather than rendering a gap.

## Consequences

The browser can ignore events it has already folded in, and can detect loss. The
Manager stores no transcript of its own, so history is always authoritative and
reconnect correctness is structural rather than bookkeeping.

Polling was rejected because it cannot express token-level streaming. SSE was
rejected because the client also needs to send subscription commands.

The cost is that `seq` is Manager-owned and meaningless upstream, which must not
be confused with an upstream id.
