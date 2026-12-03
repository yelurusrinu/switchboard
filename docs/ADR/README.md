# Architecture decision records

Why the project is shaped the way it is. Each record states the context, the
decision, and what it costs, so a decision can be revisited on its reasoning
rather than rediscovered by breaking it.

| # | Decision | Status |
|---|----------|--------|
| [001](001-no-jcode-fork.md) | The Manager does not fork or modify jcode | accepted |
| [002](002-harness-api.md) | The harness API is the integration boundary | accepted |
| [003](003-go-backend.md) | Go for the backend | accepted |
| [004](004-web-phase-one.md) | Phase 1 is a web application, desktop deferred | accepted; deferral since lifted |
| [005](005-manager-metadata.md) | Manager metadata is separate from jcode state | accepted |
| [006](006-websocket-events.md) | WebSocket for events, with Manager-assigned sequence numbers | accepted |
| [007](007-sqlite.md) | SQLite for Manager metadata | accepted |
| [008](008-code-signing.md) | Distribution: code signing and notarisation | **open** |
| [009](009-ui-library-link.md) | Consuming `@equal-work/ui` as a local link | resolved for CI; needs one secret |
| [010](010-free-not-open-source.md) | Free to use, not open source | accepted |

The two open records are open because they are decisions about the project
rather than about the code: whether the app is ever handed to someone who did
not build it, and whether both repositories should stay buildable without an
AWS login. Record 010 sharpened the first of those: "free to use" implies
people receiving builds rather than compiling their own, and a downloaded
build is currently Gatekeeper-blocked. Each lists the options with their real costs, measured on this
machine rather than estimated, and what deferring costs. Neither accumulates
debt while it waits.
