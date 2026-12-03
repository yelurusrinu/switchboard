# 003. Go for the backend

**Status:** accepted
**Date:** 2026-08-18

## Context

The backend has to hold many long-lived Unix socket connections at once, because
the harness allows one attached session per connection: watching twenty agents
means twenty concurrent connections, each streaming events, fanning out to
multiple browser tabs.

## Decision

Go, with one goroutine per connection and a channel-based event bus.

## Consequences

The concurrency model matches the problem directly, and `go test -race` covers
exactly the class of bug this design is most exposed to. It has already caught a
send-on-closed-channel panic that would have crashed the server when a browser tab
closed during an event burst.

Go also compiles to a single static binary that embeds the web assets, which is
what lets a production install need no Node runtime.
