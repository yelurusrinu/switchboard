#!/bin/bash
# Compiles the environment rules for the server the app starts on their own and runs them (no Bluetooth, no window).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT
cat "$ROOT/mac/Sources/JcodeManagerApp/ChildEnvironment.swift" > "$T/all.swift"
cat "$ROOT/mac/child-environment-tests.swift" >> "$T/all.swift"
# The shipped target (macOS 13), so a call that needs a newer system fails here and not at release time.
swiftc -O -target arm64-apple-macos13.0 -o "$T/t" "$T/all.swift" 2>&1
"$T/t"
