#!/usr/bin/env bash
# Build, sign and publish a Windows Dispatch release, so running Windows apps update themselves.
#
# What a Windows app does: it reads https://manager.dev.equal.in/get/latest-windows.json (public, like the installer), and
# if the version there is newer it offers "Update available". Pressing the button downloads the versioned installer named
# in that file, checks its Ed25519 signature against the key built into the app (the same key the Mac updates use), then
# stops the app, runs the installer quietly in update mode and starts the app again. Your data is not touched.
#
# Steps: 1) build the installer (scripts/build-app.sh windows, version from web/package.json), 2) sign it, 3) put it and the
# list on the hub, 4) copy them to the public /get/ folder on the hub's server (nginx serves that folder as it is).
#
# Usage: scripts/release-windows.sh [new-version] ["release notes"]
#   (a new version bumps web/package.json first, which is also what the Mac release uses)
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HUB="${JCM_HUB_URL:-https://manager.dev.equal.in}"
HUBKEY="${JCM_HUB_PUBLISH_KEY:-}"
[[ -z "$HUBKEY" && -f "$HOME/.config/work-manager/hub-publish.key" ]] && HUBKEY="$(tr -d '[:space:]' < "$HOME/.config/work-manager/hub-publish.key")"
[[ -n "$HUBKEY" ]] || { echo "missing the hub publish key" >&2; exit 1; }
[[ -f "$HOME/.config/work-manager/update-signing.key" ]] || { echo "missing the update signing key" >&2; exit 1; }

if [[ -n "${1:-}" ]]; then (cd "$ROOT/web" && npm version "$1" --no-git-tag-version >/dev/null); fi
VERSION="$(node -p "require('$ROOT/web/package.json').version")"
NOTES="${2:-Dispatch $VERSION}"
echo "[release-windows] version $VERSION"

"$ROOT/scripts/build-app.sh" windows
BUILT="$(ls -t "$ROOT"/app/src-tauri/target/x86_64-pc-windows-msvc/release/bundle/nsis/Dispatch_*_x64-setup.exe | head -1)"
OUT="$ROOT/app/src-tauri/target/windows-release"; rm -rf "$OUT"; mkdir -p "$OUT"
VERSIONED="Dispatch-Setup-$VERSION.exe"
cp "$BUILT" "$OUT/$VERSIONED"
SIG="$(cd "$ROOT/backend" && go run ./cmd/sign-update "$OUT/$VERSIONED")"
node -e '
const [version, notes, sig, url] = process.argv.slice(1);
console.log(JSON.stringify({ version, notes, pub_date: new Date().toISOString(),
  platforms: { "windows-x86_64": { signature: sig, url } } }, null, 2));
' "$VERSION" "$NOTES" "$SIG" "$HUB/get/$VERSIONED" > "$OUT/latest-windows.json"

put() { # name file
  curl -fsS --max-time 900 -X PUT -H "Authorization: Bearer $HUBKEY" --data-binary "@$2" "$HUB/api/v1/hub/publish/$1" >/dev/null \
    || { echo "[release-windows] publishing $1 failed" >&2; exit 1; }
  echo "[release-windows] published $1"
}
# The package first and the list last, so no app sees a version whose installer is not there yet.
put "$VERSIONED" "$OUT/$VERSIONED"
put "Dispatch-Setup.exe" "$OUT/$VERSIONED"
put "WorkManager-Setup.exe" "$OUT/$VERSIONED"
put "latest-windows.json" "$OUT/latest-windows.json"

# Copy into the public folder (root-owned, so by SSM). The list goes last here too.
REL=/home/ubuntu/.config/jcode-manager/hub/releases
CMD="set -e; cd $REL; sudo cp $VERSIONED Dispatch-Setup.exe WorkManager-Setup.exe /var/www/dispatch-get/; sudo cp latest-windows.json /var/www/dispatch-get/; sudo chmod 644 /var/www/dispatch-get/*; sha256sum /var/www/dispatch-get/$VERSIONED"
ID="$(AWS_PROFILE="${AWS_PROFILE:-prod_admin}" aws ssm send-command --region ap-south-1 --instance-ids i-01df47b27d69646f5 \
  --document-name AWS-RunShellScript --parameters "commands=[\"$CMD\"]" --query Command.CommandId --output text)"
sleep 10
AWS_PROFILE="${AWS_PROFILE:-prod_admin}" aws ssm get-command-invocation --region ap-south-1 --instance-id i-01df47b27d69646f5 \
  --command-id "$ID" --query '[Status,StandardOutputContent,StandardErrorContent]' --output text
echo "local sha256: $(shasum -a 256 "$OUT/$VERSIONED" | cut -d' ' -f1)"
echo "[release-windows] published $VERSION"
