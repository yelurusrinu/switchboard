#!/usr/bin/env bash
#
# Check every factual claim in ADR 008 and 009 against this machine.
#
#   bash web/scripts/verify-decisions.sh      (from anywhere)
#
# The two open decision records quote measurements: that the app is ad-hoc
# signed, that Gatekeeper rejects it, that no signing identity exists here,
# that the UI library is at a particular version and consumed as a link. A
# record whose facts have quietly gone stale is worse than no record, because
# a decision gets made on it. This re-measures rather than trusting the prose.
# Run from the repository root regardless of where this was invoked. Every
# path below is relative to it, and run from web/ the script reported six
# failures that were entirely its own: empty codesign output read as "not
# ad-hoc", a missing README read as "undocumented".
cd "$(dirname "$0")/../.." || exit 1

pass=0; fail=0
ck() { if [ "$2" = "$3" ]; then echo "PASS  $1  ($2)"; pass=$((pass+1)); else echo "FAIL  $1  (got '$2', doc says '$3')"; fail=$((fail+1)); fi; }

APP="mac/build/Work Manager.app"
sig=$(codesign -dv "$APP" 2>&1 | grep -o 'Signature=[a-z]*' | cut -d= -f2)
ck "ADR008: signature is ad-hoc" "$sig" "adhoc"

team=$(codesign -dv "$APP" 2>&1 | grep -c 'TeamIdentifier=not set')
ck "ADR008: no team identifier" "$team" "1"

spctl -a "$APP" >/dev/null 2>&1 && verdict=accepted || verdict=rejected
ck "ADR008: gatekeeper rejects it" "$verdict" "rejected"

ids=$(security find-identity -v -p codesigning 2>/dev/null | grep -c 'valid identities found' >/dev/null; security find-identity -v -p codesigning 2>/dev/null | grep -oE '^ *[0-9]+ valid' | grep -oE '[0-9]+' || echo 0)
ck "ADR008: zero signing identities on this machine" "${ids:-0}" "0"

# ADR 008 says the README documents the workaround.
xattr=$(grep -c 'xattr -dr com.apple.quarantine' README.md)
ck "ADR008: README documents the quarantine workaround" "$xattr" "1"

# ADR 009: the library version the record quotes.
ver=$(python3 -c "import json;print(json.load(open('../equal-work-ui-lib/packages/ui/package.json'))['version'])")
ck "ADR009: quoted library version is current" "$ver" "0.20.3"

# ADR 009: web/ is pinned to public npm, which is the whole reason for the link.
pin=$(grep -c 'registry.npmjs.org' web/.npmrc)
ck "ADR009: web/.npmrc pins the public registry" "$pin" "1"

link=$(python3 -c "import json;print(json.load(open('web/package.json'))['dependencies']['@equal-work/ui'])")
ck "ADR009: the dependency really is a link" "$link" "link:../../equal-work-ui-lib/packages/ui"

# --- ADR 010: free to use, not open source ---
# The MIT text must be gone everywhere, not only from LICENSE. A stray "MIT"
# in the README would be the claim a reader actually believes.
mit=$(grep -c "Permission is hereby granted, free of charge" LICENSE)
ck "ADR010: the MIT grant is gone from LICENSE" "$mit" "0"

free=$(grep -c "Free to use. Not open source." LICENSE)
ck "ADR010: LICENSE states the terms plainly" "$free" "1"

readme_mit=$(git ls-files | xargs grep -l "MIT\. See" 2>/dev/null | wc -l | tr -d ' ')
ck "ADR010: nothing still claims MIT" "$readme_mit" "0"

# The packaged app, not just the source: this is what a user can actually read.
APP="mac/build/Work Manager.app"
if [ -d "$APP" ]; then
  rights=$(defaults read "$PWD/$APP/Contents/Info" NSHumanReadableCopyright 2>/dev/null | grep -c "All rights reserved")
  ck "ADR010: the built app declares the rights" "$rights" "1"
fi

# --- ADR 008 claims the signing path is ready but for the certificate ---
# Exercised rather than described: a wrong identity must stop the build, and
# notarising an unsigned build must be refused before the round trip.
build_fails=$(SIGN_IDENTITY="Developer ID Application: Nobody (XXXXXXXXXX)" \
  ./mac/build-app.sh >/dev/null 2>&1; echo $?)
ck "ADR008: a bad signing identity fails the build" "$build_fails" "1"

# That run stopped at the signing step, so mac/build/ now holds an unsigned
# bundle. Rebuilt here rather than left behind: a later check that reads the
# app's Info.plist would otherwise be reading a half-finished build.
./mac/build-app.sh >/dev/null 2>&1 || true

if [ -d "mac/build/Work Manager.app" ]; then
  notary_refuses=$(./scripts/notarize-mac.sh >/dev/null 2>&1; echo $?)
  ck "ADR008: notarising an unsigned build is refused" "$notary_refuses" "1"
fi

# --- the remote must stay private ---
# The licence reserves modification and redistribution, so a public repository
# would contradict it: the source would be readable by anyone while the terms
# say it is not licensed to them. Skipped when gh is unavailable or not
# authenticated rather than failed, since that is a missing tool and not a
# broken promise.
remote_url=$(git remote get-url origin 2>/dev/null || true)
if [ -n "$remote_url" ] && command -v gh >/dev/null 2>&1; then
  slug=$(echo "$remote_url" | sed -E 's#.*github\.com[:/]##; s#\.git$##')
  vis=$(gh repo view "$slug" --json visibility --jq .visibility 2>/dev/null || echo SKIP)
  if [ "$vis" = "SKIP" ]; then
    echo "SKIP  ADR010: repository visibility (gh cannot reach $slug)"
  else
    ck "ADR010: the remote is private" "$vis" "PRIVATE"
  fi
fi

echo
echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
