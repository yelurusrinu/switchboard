#!/usr/bin/env bash
# Pack the built (or installed) Dispatch.app into a shareable DMG with an
# Applications shortcut for drag-to-install.
# Usage: mac/make-dmg.sh [path/to/Dispatch.app]   (default: mac/build/Dispatch.app,
#        falling back to /Applications/Dispatch.app). Writes ~/Desktop/Dispatch-<ver>.dmg.
# The app is ad-hoc signed, not notarized: recipients must right-click → Open
# the first time (or System Settings → Privacy & Security → Open Anyway).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="${1:-$ROOT/mac/build/Dispatch.app}"
[[ -d "$APP" ]] || APP=/Applications/Dispatch.app
VER="$(defaults read "$APP/Contents/Info.plist" CFBundleShortVersionString)"
OUT="$HOME/Desktop/Dispatch-$VER.dmg"
# Release files live on the Desktop only, and only the newest of each: older
# Dispatch DMGs are moved to a holding folder (not deleted) once this one is
# written. (Android: build the APK, sign it, and put it on the Desktop the same
# way; see docs/PLAN-mobile-assistant.md.)
OLD_HOLD="$HOME/.jcode/scratch/old-releases"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
ditto "$APP" "$STAGE/Dispatch.app"
xattr -cr "$STAGE/Dispatch.app"
ln -s /Applications "$STAGE/Applications"
[[ -e "$OUT" ]] && mv "$OUT" "$OUT.prev"
hdiutil create -volname "Dispatch $VER" -srcfolder "$STAGE" -format UDZO "$OUT" >/dev/null
hdiutil verify "$OUT" >/dev/null
echo "$OUT"

# Keep only the newest DMG on the Desktop.
mkdir -p "$OLD_HOLD"
for f in "$HOME"/Desktop/Dispatch-*.dmg; do
  [ "$f" = "$OUT" ] && continue
  [ -e "$f" ] && mv "$f" "$OLD_HOLD"/ 2>/dev/null || true
done
