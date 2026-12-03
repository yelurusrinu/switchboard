# Work Manager

A web control center for managing many jcode agent sessions at once: see what
every agent is doing, open one, send prompts, watch streaming output, and act on
whichever needs attention, without opening a terminal per session.

jcode remains the runtime. This is the management layer around it.

```
Browser ─┐
         │  HTTP + WebSocket, same origin
Desktop ─┤  ... and it starts the server it talks to
  app    │
         │
Android ─┘  ... over your network, to the computer running jcode
  app
   │
   ▼
Go backend  ── official harness API (protocol v1) ──▶  jcode
   │
   └── SQLite: Manager metadata only
```

One React build serves all three. The desktop app carries the Go server inside
it; the Android app connects to one running on your computer, because jcode does
not run on a phone. See [the apps](#the-desktop-and-android-apps).

## Status

Phase 0 (upstream verification) and the Phase 1 vertical slice are complete and
verified against live jcode. See [docs/STATUS.md](docs/STATUS.md) for exactly
what works, what is deliberately absent, and what is next.

## Quick start

Requires Go 1.24+, jcode on `PATH`, and Node with pnpm to build the web assets.

**The UI library must sit beside this repository.** `web/package.json` consumes
`@equal-work/ui` as a relative link (`link:../../equal-work-ui-lib/packages/ui`),
so the two checkouts have to be siblings and the library must already be built:

```
parent/
├── equal-work-manager/   ← this repository
└── equal-work-ui-lib/    ← must exist, with packages/ui/dist present
```

The build checks for it and names the directory it wanted, rather than letting
a hundred TS2307 errors point at the source files. See
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md#why-a-local-link-for-the-ui-library) for
how to use the published CodeArtifact package instead.

```bash
# 1. Build the web app into the Go binary's embed directory
cd web && pnpm install && pnpm build && cd ..

# 2. Build and run the single executable
cd backend && go build -o ../equal-work-manager ./cmd/server
../equal-work-manager
```

Or let a script do both and detach the server from the terminal:

```bash
scripts/serve.sh          # build and start on 127.0.0.1:7777
scripts/serve.sh status
scripts/serve.sh stop
```

Detaching matters more than it sounds. `go run` leaves the server attached to
the shell that started it, so anything that cleans up that shell's process group
takes the server with it: it exits with a clean shutdown log and no error, which
reads as "the service stopped for no reason". The script builds the real binary
and hands it to init instead. Stopping it never stops jcode.

The backend alone builds and tests without Node or the UI library; only the web
assets need them. `go build ./...` in `backend/` needs
`backend/internal/web/dist/` to exist, which the repository provides as a
committed placeholder, so a clone compiles and its tests run before any web
build has happened. A binary built that way serves the API normally and returns
404 for the web routes, so it is useful for backend work and is not something to
hand to a user.

Open <http://127.0.0.1:7777>. On a Manager bound to loopback there is nothing
to sign in to: the person at the machine is already the person the server is
for.

The desktop app is the same story. It starts the server itself, on loopback,
for whoever is already at the machine, so it runs with `-local-trust` and skips
the sign-in screen rather than filling it in automatically. A password there
would guard nothing that person could not already take: the database and
jcode's own credentials are readable by anyone who can launch the app. The flag
is refused on any address that is not loopback, so it cannot be used to expose
an unauthenticated Manager to a network.

## Signing in, on a server

A Manager reachable from a network signs people in with Google, through the
company's internal Cognito pool, and nothing else. It keeps no credentials of
its own: no password to choose, no account to create, no way to enrol yourself.

That is a deliberate removal. The Manager used to hold bcrypt hashes and offer
a "create account" tab, which meant a second identity system to run, with its
own resets and lockouts, and a sign-ups setting that was one wrong click away
from an instance anyone could join. Worse, "the first person to arrive is the
administrator" is a race that anyone who can reach the port may enter.

Who may enter is now decided by the email domain on a verified identity:

```bash
export JCM_SSO_ISSUER=https://cognito-idp.ap-south-1.amazonaws.com/ap-south-1_vb4tpXWRg
export JCM_SSO_DOMAIN=equal-work-manager.auth.ap-south-1.amazoncognito.com
export JCM_SSO_CLIENT_ID=...
export JCM_SSO_CLIENT_SECRET=...
export JCM_SSO_REDIRECT_URL=https://manager.dev.equal.in/api/v1/auth/sso/callback
export JCM_SSO_ALLOWED_DOMAINS=equal.in
```

Work Manager has its own pool and its own Google OAuth client, separate from
the console app's. They authenticate the same people through the same
directory and share no credentials, so a mistake here cannot reach the
console's identity and either client can be revoked alone.

From the environment, never from flags: a flag is visible to every user on the
box through `ps`, and one of these is a client secret. The native app therefore
carries none of it — it launches the server with `-addr` and nothing else, so
an unconfigured environment yields an unconfigured provider and the app falls
back to local trust. A test builds the binary and greps it to keep that true.

The allowlist is the whole of "internal". Cognito's Google provider will
authenticate anyone with a Google account, because that is what Google is:
signing in proves identity, not employment. The Manager refuses to start with
an empty allowlist, with no provider on a network address, or with a plain-HTTP
callback anywhere but localhost, since the bearer token comes back through it.

The flow is the standard authorization code exchange with PKCE. ID tokens are
verified in-process — signature against the pool's published keys, issuer,
audience, expiry, `token_use`, and the nonce that binds a token to the sign-in
that asked for it. RS256 is fixed rather than read from the token header,
because `alg` is chosen by whoever sends it.

Identity is the provider's subject, never the email address. An address can be
reassigned after someone leaves, and matching on it alone would hand a new hire
the previous holder's sessions and role.

Signing in returns a bearer token, which is what the browser carries afterwards
and what every API request and the WebSocket use, so nothing behind the sign-in
screen changed. A fresh token is issued on each sign-in, which means signing in
elsewhere ends the previous session.

`cmd/token` remains for recovering access to a Manager whose provider is
unreachable, or for creating an account to be claimed later by whoever signs in
with that address:

```bash
cd backend
go run ./cmd/token                  # list accounts
go run ./cmd/token -rotate NAME     # issue a new token, keeping groups and names
go run ./cmd/token -create NAME     # add an account
```

The Manager starts `jcode api-bridge` itself if it is not already running, and
leaves a pre-existing bridge alone on shutdown. **Closing the Manager never
stops jcode**, and closing a browser tab never stops a session.

### Development

```bash
cd backend && go run ./cmd/server -dev    # terminal 1
cd web && pnpm dev                        # terminal 2, proxies to the backend
```

Then use <http://127.0.0.1:5173>.

## The desktop and Android apps

The same UI, in three shells. The browser is one of them; the other two are
packaged apps that embed the identical build rather than a fork of it, so a fix
to the transcript is a fix everywhere.

```bash
scripts/build-app.sh desktop    # a macOS .app and .dmg
scripts/build-app.sh android    # a debug APK
scripts/build-app.sh dev        # run the desktop app against the Vite dev server
```

**The .dmg is ad-hoc signed, so macOS will refuse to open it.** There is no
Apple Developer ID behind this build: `codesign` reports `Signature=adhoc` with
no team identifier, and `spctl -a` rejects the app outright. A copy you built
yourself runs fine, because the quarantine flag is only set on downloads; one
you download will be blocked with "cannot be opened because the developer
cannot be verified".

Until it is signed and notarised properly, open it once with right-click →
Open, which offers an override the double-click path does not, or clear the
flag directly:

```bash
xattr -dr com.apple.quarantine "/Applications/Work Manager.app"
```

Both are the standard advice for unsigned software and both mean trusting the
build. Say so plainly rather than let someone meet a scary dialog and assume
the download is broken.

The path out of this is bought, not built. With an Apple Developer Program
membership and a Developer ID certificate in the login keychain,
`mac/build-app.sh` finds the identity itself and signs with the hardened
runtime, then `scripts/notarize-mac.sh` submits the build to Apple and staples
the ticket. Both already exist and both refuse to pretend: the build fails
loudly if signing fails, and notarising an ad-hoc build is rejected before the
round trip rather than after it.

**The desktop app carries the Manager with it.** It starts the bundled server on
loopback, waits for it, and stops it on quit, so launching the app is one action
rather than "start a server, then open a page". It refuses to manage a Manager it
did not start: one that was already running was started deliberately, very likely
from a terminal by someone who wanted its logs, and closing a window must not
take it away. That is the same rule the Manager already applies to a jcode
bridge, and it is what makes the app safe to open twice.

**The Android app carries no server, because a phone cannot run one.** jcode is
not on it, so there is nothing there for a Manager to manage. The app is a window
onto a Manager running on your computer, which means it has to be told where that
is, and the Manager has to be listening somewhere the phone can reach:

```bash
./equal-work-manager -addr 0.0.0.0:7777
```

The app asks for the address before it asks who you are, because an unreachable
Manager would otherwise surface as a failed sign-in and the natural response to
that is to doubt the password rather than the network. The address is checked
against `/api/v1/health` before it is stored, so a typo is reported as a typo,
and something that answers but is not a Manager is rejected rather than accepted.

Binding to `0.0.0.0` is a real decision, not a formality: it puts an API that
drives agent sessions on your network. Do it on a network you trust. The
allowlist follows the binding rather than being widened by hand, so the origins
it accepts are exactly the addresses the listener is already answering on.

Below 768px the layout becomes single-pane. The session list is the root view,
opening a session replaces it, and the details panel becomes a sheet rather than
a column: at 360px a 300px sidebar would leave forty pixels for the transcript.
Above that breakpoint nothing changed.

There is also `mac/`, an AppKit and WKWebView shell that predates this and does
the desktop half natively. Both are kept: it is the smaller, more native macOS
app, while the Tauri shell is the one that also produces the Android build.

## Verifying it works

```bash
cd web && pnpm test          # frontend tests, rendered in jsdom
cd backend

go test ./...                # unit tests, no jcode needed (mock harness)
go test -race ./...          # concurrency
go run ./cmd/probe           # read-only harness reconnaissance
go run ./cmd/e2e             # full API acceptance check, read-only
go run ./cmd/e2e -write      # also creates a scratch session and streams a turn
```

Real-browser verification, with a Manager running and a fresh database:

```bash
cd web && node scripts/browser-check.mjs --write
cd web && node scripts/panel-check.mjs
cd web && node scripts/regression-check.mjs
cd web && node scripts/theme-check.mjs
cd web && node scripts/overview-check.mjs
cd web && node scripts/mobile-check.mjs
cd backend && go run ./cmd/straycheck
```

This is the only check that can see styling, layout, the live WebSocket, and
transcript virtualization. `panel-check.mjs` covers the session side panel:
that it has real width beside the transcript, that every section opens, that its
data actually arrives on this machine, and that hiding it survives a reload.
`regression-check.mjs` covers two things jsdom cannot see at all, because it does
no layout: that a session opens scrolled to its newest message, and that pasting
an image still produces a path in the composer. Screenshots land in
`web/browser-check/`.

`auth-check.mjs` and `role-check.mjs` are gone. They drove registration, a
wrong password, and the sign-up toggle, none of which exist any more: people
arrive through Google, and a headless script cannot drive a real Google login
with a real second factor against the company's directory.

What replaced them is not another browser check. The sign-in screen is covered
by unit tests in `src/App.test.tsx`, and the whole callback flow — state
replay, an outsider's account, an unverified address, a token minted for
another client, a replayed nonce — by Go tests against a fake provider in
`backend/internal/api/sso_test.go`. The one thing no test covers is the real
redirect to Cognito, which needs a person and a browser.

Every other check signs in through `scripts/lib/sign-in.mjs`, which now mints a
token against the Manager under test and puts it where the app looks, skipping
the screen the way the desktop app does.

`overview-check.mjs` covers the landing pane and surface elevation. It measures
that the pane actually fills the window, since the point of replacing "Select a
session" was that a small centred block left three quarters of a 1600px screen
empty. It rewrites the session list on the way through to produce an agent that
needs you, because a healthy machine cannot exercise the state the pane exists
for. And it asserts `.card` resolves to a real four-layer shadow rather than
merely appearing in the DOM: the class reaches the app through Tailwind's
`@apply` on the library stylesheet, so a build that failed to process it would
leave the class inert with every unit test still green.

`theme-check.mjs` covers the account menu and the light palette. The app
hardcoded `class="dark"` on `<html>` until the theme became a choice, so light
mode had never actually been painted: the check measures real contrast ratios,
confirms every surface follows rather than only the body, and asserts the choice
is applied before React runs so a reload does not flash the old palette.

`mobile-check.mjs` measures both widths in one run, because jsdom does no layout
and therefore cannot see the claim the phone work actually makes: that at 360px
one pane fills the screen rather than two fighting over it. It found three real
bugs the unit tests could not. The back control was 38px rather than the 40 a
touch target needs, because the library sets the root font to 15px and every
rem-based size is smaller than its name suggests. The model button was squeezing
the session title down to "BGV…". And an assertion about a 40px class could never
have passed, because `\b` does not match against a bracket. The desktop half of
that check is the more valuable one: a phone bug is found late, while a desktop
regression caused by the phone work would be seen within the hour.

`cmd/straycheck` measures the thing jcode does that nothing else catches:
creating sessions the user never asked for. It counts session files across three
paths, opening a real session, one held by a jcode window, and one that does not
exist, and expects zero new files from each.

`cmd/probe`, `cmd/probe2`, and `cmd/probe3` are the Phase 0 tools whose output
backs [docs/HARNESS_API_MAPPING.md](docs/HARNESS_API_MAPPING.md). Re-run them
after any jcode upgrade: that document is the first thing to go stale.

`cmd/unarchive <session-id>` restores an archived session, because archiving is
the only operation that changes what the user sees by default.

## What the harness does and does not allow

These constraints were verified, not assumed, and they explain most of the
design. Full detail in [docs/HARNESS_API_MAPPING.md](docs/HARNESS_API_MAPPING.md).

- **One attached session per connection.** Watching N sessions means N
  connections. There is no server-wide event stream.
- **`attach_session` with an unknown id does not fail.** It returns whatever is
  already attached, so the Manager verifies the returned id and reports
  `SESSION_NOT_FOUND` on a mismatch. Without that check, the UI would silently
  drive the wrong agent.
- **`create_session` is per-connection, not per-directory.** A second call on one
  connection re-homes that session, so each new session gets its own connection.
- **No event ids and no replay.** The Manager assigns its own sequence numbers,
  reports dropped events, and refetches `get_history` instead of pretending to
  resume a stream.
- **No session deletion and no separate "stop session".** Archive hides a
  session; cancel interrupts a turn. The UI offers only what exists.
- **No context limit.** Token counts are shown as absolute numbers; a percentage
  would be invented.
- **No `permissions` capability on this bridge.** Approval prompts are not
  surfaced, rather than shown as a panel that never fires.

## Security

- Binds to `127.0.0.1` by default.
- Multi-user from the start: bearer tokens stored only as SHA-256 hashes, with
  role-based permissions checked at the API boundary.
- Strict origin allowlist for CORS and WebSocket upgrades.
- No provider credentials are ever stored: jcode owns those.
- Prompts, responses, tool output, and tokens are never logged, and diagnostics
  are sanitized.

See [docs/SECURITY.md](docs/SECURITY.md).

## Repository layout

```
backend/
  cmd/server      the Manager (API + embedded web assets)
  cmd/probe*      Phase 0 harness reconnaissance
  cmd/e2e         end-to-end acceptance check
  cmd/unarchive   restore an archived session
  internal/harness   the only code that speaks the harness protocol
  internal/sessions  Manager domain, watchers, session service
  internal/events    normalized event bus and fan-out
  internal/api       HTTP + WebSocket surface
  internal/store     SQLite: Manager metadata only
  internal/web       embedded web assets
web/                 Vite + React + TanStack Query + @equal-work/ui
app/src-tauri/       the desktop and Android shell; carries the server on desktop only
mac/                 a native AppKit + WKWebView macOS shell
scripts/build-app.sh builds either app
docs/
```

## How this code is written

Work Manager is free to use but not open source, so this is not an invitation
to send patches. It is written down because the conventions here are load
bearing, and because a future reader of this repository, most often me, needs
to know why it looks the way it does.

Bug reports and feature requests are genuinely welcome.

A test is expected to fail when the behaviour it describes is broken. Every new
one is checked by deliberately breaking the code and confirming the test
notices: a check that passes either way is worse than no check, because it
reports safety that is not there. Several tests here were rewritten after
failing exactly that.

Some claims only a running app can settle. Three scripts cover those, and each
was checked by reverting the fix and confirming the script notices:

- `web/scripts/verify-live.mjs` — the event socket opening under local trust,
  Codex sessions reporting a real transcript size, search and the file viewer
  end to end, and a live turn whose reasoning renders above its answer with the
  maths typeset.
- `web/scripts/verify-housekeeping.sh` — database integrity, no test accounts
  left behind, the last administrator being undeletable, and unknown API routes
  answering 404 JSON rather than the app.
- `web/scripts/verify-decisions.sh` — the measurements the open decision records
  in `docs/ADR/` quote, so a record cannot quietly go stale.

Comments here explain why, not what. The code already says what it does; what
it cannot say is which alternative was tried, what broke, and what constraint
made this the shape it is. That context is the part that stops the next person
undoing a fix on purpose.

The larger decisions live in [docs/ADR/](docs/ADR/), for the same reason. Two
of them are still open and say so, with the options and their real costs.

Verifying a change usually means running it, not only unit-testing it. The
browser checks under `web/scripts/` and the Go probes under `backend/cmd/` exist
because jsdom does no layout and a mock harness is not jcode.

## Running it on a server

The desktop app carries its own server, so nothing extra is needed on a laptop.
For EC2 or any remote host, `scripts/build-server.sh` produces one static Linux
binary to copy across, and `scripts/build-on-server.sh` builds it on the
instance if you would rather. See [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md), which
covers the three things that change: authentication stops being optional and
the Manager refuses to start without it, jcode has to be installed on that same
host because the Manager reaches it through a local socket, and the agent
inherits the instance's IAM role rather than a laptop's.

## Licence

**Free to use, not open source.** Use it for anything, including commercial
work, on as many machines as you like, without paying for any part of it. The
source is not licensed for modification or redistribution, and the code you
write with it is entirely your own.

See [LICENSE](LICENSE) for the exact terms. For permission to do something it
does not allow, ask. The answer may well be yes.
