#!/usr/bin/env bash
# Compiles and runs the call watcher's decision (CallDecision in main.swift) on its own, with tests.
# Usage: mac/test-call-decision.sh   (exit 0 = all pass)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
# The decision is the text between the two markers: no AppKit, so it builds alone.
awk '/^\/\/ BEGIN CallDecision/{on=1;next} /^\/\/ END CallDecision/{on=0} on' "$ROOT/mac/Sources/JcodeManagerApp/main.swift" > "$TMP/decision.swift"
{ echo "import Foundation"; cat "$TMP/decision.swift"; cat "$ROOT/mac/call-decision-tests.swift"; } > "$TMP/main.swift"
swiftc -O -o "$TMP/t" "$TMP/main.swift"
"$TMP/t"
