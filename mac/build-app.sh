#!/usr/bin/env bash
# Builds Dispatch.app (formerly Work Manager.app): web assets -> Go server -> native Swift shell.
#
# Usage: mac/build-app.sh [--skip-web] [--install]
#   --skip-web  reuse the already embedded web assets
#   --install   copy the result into /Applications
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUILD="$ROOT/mac/build"
APP="$BUILD/Dispatch.app"
SKIP_WEB=0
INSTALL=0
for arg in "$@"; do
  case "$arg" in
    --skip-web) SKIP_WEB=1 ;;
    --install) INSTALL=1 ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

echo "==> Cleaning $BUILD"
rm -rf "$BUILD"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

if [[ $SKIP_WEB -eq 0 ]]; then
  # The UI library check lives in web/scripts/check-ui-library.mjs and runs as
  # pnpm's `prebuild`, so it fires here too. Not repeated in this script: it
  # already distinguishes not-installed from dangling-link from linked-but-
  # unbuilt, and a second copy of the rule here could only drift from it.
  echo "==> Building web assets"
  (cd "$ROOT/web" && pnpm install --frozen-lockfile && pnpm build)
fi

# One version for the whole app: web/package.json's (release-update.sh bumps
# it). The server reports it and compares it with releases (M2).
VERSION="$(node -p "require('$ROOT/web/package.json').version")"
echo "==> Version $VERSION"

# The phone app's own update: sign the web UI (a zip and a signed list of every
# file's hash, see backend/internal/update/phoneui.go) so a paired phone can
# fetch these screens from this Mac. It has to happen after the web build and
# before the Go build, which embeds the UI. Without the release key the UI is
# simply not offered to phones.
if [[ -f "$HOME/.config/work-manager/update-signing.key" ]]; then
  echo "==> Signing the phone UI"
  (cd "$ROOT/backend" && go run ./cmd/sign-update -ui "$ROOT/backend/internal/web/dist" -version "$VERSION")
else
  echo "==> No release key: this build will not offer new screens to phones"
fi

echo "==> Building Go server"
(cd "$ROOT/backend" && go build -ldflags "-X main.version=$VERSION" -o "$APP/Contents/MacOS/equal-work-manager" ./cmd/server)

# The speech engine (whisper-server, static, Metal embedded) goes inside the
# app, so dictation needs nothing installed on the Mac: the server starts it
# and fetches only the model and, if missing, ffmpeg (backend/internal/speechsetup).
echo "==> Speech engine"
"$ROOT/mac/speech/build-engine.sh"
cp "$ROOT/mac/speech/build/whisper-server" "$APP/Contents/MacOS/whisper-server"

echo "==> Building native shell"
swiftc -O -whole-module-optimization \
  -target arm64-apple-macos13.0 \
  -o "$APP/Contents/MacOS/JcodeManager" \
  "$ROOT/mac/Sources/JcodeManagerApp/main.swift" \
  "$ROOT/mac/Sources/JcodeManagerApp/WhatsAppWindow.swift" \
  "$ROOT/mac/Sources/JcodeManagerApp/PetDevice.swift" \
  "$ROOT/mac/Sources/JcodeManagerApp/ChildEnvironment.swift"
# The reader that runs inside the WhatsApp window (it only looks; see the file's header).
cp "$ROOT/mac/whatsapp/reader.js" "$APP/Contents/Resources/whatsapp-reader.js"
# The loader that opens a chat and scrolls it up, only when the person asks (see the file's header).
cp "$ROOT/mac/whatsapp/loader.js" "$APP/Contents/Resources/whatsapp-loader.js"

sed -e "s|<key>CFBundleShortVersionString</key><string>[^<]*</string>|<key>CFBundleShortVersionString</key><string>$VERSION</string>|" \
  "$ROOT/mac/Info.plist" > "$APP/Contents/Info.plist"
printf 'APPL????' > "$APP/Contents/PkgInfo"

echo "==> Generating icon"
ICONSET="$BUILD/AppIcon.iconset"
mkdir -p "$ICONSET"
# The app icon is the default pet, drawn by the same code as the one on
# screen (web/public/pets/owl.svg, kept in sync by web/src/lib/pet.test.tsx).
# The chosen pet replaces it in the Dock at runtime. Inset to the macOS icon
# grid as shipped apps measure (Chrome: ~87%): an 888pt tile on a 1024 canvas.
if command -v rsvg-convert >/dev/null 2>&1; then
  rsvg-convert -w 888 -h 888 "$ROOT/web/public/pets/owl.svg" -o "$BUILD/icon-824.png"
  sips --padToHeightWidth 1024 1024 "$BUILD/icon-824.png" --out "$BUILD/icon-1024.png" >/dev/null
else
  python3 "$ROOT/mac/make-icon.py" "$BUILD/icon-1024.png"
fi
for size in 16 32 64 128 256 512 1024; do
  sips -z $size $size "$BUILD/icon-1024.png" --out "$ICONSET/icon_${size}x${size}.png" >/dev/null
done
# iconutil wants the retina naming convention.
mv "$ICONSET/icon_32x32.png"   "$ICONSET/icon_16x16@2x.png"
cp "$ICONSET/icon_64x64.png"   "$ICONSET/icon_32x32@2x.png"
mv "$ICONSET/icon_64x64.png"   "$ICONSET/icon_32x32.png"
cp "$ICONSET/icon_256x256.png" "$ICONSET/icon_128x128@2x.png"
cp "$ICONSET/icon_512x512.png" "$ICONSET/icon_256x256@2x.png"
mv "$ICONSET/icon_1024x1024.png" "$ICONSET/icon_512x512@2x.png"
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"

# Sign with a Developer ID when one exists, otherwise ad-hoc.
#
# Ad-hoc is fine for a build you run yourself: quarantine is only set on
# downloads. It is not fine for one you hand to someone else, which is what
# "free to use" implies -- they meet "cannot be opened because the developer
# cannot be verified" before they meet the app. See docs/ADR/008-code-signing.md.
#
# Detected rather than configured, so buying the certificate is the only step:
# no flag to remember, and the build says which identity it used either way.
# SIGN_IDENTITY overrides the search when more than one identity exists.
if [[ -n "${SIGN_IDENTITY:-}" ]]; then
  identity="$SIGN_IDENTITY"
else
  # `|| true`: with no Developer ID the grep finds nothing and exits 1, which
  # under `set -e` killed the whole build at the signing step. The build then
  # reported exit 1 while still producing a working app, which is the worst
  # combination -- it looks broken and is not, or looks fine and is not.
  identity=$(security find-identity -v -p codesigning 2>/dev/null \
    | grep "Developer ID Application" | head -1 \
    | sed -E 's/.*"(.*)"/\1/' || true)
fi

if [[ -n "$identity" ]]; then
  echo "==> Signing as: $identity"
  # --options runtime is required for notarisation; without it notarytool
  # rejects the upload rather than the signature, which is a confusing place
  # to discover the omission.
  # Failing here must stop the build. codesign's error goes to stderr and its
  # exit code was being swallowed, so a wrong SIGN_IDENTITY printed "no
  # identity found" and then reported success, shipping an unsigned app from a
  # build that claimed to have signed it.
  if ! codesign --force --deep --options runtime --timestamp --sign "$identity" "$APP"; then
    echo "error: signing failed with identity: $identity" >&2
    echo "  security find-identity -v -p codesigning   lists what is available" >&2
    exit 1
  fi

  if spctl -a -vv "$APP" 2>&1 | grep -q "accepted"; then
    echo "    Gatekeeper accepts this build."
  else
    echo "    Signed, but Gatekeeper still refuses it: notarisation is the"
    echo "    remaining step. See docs/ADR/008-code-signing.md."
  fi
else
  # No Developer ID: sign with the local identity (mac/make-signing-identity.sh)
  # so macOS keeps Screen Recording and Accessibility grants across releases.
  # An ad-hoc signature changes every build and silently drops them.
  LOCAL_KC="$("$ROOT/mac/make-signing-identity.sh" 2>/dev/null || true)"
  if [[ -n "$LOCAL_KC" && -f "$LOCAL_KC" ]] && codesign --force --deep --sign "Dispatch Local Signing" --keychain "$LOCAL_KC" "$APP" 2>/dev/null; then
    echo "==> Signed with the local Dispatch identity (permissions survive releases)"
    echo "    Not a Developer ID: a copy someone downloads is still blocked by"
    echo "    Gatekeeper. See docs/ADR/008-code-signing.md."
  else
    echo "==> Signing (ad-hoc: no Developer ID and no local identity)"
    echo "    A copy you build runs fine. A copy someone downloads will be"
    echo "    blocked by Gatekeeper. See docs/ADR/008-code-signing.md."
    codesign --force --deep --sign - "$APP"
  fi
fi

echo "==> Built: $APP"
if [[ $INSTALL -eq 1 ]]; then
  rm -rf "/Applications/Dispatch.app"
  # The pre-rename bundles (same bundle id): one app in /Applications.
  rm -rf "/Applications/Work Manager.app"
  # The pre-rename bundle, removed so the Dock and Spotlight do not offer two
  # apps that are the same app. Both share one bundle identifier, so leaving it
  # in place means launching either one and no way to tell which.
  rm -rf "/Applications/Jcode Manager.app"
  cp -R "$APP" /Applications/
  # The staging copy is removed after installing. Two identical bundles is one
  # too many: launching the build copy gives it its own preferences, so it picks
  # a different port, which is a different origin, which silently loses the
  # saved login.
  rm -rf "$APP"
  echo "==> Installed: /Applications/Dispatch.app"
fi
