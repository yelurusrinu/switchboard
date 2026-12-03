#!/usr/bin/env bash
#
# Notarise a signed Work Manager build, so a downloaded copy opens normally.
#
#   scripts/notarize-mac.sh
#
# Signing and notarisation are two separate things, and only doing the first is
# the usual mistake: a Developer ID signature alone still leaves Gatekeeper
# refusing a downloaded copy. Apple has to be asked, and its answer stapled to
# the bundle so it works offline.
#
# Prerequisites, none of which this script can create for you:
#
#   1. An Apple Developer Program membership, and a "Developer ID Application"
#      certificate in your login keychain. mac/build-app.sh finds it by itself
#      and signs with --options runtime, which notarisation requires.
#
#   2. Credentials stored once, so no password is ever passed on a command line:
#
#        xcrun notarytool store-credentials work-manager \
#          --apple-id you@example.com \
#          --team-id XXXXXXXXXX \
#          --password <app-specific-password>
#
#      The app-specific password comes from appleid.apple.com, not your Apple
#      account password.
#
# See docs/ADR/008-code-signing.md for why this is not done yet.

set -euo pipefail

cd "$(dirname "$0")/.."

APP="mac/build/Work Manager.app"
PROFILE="${NOTARY_PROFILE:-work-manager}"

if [[ ! -d "$APP" ]]; then
  echo "error: no build to notarise at $APP" >&2
  echo "  Run ./mac/build-app.sh first." >&2
  exit 1
fi

# Notarising an ad-hoc build wastes a round trip to Apple and returns an error
# that does not name the cause. Checked here instead.
#
# The test is the Authority line, not a `Signature=` one. Checked against the
# 40-odd signed apps in /Applications: a Developer ID signature prints no
# `Signature=` line at all, while ad-hoc prints `Signature=adhoc`. Testing for
# `Signature=app` therefore rejected every genuinely signed build, which is the
# opposite of what it was for.
if ! codesign -dvvv "$APP" 2>&1 | grep -q "Authority=Developer ID Application"; then
  detail=$(codesign -dvvv "$APP" 2>&1 | grep -o 'Signature=[a-z-]*' | head -1)
  echo "error: this build is not signed with a Developer ID (${detail:-no Developer ID authority})" >&2
  echo "  Notarisation requires one. See docs/ADR/008-code-signing.md." >&2
  exit 1
fi

echo "==> Zipping for submission"
ZIP=$(mktemp -d)/WorkManager.zip
# ditto, not zip: it preserves the bundle's symlinks and extended attributes,
# and a plain zip produces an archive Apple rejects as malformed.
ditto -c -k --keepParent "$APP" "$ZIP"

echo "==> Submitting to Apple (this takes a few minutes)"
xcrun notarytool submit "$ZIP" --keychain-profile "$PROFILE" --wait

echo "==> Stapling the ticket to the bundle"
# Without stapling, the app checks with Apple on first launch and fails on a
# machine that happens to be offline.
xcrun stapler staple "$APP"

echo "==> Verifying the way Gatekeeper will"
if spctl -a -vv "$APP" 2>&1 | grep -q "accepted"; then
  echo "    Accepted. A downloaded copy will open normally."
else
  echo "error: Gatekeeper still refuses this build." >&2
  spctl -a -vv "$APP" || true
  exit 1
fi

rm -rf "$(dirname "$ZIP")"
