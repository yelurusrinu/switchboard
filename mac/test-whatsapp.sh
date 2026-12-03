#!/bin/bash
# Compiles the WhatsApp window's decisions on their own and runs them (no window, no network).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT
cat "$ROOT/mac/Sources/JcodeManagerApp/WhatsAppWindow.swift" > "$T/all.swift"
cat "$ROOT/mac/whatsapp-tests.swift" >> "$T/all.swift"
# The shipped target (macOS 13), so a call that needs a newer system fails here and not at release time.
swiftc -O -target arm64-apple-macos13.0 -o "$T/t" "$T/all.swift" 2>&1
"$T/t"
