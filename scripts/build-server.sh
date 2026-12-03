#!/usr/bin/env bash
#
# Build the Manager for a Linux server.
#
#   scripts/build-server.sh              # both architectures
#   scripts/build-server.sh arm64        # Graviton
#   scripts/build-server.sh amd64        # Intel/AMD
#
# One file comes out. The web assets are embedded in the Go binary, so there is
# nothing else to copy to the instance and no static directory to serve.
#
# Exists so deploying does not depend on remembering a GOOS line correctly.
# Getting the architecture wrong produces a binary that fails to execute with a
# message about the file format, which reads like a corrupt upload.
#
# See docs/DEPLOYMENT.md for what changes when the Manager is not on a laptop.

set -euo pipefail

cd "$(dirname "$0")/.."

targets=("arm64" "amd64")
if [[ $# -gt 0 ]]; then
  case "$1" in
    arm64|amd64) targets=("$1") ;;
    *) echo "unknown architecture: $1 (expected arm64 or amd64)" >&2; exit 2 ;;
  esac
fi

# The web assets are embedded from backend/internal/web/dist, so they have to
# exist before the Go build. Building them here rather than assuming a previous
# run left them behind: a stale bundle in a server binary is invisible until
# someone notices the UI is a version old.
echo "==> Building web assets"
(cd web && pnpm install --frozen-lockfile >/dev/null && pnpm build >/dev/null)

mkdir -p dist/server

for arch in "${targets[@]}"; do
  out="dist/server/equal-work-manager-linux-$arch"
  echo "==> Building $out"
  # CGO_ENABLED=0: the SQLite driver is pure Go, so a static binary runs on any
  # Linux without matching the build host's libc. That is what makes building
  # this on a Mac and running it on Amazon Linux work at all.
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
    go build -C backend -ldflags="-s -w" -o "../$out" ./cmd/server

  # Verified rather than assumed: `file` reports what was actually produced, and
  # a wrong GOARCH is otherwise only discovered on the instance.
  if command -v file >/dev/null 2>&1; then
    echo "    $(file -b "$out" | cut -c1-72)"
  fi
  echo "    $(du -h "$out" | cut -f1)"
done

echo
echo "Copy one file to the instance, then see docs/DEPLOYMENT.md:"
# The destination is the path the systemd unit actually runs from. It said
# /opt/jcode-manager/ for a while after the rename, which is a directory that
# does not exist on the server: following it put the binary somewhere the
# service would never load, and the deploy looked like it had worked.
echo "  scp ${targets[0]:+dist/server/equal-work-manager-linux-${targets[0]}} user@host:/opt/equal-work-manager/"
