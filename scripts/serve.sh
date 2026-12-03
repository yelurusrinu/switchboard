#!/usr/bin/env bash
#
# Start the Manager so it outlives the terminal that started it.
#
# The dev servers kept dying with a clean SIGTERM: `go run` leaves a child
# process attached to whatever shell launched it, and when that shell's process
# group is cleaned up the signal reaches the server too. `nohup` alone is not
# enough, because nohup only ignores SIGHUP.
#
# So this builds a real binary and detaches it from the terminal entirely, which
# is also closer to how the Manager actually ships: one executable with the web
# assets embedded.
#
#   scripts/serve.sh          # build and start on 127.0.0.1:7777
#   scripts/serve.sh restart  # rebuild and restart — the usual one after a change
#   scripts/serve.sh stop     # stop it
#   scripts/serve.sh status   # is it up
#
# Stopping the Manager never stops jcode: sessions outlive it by design.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
binary="$root/equal-work-manager"
log="${JCM_LOG:-/tmp/equal-work-manager.log}"
addr="${JCM_ADDR:-127.0.0.1:7777}"

running_pid() {
  # Matched on the flag rather than the path: the process may have been started
  # as ./equal-work-manager, so its argv does not contain the absolute path. The
  # Vite dev server and this script both mention "equal-work-manager" too, so the
  # pattern has to be specific enough to exclude them.
  pgrep -f 'equal-work-manager +-dev' 2>/dev/null | while read -r pid; do
    # pgrep -f also matches the shell running this script. Only the server
    # itself has equal-work-manager as its executable name.
    case "$(ps -o comm= -p "$pid" 2>/dev/null)" in
      *equal-work-manager) echo "$pid"; return ;;
    esac
  done | head -1
}

# kill returns as soon as the signal is sent, not when the process is gone. A
# restart that does not wait races the old process for the port and the new one
# dies with "address already in use".
stop_and_wait() {
  local pid
  pid="$(running_pid || true)"
  [ -n "$pid" ] || return 1

  kill "$pid"
  for _ in $(seq 1 50); do
    kill -0 "$pid" 2>/dev/null || return 0
    sleep 0.1
  done
  # Still there after 5s: it is not going to shut down politely.
  kill -9 "$pid" 2>/dev/null || true
  sleep 0.5
  return 0
}

case "${1:-start}" in
  status)
    pid="$(running_pid || true)"
    if [ -n "$pid" ]; then
      echo "running (pid $pid) on http://$addr"
      curl -s "http://$addr/api/v1/health" && echo
    else
      echo "not running"
      exit 1
    fi
    ;;

  stop)
    pid="$(running_pid || true)"
    if stop_and_wait; then
      echo "stopped (pid $pid); jcode sessions were left running"
    else
      echo "not running"
    fi
    ;;

  restart)
    # The one to reach for after changing code. Plain `start` deliberately
    # refuses to touch a running server, so it looks like it worked while
    # actually serving the old build.
    pid="$(running_pid || true)"
    if stop_and_wait; then
      echo "stopped (pid $pid)"
    fi
    exec "$0" start
    ;;

  start)
    pid="$(running_pid || true)"
    if [ -n "$pid" ]; then
      echo "already running (pid $pid) on http://$addr"
      exit 0
    fi

    # Refuse before building if the port is taken by something that is not us.
    #
    # `running_pid` above only finds *our* server, so a different process on
    # the same port slipped through: the bind failed, and the start loop's
    # health check succeeded against that other process, so this reported
    # "started" and exited 0 for a server that had already died. Seen on EC2,
    # where start said started and status said not running in one breath.
    #
    # Checked here rather than after launching, because the loop cannot win
    # that race: curl reaches the other process before ours has finished
    # writing why it gave up.
    if curl -s -o /dev/null --max-time 2 "http://$addr/api/v1/health"; then
      echo "something is already listening on $addr, and it is not this server." >&2

      # Name it. "Stop it first" is useless advice when the reader has no idea
      # what "it" is, and finding out means knowing which of lsof, ss or fuser
      # this box has. Whichever exists is used; if none do, say so plainly
      # rather than printing nothing and looking broken.
      port="${addr##*:}"
      if command -v lsof >/dev/null 2>&1; then
        holder=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN 2>/dev/null | tail -n +2)
      elif command -v ss >/dev/null 2>&1; then
        holder=$(ss -lptn "sport = :$port" 2>/dev/null | tail -n +2)
      elif command -v fuser >/dev/null 2>&1; then
        holder=$(fuser -n tcp "$port" 2>/dev/null)
      else
        holder=""
      fi

      if [ -n "$holder" ]; then
        echo "  it is:" >&2
        echo "$holder" | sed 's/^/    /' >&2
      else
        # A port held by another user's process is invisible without root,
        # which is a normal situation on a shared box rather than a failure.
        echo "  could not identify the process; try: sudo lsof -nP -iTCP:$port -sTCP:LISTEN" >&2
      fi

      # An older Manager is the common case, and restart already handles it, so
      # offer that before suggesting a different port.
      echo >&2
      echo "  If that is an older Manager:  $0 restart" >&2
      echo "  Otherwise, use another port:  JCM_ADDR=127.0.0.1:7778 $0 start" >&2
      exit 1
    fi

    # The web assets are embedded in the binary, so they have to be built first
    # or the server serves whatever was there last.
    echo "building web assets..."
    (cd "$root/web" && pnpm build >/dev/null)
    echo "building server..."
    (cd "$root/backend" && go build -o "$binary" ./cmd/server)

    # setsid does not exist on macOS, so the shell's own job control does the
    # detaching: redirect all three streams away from the terminal, then disown.
    #
    # The JCM_SSO_* variables are inherited from this shell rather than passed
    # as flags. A flag value is visible to every user on the box through `ps`,
    # and the client secret is one of them. See backend/cmd/server/sso.go, and
    # docs/DEPLOYMENT.md for where to keep them.
    # On a loopback bind this is one person's own machine, so a super
    # administrator browsing their own home directory is the expected thing
    # rather than a privilege escalation: their checkouts live outside
    # ~/workspaces and were unreachable. Only defaulted here, only for
    # loopback, and an explicit value always wins. See backend/internal/api/workspace.go.
    case "$addr" in
      127.0.0.1:*|localhost:*|"[::1]":*)
        export JCM_SUPERADMIN_ROOT="${JCM_SUPERADMIN_ROOT:-$HOME}"
        ;;
    esac

    nohup "$binary" -dev -addr "$addr" >"$log" 2>&1 </dev/null &
    started_pid=$!
    disown

    # Wait on the process, not only on the port.
    #
    # Polling /api/v1/health alone proves something answers on that address,
    # which is not the same as our server being alive. With the port already
    # taken -- another Manager, a stale copy, anything -- the new process exits
    # immediately with "address already in use" while the health check happily
    # succeeds against whatever holds the port, so this printed "started" and
    # exited 0 for a server that was already dead. Reported from an EC2 box
    # where `start` said started and `status` said not running in one breath.
    # The server's own log is the honest witness, not the port and not the pid.
    #
    # A passing health check proves only that something answers on that
    # address; with the port already taken it is the squatter answering while
    # our process exits. `kill -0` is no better, because a disowned child that
    # has just exited still reports alive for a moment. Both were tried, and
    # both reported "started" for a server that was already dead -- exactly
    # what was seen on EC2, where start said started and status said not
    # running in the same breath.
    #
    # What cannot be faked is the process writing why it gave up.
    for _ in $(seq 1 30); do
      if grep -qi 'level=ERROR msg=fatal' "$log" 2>/dev/null; then
        echo "the server could not start:" >&2
        grep -i 'level=ERROR msg=fatal' "$log" | tail -1 | sed 's/^/  /' >&2
        case "$(cat "$log")" in
          *"address already in use"*)
            echo "  Something else already holds $addr. Stop it, or use another port:" >&2
            echo "    JCM_ADDR=127.0.0.1:7778 $0 start" >&2
            ;;
          *"no identity provider is configured"*)
            echo "  This address is reachable from the network, so it needs a way to sign in." >&2
            echo "  Set the JCM_SSO_* variables, or bind loopback:" >&2
            echo "    JCM_ADDR=127.0.0.1:${addr##*:} $0 start" >&2
            echo "  See docs/DEPLOYMENT.md." >&2
            ;;
        esac
        exit 1
      fi
      if curl -s -o /dev/null "http://$addr/api/v1/health"; then
        echo "started on http://$addr (log: $log)"
        # Say it, rather than leaving it to be discovered from a browser that
        # cannot reach the box. The default is right for a laptop and wrong for
        # a server, and the two failures look identical: a loopback bind and a
        # closed security group both end at "this site can't be reached".
        case "$addr" in
          127.0.0.1:*|localhost:*|"[::1]":*)
            echo "  loopback only: reachable from this machine, not from the network." >&2
            echo "  For a server:  JCM_ADDR=0.0.0.0:${addr##*:} $0 restart" >&2
            echo "  Then open the port in the security group. See docs/DEPLOYMENT.md." >&2
            ;;
          *)
            # Reachable from the network, so somebody has to be able to sign
            # in. The server refuses to start in this state, but saying which
            # variables are missing here is cheaper than reading a stack of
            # log lines to find out.
            if [ -z "${JCM_SSO_ISSUER:-}" ]; then
              echo "  no identity provider configured; sign-in is unavailable." >&2
              echo "  Set JCM_SSO_ISSUER, JCM_SSO_DOMAIN, JCM_SSO_CLIENT_ID," >&2
              echo "      JCM_SSO_CLIENT_SECRET, JCM_SSO_REDIRECT_URL and" >&2
              echo "      JCM_SSO_ALLOWED_DOMAINS. See docs/DEPLOYMENT.md." >&2
            fi
            ;;
        esac
        exit 0
      fi
      sleep 1
    done
    echo "did not come up in 30s; see $log" >&2
    exit 1
    ;;

  *)
    echo "usage: $0 [start|restart|stop|status]" >&2
    exit 2
    ;;
esac
