#!/usr/bin/env bash
# Refuse to restart Dispatch while a meeting or voice note is recording.
#
# Restarting the app (to install a build) takes the server the recorder
# sends its lines to; a recording running in a browser tab then loses
# everything said after that. Run this before quitting the app.
#
# Usage: mac/safe-to-restart.sh   (exit 0 = safe; 1 = recording, do not restart)
set -euo pipefail
PORT="${DISPATCH_PORT:-7788}"
live="$(curl -s -m 5 "http://127.0.0.1:$PORT/api/v1/meetings" 2>/dev/null | python3 -c '
import json, sys
try:
    items = json.load(sys.stdin).get("items", [])
except Exception:
    items = []
print("\n".join(m.get("title", "") for m in items if m.get("state") == "live"))
' || true)"
if [[ -n "$live" ]]; then
  echo "NOT SAFE: recording in progress: $live" >&2
  exit 1
fi
echo "safe: nothing recording"
