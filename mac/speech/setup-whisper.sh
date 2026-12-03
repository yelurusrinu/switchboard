#!/usr/bin/env bash
# Dispatch's speech-to-text setup on top of VoiceMode's Whisper server.
#
# 1. Uses whisper large-v3-turbo (q5_0, ~550 MB) instead of base. On room
#    audio (speakers into the laptop mic) base heard "Hanley's saying saying"
#    and "Rocky" where turbo got the sentence; ~1.4 s per 12 s piece on Metal.
# 2. Listens on this Mac only (VoiceMode's script binds 0.0.0.0, which lets
#    anyone on the same Wi-Fi send audio to it).
#
# Safe to re-run, e.g. after a VoiceMode update rewrites its start script.
set -euo pipefail

VM="$HOME/.voicemode"
WH="$VM/services/whisper"
MODEL="large-v3-turbo-q5_0"
FILE="$WH/models/ggml-$MODEL.bin"

[ -d "$WH" ] || { echo "VoiceMode Whisper not installed ($WH)"; exit 1; }

if [ ! -f "$FILE" ]; then
  echo "Downloading $MODEL…"
  curl -fL -o "$FILE.part" "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-$MODEL.bin"
  mv "$FILE.part" "$FILE"
fi

ENV="$VM/voicemode.env"
touch "$ENV"
if grep -q '^VOICEMODE_WHISPER_MODEL=' "$ENV"; then
  sed -i '' "s/^VOICEMODE_WHISPER_MODEL=.*/VOICEMODE_WHISPER_MODEL=$MODEL/" "$ENV"
else
  printf '\n# Dispatch: better accuracy\nVOICEMODE_WHISPER_MODEL=%s\n' "$MODEL" >> "$ENV"
fi

START="$WH/bin/start-whisper-server.sh"
if grep -q -- '--host 0.0.0.0' "$START"; then
  sed -i '' 's/--host 0\.0\.0\.0/--host 127.0.0.1/g' "$START"
fi

launchctl kickstart -k "gui/$(id -u)/com.voicemode.whisper"
for _ in $(seq 1 90); do
  curl -sf http://127.0.0.1:2022/health >/dev/null && break
  sleep 1
done
lsof -nP -iTCP:2022 -sTCP:LISTEN | tail -1
echo "Whisper: $MODEL on 127.0.0.1:2022"
