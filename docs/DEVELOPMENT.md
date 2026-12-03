# Development

## Requirements

- Go 1.24+
- jcode on `PATH`
- Node 20+ and pnpm, for web development only. A production binary needs neither.
- `@equal-work/ui`, consumed as a local link to `../equal-work-ui-lib/packages/ui`

## Layout requirement

The two repositories must be siblings, because the UI dependency is a relative
link:

```
parent/
├── jcode-manager/
└── equal-work-ui-lib/     # packages/ui/dist must be built
```

A clone placed anywhere else fails at `pnpm install` with an unresolvable link.
This is a real constraint on a fresh checkout, verified by cloning into a
temporary directory where the install could not resolve the path.

## Why a local link for the UI library

`web/package.json` uses `"@equal-work/ui": "link:../../equal-work-ui-lib/packages/ui"`
rather than the CodeArtifact package, and `web/.npmrc` pins this project to the
public npm registry.

The reason is practical: the global `~/.npmrc` routes **every** package to
CodeArtifact, whose token expires every 12 hours, so a stale token breaks
`pnpm install` for unrelated dependencies like `autoprefixer`. Pinning the
registry here keeps the Manager buildable without an AWS login, while the UI
library is still consumed from its real source.

To use the published package instead:

```bash
aws codeartifact login --tool npm --domain equal-work \
  --repository npm-internal --namespace equal-work --region ap-south-1
# then set "@equal-work/ui" to the current version and remove web/.npmrc
```

Take the version from `packages/ui/package.json` in the library repo rather
than from here: a number written into prose goes stale the first time the
library is published, and pinning an old one silently gets you an old library.

The library must be built (`dist/` present) for the link to resolve. Build it with
`pnpm build:lib` in the library repo. `web/scripts/check-ui-library.mjs` runs as
pnpm's `prebuild`, so any build path hits it: it distinguishes not-installed
from a dangling link from linked-but-unbuilt, and prints the path it wanted.

### The UI library in CI

The `web` job checks `inifity-tech/equal-work-ui-lib` out beside this
repository, builds it, and then installs. That needs one repository secret,
because GitHub's automatic `GITHUB_TOKEN` is scoped to a single repository and
cannot read another private one even in the same organisation:

```bash
# A fine-grained PAT with Contents: read on inifity-tech/equal-work-ui-lib.
# Create it at github.com/settings/personal-access-tokens, then:
gh secret set UI_LIB_TOKEN --repo inifity-tech/equal-work-manager
```

Without it the job fails at "Explain a missing UI library", which prints this
same instruction. That is deliberate: the alternative was a hundred TS2307
errors pointing at the source files.

### Adding a dependency to the library

The same expiring-token problem bites here in a way worth knowing. The library
repo's `.npmrc` routes everything to CodeArtifact, so installing a *public*
package fails with `ERR_PNPM_FETCH_401` on a name like `remark-math`, which
looks like the package does not exist. Pass the registry explicitly:

```bash
pnpm add --registry=https://registry.npmjs.org/ some-public-package
```

## Running

Development, two terminals:

```bash
cd backend && go run ./cmd/server -dev     # API on :7777, verbose diagnostics
cd web && pnpm dev                         # Vite on :5173, proxies /api and /ws
```

Use <http://127.0.0.1:5173>. The Vite proxy means the browser sees a single
origin, so the CORS and WebSocket allowlists stay strict in development too.

Production:

```bash
cd web && pnpm build          # emits into backend/internal/web/dist
cd ../backend && go build -o ../jcode-manager ./cmd/server
./jcode-manager
```

Useful flags: `-addr`, `-db`, `-harness-socket`, `-jcode`, `-origins`, `-dev`,
`-log-json`.

## Layout

```
backend/
  cmd/server       the Manager
  cmd/probe        Phase 0 harness reconnaissance (read-only by default)
  cmd/probe2       attachment and create_session semantics
  cmd/probe3       create_session scoping and working_dir behaviour
  cmd/e2e          end-to-end acceptance check against a running Manager
  cmd/unarchive    restore an archived session
  internal/harness   protocol v1: sockets, framing, client, supervisor
  internal/sessions  domain, Watcher, Service
  internal/events    normalized event bus
  internal/api       HTTP + WebSocket
  internal/store     SQLite (Manager metadata only)
  internal/web       embedded assets
web/src/
  lib/api.ts            typed Manager API client
  lib/useEventSocket.ts WebSocket with bounded reconnect
  lib/transcript.ts     event-to-transcript reducer
  components/           session list, detail, tool entry, state badge
```

## Rules for changing this code

These come from the product boundary and are not stylistic.

1. **Only `internal/harness` speaks the harness protocol.** No harness frame,
   socket path, or upstream event name should appear above it.
2. **Never fork, vendor, or import jcode source.** Do not parse TUI output or read
   undocumented jcode state files.
3. **Never guess the protocol.** If a capability is needed and not in
   [HARNESS_API_MAPPING.md](HARNESS_API_MAPPING.md), verify it with a probe first
   and update that document. If it does not exist upstream, document the gap
   rather than building a workaround.
4. **Never hardcode providers or models.** Ask jcode.
5. **Never store credentials or transcripts** in the Manager database.
6. **Manager metadata is never authoritative** over jcode state.
7. **Verify the attached session id** after any `attach_session`.
8. **Do not present stale data as live.** Freshness is part of the model.
9. **Gate every feature on a capability** the server actually advertised.
10. **Closing the Manager must never stop jcode.**

## After a jcode upgrade

The harness is the moving part, so re-verify rather than assume:

```bash
cd backend
go run ./cmd/probe          # capabilities, statuses, error codes
go run ./cmd/probe2         # attachment semantics
go run ./cmd/probe3         # create_session semantics
go run ./cmd/e2e            # the Manager still works end to end
```

Then update `docs/HARNESS_API_MAPPING.md` with anything that changed. A new
capability may unlock a feature; a removed one must disable it.

## Adding a Manager event type

1. Add the constant to `internal/events/bus.go`.
2. Translate the harness frame in `Watcher.handle`.
3. Add the row to `docs/API.md`.
4. Handle it in `web/src/lib/transcript.ts` if it affects the transcript.

Unknown types must stay non-fatal at every layer: the harness can add events
within protocol v1 at any time, which `connection_phase` already proved.
