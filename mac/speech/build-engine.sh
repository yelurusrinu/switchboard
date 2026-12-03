#!/usr/bin/env bash
# Builds the speech engine Dispatch ships inside the app: ONE self-contained
# whisper-server (whisper.cpp, pinned), statically linked, Metal shaders
# embedded, no CoreML. A fresh Mac then needs no Homebrew, cmake, Python or
# VoiceMode: the app carries the engine, and fetches only the model (and ffmpeg
# when the Mac has none) at first run (backend/internal/speechsetup).
#
# Needs cmake and the Xcode command line tools on the BUILD machine only.
# Output: mac/speech/build/whisper-server (arm64, ~2-3 MB).
set -euo pipefail

TAG="v1.8.3"
HERE="$(cd "$(dirname "$0")" && pwd)"
OUT="$HERE/build"
SRC="$OUT/whisper.cpp"
OUTBIN="$OUT/whisper-server"

if [ -x "$OUTBIN" ] && [ "${FORCE:-0}" != "1" ] && [ -f "$OUT/.tag" ] && [ "$(cat "$OUT/.tag")" = "$TAG" ]; then
  echo "engine $TAG already built: $OUTBIN"
  exit 0
fi

command -v cmake >/dev/null || { echo "cmake is needed to build the engine (brew install cmake)"; exit 1; }
mkdir -p "$OUT"
if [ ! -d "$SRC/.git" ]; then
  git clone --depth 1 --branch "$TAG" https://github.com/ggml-org/whisper.cpp.git "$SRC"
fi
cmake -S "$SRC" -B "$SRC/build-static" \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_OSX_ARCHITECTURES=arm64 -DCMAKE_OSX_DEPLOYMENT_TARGET=13.0 \
  -DBUILD_SHARED_LIBS=OFF \
  -DGGML_METAL=ON -DGGML_METAL_EMBED_LIBRARY=ON \
  -DWHISPER_COREML=OFF -DGGML_BLAS=ON \
  -DWHISPER_BUILD_EXAMPLES=ON -DWHISPER_BUILD_SERVER=ON -DWHISPER_BUILD_TESTS=OFF
cmake --build "$SRC/build-static" -j"$(sysctl -n hw.ncpu)" --target whisper-server
cp "$SRC/build-static/bin/whisper-server" "$OUTBIN"
strip -x "$OUTBIN" 2>/dev/null || true
echo "$TAG" > "$OUT/.tag"

# Only system libraries may remain: anything else would not exist on a fresh Mac.
bad=$(otool -L "$OUTBIN" | tail -n +2 | awk '{print $1}' | grep -vE '^(/usr/lib/|/System/Library/)' || true)
if [ -n "$bad" ]; then
  echo "error: the engine links something that is not part of macOS:" >&2
  echo "$bad" >&2
  exit 1
fi
echo "built $OUTBIN ($(du -h "$OUTBIN" | cut -f1))"
otool -L "$OUTBIN" | tail -n +2
