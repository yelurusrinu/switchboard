#!/usr/bin/env bash
# Install Dispatch from a .dmg link, without the macOS "developer cannot be verified" dialog.
#
#   curl -fsSL https://manager.dev.equal.in/get/install.sh | bash
#   curl -fsSL <script-url> | bash -s -- <dmg-url>      (a different disk image)
#   or:  bash install-dispatch.sh <dmg-url-or-local-path>
#
# Why this works: macOS blocks an app on first open only when the file carries the "quarantine" flag, which browsers add and
# curl does not. The script also clears the flag on the installed app, so a DMG you downloaded in a browser works too.
# The build is signed with a local identity, not an Apple Developer ID, so this is the standard way to trust it: only run it
# on a DMG you got from someone you trust.
#
# Options (environment):
#   DEST=/Applications   where to put Dispatch.app (default /Applications)
#   NO_OPEN=1            do not open the app afterwards
set -euo pipefail

SRC="${1:-${DISPATCH_DMG_URL:-https://manager.dev.equal.in/get/Dispatch.dmg}}"
DEST="${DEST:-/Applications}"
[[ -n "$SRC" ]] || { echo "usage: bash install-dispatch.sh <dmg-url-or-path>" >&2; exit 2; }
[[ "$(uname)" == "Darwin" ]] || { echo "Dispatch is a Mac app: run this on a Mac." >&2; exit 1; }
[[ "$(uname -m)" == "arm64" ]] || { echo "This build is for Apple Silicon (M1 or newer) Macs only." >&2; exit 1; }

# Replacing an app that is running would pull it out from under itself.
if [[ -d "$DEST/Dispatch.app" ]] && pgrep -f "$DEST/Dispatch.app/Contents/MacOS/" >/dev/null 2>&1; then
  echo "Dispatch is running. Quit it (Dispatch menu, Quit) and run this again." >&2
  exit 1
fi

WORK="$(mktemp -d)"
MNT="$WORK/mnt"
cleanup() { hdiutil detach "$MNT" -quiet >/dev/null 2>&1 || true; rm -rf "$WORK"; }
trap cleanup EXIT

DMG="$WORK/Dispatch.dmg"
case "$SRC" in
  http://*|https://*|file://*) echo "Downloading..."; curl -fL --progress-bar -o "$DMG" "$SRC" ;;
  *) [[ -f "$SRC" ]] || { echo "No such file: $SRC" >&2; exit 1; }; cp "$SRC" "$DMG" ;;
esac

hdiutil verify "$DMG" >/dev/null || { echo "The download is not a valid disk image (an expired link or a login page?)." >&2; exit 1; }
mkdir -p "$MNT"
hdiutil attach "$DMG" -nobrowse -readonly -noverify -mountpoint "$MNT" -quiet
[[ -d "$MNT/Dispatch.app" ]] || { echo "Dispatch.app is not in that disk image." >&2; exit 1; }

echo "Installing to $DEST ..."
mkdir -p "$DEST"
STAGE="$DEST/.Dispatch.app.installing"
rm -rf "$STAGE"
ditto "$MNT/Dispatch.app" "$STAGE"
xattr -dr com.apple.quarantine "$STAGE" 2>/dev/null || true
codesign --verify --deep "$STAGE" 2>/dev/null || { rm -rf "$STAGE"; echo "The app's signature did not verify: the file is damaged. Download it again." >&2; exit 1; }
rm -rf "$DEST/Dispatch.app"
mv "$STAGE" "$DEST/Dispatch.app"

VER="$(defaults read "$DEST/Dispatch.app/Contents/Info.plist" CFBundleShortVersionString 2>/dev/null || echo '?')"
echo "Installed Dispatch $VER."
if [[ "${NO_OPEN:-}" != "1" ]]; then
  open "$DEST/Dispatch.app"
  echo "Opened. Sign in with your work account when it asks."
fi
