#!/usr/bin/env bash
# Compiles and runs the pet's placement and drag maths (PetGeometry in main.swift) on its own, with tests.
# Usage: mac/test-pet-geometry.sh   (exit 0 = all pass)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
awk '/^\/\/ BEGIN PetGeometry/{on=1;next} /^\/\/ END PetGeometry/{on=0} on' "$ROOT/mac/Sources/JcodeManagerApp/main.swift" > "$TMP/geometry.swift"
{ echo "import Foundation"; cat "$TMP/geometry.swift"; cat "$ROOT/mac/pet-geometry-tests.swift"; } > "$TMP/main.swift"
swiftc -O -o "$TMP/t" "$TMP/main.swift"
"$TMP/t"
