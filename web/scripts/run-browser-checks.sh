#!/usr/bin/env bash
# Run the real-Chromium checks against a freshly built binary.
#
# Two traps this avoids, both of which produced misleading results before:
#   1. The Go binary EMBEDS the web assets, so `pnpm build` alone changes nothing
#      that a running server serves. The binary is rebuilt here every time.
#   2. Each check script bootstraps its own administrator, so it needs a database
#      with no account yet. Each gets its own fresh file.
#
#   ./scripts/run-browser-checks.sh
set -euo pipefail

cd "$(dirname "$0")/.."
root=$(pwd)/..

echo "== building the frontend into the embed directory"
pnpm build >/dev/null 2>&1

echo "== building the server binary (embeds the assets just built)"
(cd "$root/backend" && go build -o /tmp/jm-checks ./cmd/server)

served_hash=""
pids=()
cleanup() {
  for pid in "${pids[@]:-}"; do kill "$pid" 2>/dev/null || true; done
}
trap cleanup EXIT

run_check() {
  local name=$1 script=$2 port=$3
  local db="/tmp/jm-check-${name}-$$.db"
  rm -f "$db"

  /tmp/jm-checks --addr "127.0.0.1:${port}" --db "$db" >"/tmp/jm-check-${name}.log" 2>&1 &
  local server_pid=$!
  pids+=("$server_pid")

  # Refuse to reuse a port someone else owns. Without this the server exits with
  # "address already in use" and the check merely times out looking for the UI,
  # which reads like a product failure instead of a stale process.
  if lsof -nP -iTCP:"${port}" -sTCP:LISTEN >/dev/null 2>&1; then
    echo "PORT ${port} IS ALREADY IN USE by:"
    lsof -nP -iTCP:"${port}" -sTCP:LISTEN | tail -n +2
    echo "Stop it (or pick another port) before running the checks."
    exit 1
  fi

  # Wait for the port rather than sleeping a fixed amount.
  for _ in $(seq 1 40); do
    if curl -sf --max-time 2 "http://127.0.0.1:${port}/api/v1/health" >/dev/null; then break; fi
    # A server that died on startup will never answer; surface its log instead of
    # waiting out the full timeout.
    if ! kill -0 "$server_pid" 2>/dev/null; then
      echo "server for ${name} exited during startup:"
      tail -5 "/tmp/jm-check-${name}.log"
      exit 1
    fi
    sleep 0.25
  done

  # Confirm the server is serving the assets that were just built, so a stale
  # binary cannot silently pass the checks.
  local hash
  hash=$(curl -s --max-time 5 "http://127.0.0.1:${port}/" | grep -o 'index-[A-Za-z0-9_-]*\.js' | head -1)
  local built
  built=$(ls "$root/backend/internal/web/dist/assets" | grep -o 'index-[A-Za-z0-9_-]*\.js' | head -1)
  if [ "$hash" != "$built" ]; then
    echo "STALE ASSETS: server serves $hash but the build produced $built"
    exit 1
  fi
  served_hash=$hash

  echo
  echo "======== ${name} (serving ${hash})"
  if [ "$name" = "actions" ] || [ "$name" = "row-actions" ] || [ "$name" = "six-items" ] || [ "$name" = "expand" ] || [ "$name" = "paste" ] || [ "$name" = "composer" ] || [ "$name" = "interrupt" ] || [ "$name" = "isolation" ] || [ "$name" = "composer-ux" ] || [ "$name" = "dictation" ] || [ "$name" = "claude" ] || [ "$name" = "queue-badge" ] || [ "$name" = "bubble-overflow" ] || [ "$name" = "queue-edit" ]; then
    node "$script" "http://127.0.0.1:${port}"
  else
    node "$script" --base "http://127.0.0.1:${port}"
  fi
}

run_check browser scripts/browser-check.mjs 7811
run_check groups scripts/groups-check.mjs 7812
run_check actions scripts/actions-check.mjs 7813
run_check row-actions scripts/row-actions-check.mjs 7814
run_check six-items scripts/six-items-check.mjs 7815
run_check expand scripts/expand-check.mjs 7816
run_check paste scripts/paste-check.mjs 7817
# The composer's `@` picker and Escape-to-interrupt. `interrupt` creates a
# session of its own and stops it, so it proves the confirm-and-actually-stop
# path without touching anyone's work.
run_check composer scripts/composer-check.mjs 7818
run_check interrupt scripts/interrupt-own-turn-check.mjs 7819
# One session must never serve another's transcript. This needs the live bridge:
# the crossing came from two concurrent opens racing over one attachment, which
# no unit test reproduces.
run_check isolation scripts/session-isolation-check.mjs 7820
# Escape-then-Enter, editing the running prompt, the expanded editor, and
# markdown in the composer. Needs a browser: focus, portalled modals, and the
# built bundle are exactly what jsdom cannot vouch for.
run_check composer-ux scripts/composer-ux-check.mjs 7821
# Double-space to dictate. Needs a real browser for a real MediaRecorder, a real
# microphone permission, and real keystroke timing: the guard that makes this
# safe is a 400ms judgement, which no unit test can vouch for. Chromium is given
# a synthetic microphone, so nothing is recorded from the machine.
run_check dictation scripts/dictation-gesture-check.mjs 7822
# Claude Code as a second runtime: created from the same dialog, opened at the
# same URL, conversing, with its unsupported controls absent. Needs a browser
# because the whole design is that the existing UI serves both runtimes; it
# skips itself when the CLI is not installed.
run_check claude scripts/claude-runtime-check.mjs 7823
# The queue badge belongs to the message box, not the window. Needs a browser at
# a wide viewport: the badge is absolutely positioned, so only real geometry can
# say which element it is anchored to, and the drift is invisible at 1440px.
run_check queue-badge scripts/queue-badge-position-check.mjs 7824
# A long path must wrap inside its bubble. Needs a browser: jsdom does no
# layout, so the text has no width there and every geometric assertion passes
# vacuously, which is exactly how the first version of this check missed it.
run_check bubble-overflow scripts/bubble-overflow-check.mjs 7825
# Editing a held prompt, and the transcript's copy and edit icons. Needs a
# browser for a real system clipboard, and because the composer holds a message
# locally while a turn runs, which is the path a user actually takes.
run_check queue-edit scripts/queue-edit-check.mjs 7826

echo
echo "ALL BROWSER CHECKS PASSED against ${served_hash}"
