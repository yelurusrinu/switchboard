#!/usr/bin/env bash
# Build, sign and publish a Dispatch update (ROADMAP M2).
#
# The pipeline of equal-focus's apps/desktop/scripts/release-update.sh:
#   1. Version from web/package.json (pass a new one to bump it first).
#   2. Build Dispatch.app.
#   3. Pack it as Work.Manager_<ver>_aarch64.app.tar.gz and sign that with
#      the Ed25519 key in ~/.config/work-manager/update-signing.key.
#   4. Write latest.json (Tauri's manifest shape) and publish it to the hub,
#      manager.dev.equal.in: the package first, latest.json last, so a Mac
#      never sees a version whose package is not there yet. Running apps see
#      it within a day (or at once with Preferences → Check for updates), and
#      "Restart & install" swaps the app in place. Macs get updates from the
#      hub with their own sign-in: not GitHub, not git.
#
# Needs the hub's publish key (JCM_HUB_PUBLISH_KEY in the environment, or in
# ~/.config/work-manager/hub-publish.key). GitHub is no longer where updates
# live. Set GITHUB_RELEASE=1 to also keep a copy there (for the DMG, say).
#
# Usage: mac/release-update.sh [new-version] ["release notes"]
#   e.g. mac/release-update.sh 0.2.0 "Microsoft 365 connector; faster triage"
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
KEY="$HOME/.config/work-manager/update-signing.key"
[[ -f "$KEY" ]] || { echo "missing signing key at $KEY (go run ./backend/cmd/sign-update -keygen)" >&2; exit 1; }
HUB="${JCM_HUB_URL:-https://manager.dev.equal.in}"
HUBKEY="${JCM_HUB_PUBLISH_KEY:-}"
[[ -z "$HUBKEY" && -f "$HOME/.config/work-manager/hub-publish.key" ]] && HUBKEY="$(tr -d '[:space:]' < "$HOME/.config/work-manager/hub-publish.key")"
[[ -n "$HUBKEY" ]] || { echo "missing the hub publish key (JCM_HUB_PUBLISH_KEY, or ~/.config/work-manager/hub-publish.key)" >&2; exit 1; }

if [[ -n "${1:-}" ]]; then
  (cd "$ROOT/web" && npm version "$1" --no-git-tag-version >/dev/null)
fi
VERSION="$(node -p "require('$ROOT/web/package.json').version")"
NOTES="${2:-Dispatch $VERSION}"
echo "[release-update] version $VERSION"

"$ROOT/mac/build-app.sh"

OUT="$ROOT/mac/build/release"
rm -rf "$OUT" && mkdir -p "$OUT"
TAR="Work.Manager_${VERSION}_aarch64.app.tar.gz"
# Packed under the old folder name: apps up to 0.1.4 look for
# "Work Manager.app" in the package and refuse anything else. Newer apps
# take whichever .app is inside, and rename themselves to Dispatch.app.
(cd "$ROOT/mac/build" && COPYFILE_DISABLE=1 tar -czf "$OUT/$TAR" -s '/^Dispatch\.app/Work Manager.app/' "Dispatch.app")
SIG="$(cd "$ROOT/backend" && go run ./cmd/sign-update "$OUT/$TAR")"

# The manifest names the package by file name only: the app fetches it from the hub with its own sign-in.
node -e '
const [version, notes, sig, file] = process.argv.slice(1);
console.log(JSON.stringify({ version, notes, pub_date: new Date().toISOString(),
  platforms: { "darwin-aarch64": { signature: sig, url: file } } }, null, 2));
' "$VERSION" "$NOTES" "$SIG" "$TAR" > "$OUT/latest.json"

put() { # name file
  curl -fsS --max-time 600 -X PUT -H "Authorization: Bearer $HUBKEY" --data-binary "@$2" "$HUB/api/v1/hub/publish/$1" >/dev/null \
    || { echo "[release-update] publishing $1 to $HUB failed" >&2; exit 1; }
  echo "[release-update] published $1"
}
put "$TAR" "$OUT/$TAR"
put "latest.json" "$OUT/latest.json"

if [[ "${GITHUB_RELEASE:-}" == "1" ]]; then
  command -v gh >/dev/null || { echo "GITHUB_RELEASE=1 needs the gh CLI" >&2; exit 1; }
  (cd "$ROOT" && gh release create "v$VERSION" "$OUT/$TAR" "$OUT/latest.json" --title "Dispatch $VERSION" --notes "$NOTES")
  DMG="$("$ROOT/mac/make-dmg.sh" "$ROOT/mac/build/Dispatch.app")"
  (cd "$ROOT" && gh release upload "v$VERSION" "$DMG" --clobber)
fi
echo "[release-update] published v$VERSION to $HUB"
