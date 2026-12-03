#!/bin/bash
# Installs Dispatch's voiceprint server on this Mac: tells speakers apart by
# voice in recordings (Speaker 1, 2... / Them 1, 2...). Local only, on
# 127.0.0.1:2023; audio is read and dropped, nothing is stored.
#   ~/Library/Application Support/Dispatch/voice: model (40 MB) + venv
#   ~/Library/LaunchAgents/com.dispatch.voiceprint.plist: starts at login
set -euo pipefail
DIR="$HOME/Library/Application Support/Dispatch/voice"
HERE="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$DIR"
cp "$HERE/voiceprint.py" "$DIR/voiceprint.py"
if [ ! -f "$DIR/emb.onnx" ]; then
  curl -fsSL -o "$DIR/emb.onnx" \
    https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/3dspeaker_speech_eres2net_base_sv_zh-cn_3dspeaker_16k.onnx
fi
command -v uv >/dev/null || { echo "uv is needed (https://docs.astral.sh/uv/)"; exit 1; }
[ -x "$DIR/.venv/bin/python" ] || uv venv -q -p 3.11 "$DIR/.venv"
uv pip install -q --python "$DIR/.venv/bin/python" sherpa-onnx numpy soundfile
PLIST="$HOME/Library/LaunchAgents/com.dispatch.voiceprint.plist"
cat > "$PLIST" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.dispatch.voiceprint</string>
  <key>ProgramArguments</key><array>
    <string>$DIR/.venv/bin/python</string><string>$DIR/voiceprint.py</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>$DIR/voiceprint.log</string>
</dict></plist>
PL
launchctl bootout "gui/$(id -u)/com.dispatch.voiceprint" 2>/dev/null || true
launchctl bootstrap "gui/$(id -u)" "$PLIST"
sleep 2
curl -fs http://127.0.0.1:2023/health && echo " voiceprint server running"
