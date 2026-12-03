#!/usr/bin/env bash
# A stable signing identity for local builds of Dispatch.
#
# Why: macOS remembers permissions (Screen Recording, Accessibility) against the
# app's code signature. An ad-hoc signature is different for every build, so
# after each release the Settings list still shows Dispatch as enabled while the
# new build is not allowed, and "Look at my screen" and the Fn key stop working.
# A certificate that stays the same gives every build the same requirement, so a
# permission is granted once and survives releases.
#
# What this makes: a self-signed code-signing certificate in its OWN keychain
# file (~/.jcode/signing/dispatch-signing.keychain-db, empty password). It does
# not touch your login keychain and is not added to any trust list. Run it once;
# it does nothing if the identity already exists. build-app.sh uses it.
#
# This is not a Developer ID: a copy someone else downloads is still blocked by
# Gatekeeper (see docs/ADR/008-code-signing.md).
set -euo pipefail
DIR="$HOME/.jcode/signing"
KC="$DIR/dispatch-signing.keychain-db"
NAME="Dispatch Local Signing"

if [[ -f "$KC" ]]; then
  security unlock-keychain -p "" "$KC" 2>/dev/null || true
  if security find-identity -p codesigning "$KC" 2>/dev/null | grep -q "$NAME"; then
    echo "$KC"
    exit 0
  fi
fi

mkdir -p "$DIR"
chmod 700 "$DIR"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cat > "$TMP/cert.cnf" <<CNF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $NAME
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
CNF
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$TMP/k.pem" -out "$TMP/c.pem" -days 3650 -config "$TMP/cert.cnf" >/dev/null 2>&1
openssl pkcs12 -export -inkey "$TMP/k.pem" -in "$TMP/c.pem" -out "$TMP/c.p12" -passout pass:dispatch -name "$NAME" >/dev/null 2>&1
rm -f "$KC"
security create-keychain -p "" "$KC"
security set-keychain-settings "$KC"
security unlock-keychain -p "" "$KC"
security import "$TMP/c.p12" -k "$KC" -P dispatch -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k "" "$KC" >/dev/null 2>&1
chmod 600 "$KC"
echo "$KC"
