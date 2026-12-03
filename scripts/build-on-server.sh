#!/usr/bin/env bash
#
# Build the Manager on the server it will run on.
#
#   scripts/build-on-server.sh
#
# Prefer scripts/build-server.sh on your own machine and copy one file across.
# This exists for when you are already on the instance and want to build there.
#
# It is a script rather than a line in the README because two things about this
# repository make the obvious commands wrong:
#
#   1. `cd backend && go build` fails with "no Go files in .../backend". The
#      module root holds no package of its own; the server is ./cmd/server.
#
#   2. Building only the Go binary produces a server whose API works and whose
#      UI is 404. The web assets are embedded from backend/internal/web/dist,
#      and only a .gitkeep placeholder is committed there, so a fresh clone has
#      nothing to embed and the build still succeeds. That combination is hard
#      to diagnose from the symptom.
#
# So the web assets are built first, which needs Node, pnpm, and the UI library
# checked out beside this repository.

set -euo pipefail

cd "$(dirname "$0")/.."
root=$(pwd)

echo "==> Checking what this needs"

if ! command -v go >/dev/null 2>&1; then
  echo "error: go is not installed." >&2
  echo "  The server is a Go binary. Install Go, or build on another machine" >&2
  echo "  with scripts/build-server.sh and copy the result across." >&2
  exit 1
fi
echo "    go:    $(go version | awk '{print $3}')"

# Named separately from Go because the fix is different: without Node you can
# still get a working server by building elsewhere, and that is usually the
# better answer on a small instance.
if ! command -v pnpm >/dev/null 2>&1; then
  echo "error: pnpm is not installed, so the web assets cannot be built here." >&2
  echo "" >&2
  echo "  Without them the Go build still succeeds and the server answers the" >&2
  echo "  API while returning 404 for the UI, which is a confusing thing to" >&2
  echo "  debug. Either install Node and pnpm, or build on your own machine:" >&2
  echo "" >&2
  echo "    scripts/build-server.sh amd64      # or arm64" >&2
  echo "    scp dist/server/equal-work-manager-linux-amd64 user@host:/opt/equal-work-manager/" >&2
  exit 1
fi
echo "    pnpm:  $(pnpm --version)"

# The UI library is consumed as a relative link to a sibling checkout, so it has
# to be here too. check-ui-library.mjs explains this properly; this only checks
# early enough to say so before pnpm writes a dangling symlink and says nothing.
if [[ ! -d "$root/../equal-work-ui-lib/packages/ui" ]]; then
  echo "error: the UI library is not beside this repository." >&2
  echo "  expected: $root/../equal-work-ui-lib/packages/ui" >&2
  echo "" >&2
  echo "  git clone git@github.com:inifity-tech/equal-work-ui-lib.git \\" >&2
  echo "    $root/../equal-work-ui-lib" >&2
  echo "" >&2
  echo "  Or build on your own machine and copy the binary; see" >&2
  echo "  docs/DEPLOYMENT.md." >&2
  exit 1
fi
echo "    ui lib: present"

echo "==> Building the UI library"
(cd "$root/../equal-work-ui-lib" && pnpm install --frozen-lockfile && pnpm --filter @equal-work/ui build) >/dev/null 2>&1

echo "==> Building web assets into the embed directory"
# vite reports its bundle summary on stderr, so both streams are silenced.
(cd web && pnpm install --frozen-lockfile && pnpm build) >/tmp/web-build.log 2>&1 \
  || { echo "error: the web build failed; see /tmp/web-build.log" >&2; exit 1; }

# Proof the embed directory has something in it, before the Go build bakes it
# in. An empty dist compiles fine and fails only at runtime.
assets=$(find backend/internal/web/dist -type f ! -name '.gitkeep' | wc -l | tr -d ' ')
if [[ "$assets" -eq 0 ]]; then
  echo "error: the web build produced no files to embed." >&2
  exit 1
fi
echo "    $assets files to embed"

echo "==> Building the server"
# ./cmd/server, not `.`: the module root has no package of its own.
CGO_ENABLED=0 go build -C backend -ldflags="-s -w" -o ../equal-work-manager ./cmd/server

echo
echo "Built: $root/equal-work-manager"
echo "Run it, then see docs/DEPLOYMENT.md for the reverse proxy and systemd unit:"
echo "  ./equal-work-manager -addr 127.0.0.1:7777"
