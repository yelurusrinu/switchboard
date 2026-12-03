#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"
root=$(cd "$here/../.." && pwd)

ssh_vm() { g compute ssh "$VM" --zone "$ZONE" --tunnel-through-iap --command "$1"; }

if [[ "${1:-}" == rollback ]]; then
  g compute scp --zone "$ZONE" --tunnel-through-iap "$here/remote-install.sh" "$VM:/tmp/switchboard-remote-install.sh"
  ssh_vm "sudo bash /tmp/switchboard-remote-install.sh rollback"
  say "rolled back on $VM"
  exit 0
fi

: "${ALLOWED_EMAILS:?set ALLOWED_EMAILS to a comma list of lowercase emails}"
ALLOWED_DOMAINS="${ALLOWED_DOMAINS:-}"
host=$(sslip_host)

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

(cd "$root/web" && pnpm build)
(cd "$root/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$tmp/switchboard" ./cmd/server)
(cd "$root/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$tmp/vertexproxy" ./cmd/vertexproxy)
say "built $(du -h "$tmp/switchboard" | cut -f1) binary with embedded web assets"

ssh_vm "rm -rf /tmp/switchboard-stage && mkdir -p /tmp/switchboard-stage"
g compute scp --zone "$ZONE" --tunnel-through-iap "$tmp/switchboard" "$tmp/vertexproxy" "$here/remote-install.sh" "$VM:/tmp/switchboard-stage/"
ssh_vm "sudo env HOST=$(printf %q "$host") PROJECT=$(printf %q "$PROJECT") ALLOWED_EMAILS=$(printf %q "$ALLOWED_EMAILS") ALLOWED_DOMAINS=$(printf %q "$ALLOWED_DOMAINS") bash /tmp/switchboard-stage/remote-install.sh install"

say "checking https://$host/healthz (Caddy may need a minute to get the certificate)"
for _ in $(seq 1 12); do
  if curl -fsS --max-time 10 "https://$host/healthz"; then
    say
    say "deployed: https://$host"
    exit 0
  fi
  sleep 10
done
say "healthz did not answer; check: gcloud compute ssh $VM --tunnel-through-iap -- sudo journalctl -u switchboard -u caddy -n 50"
exit 1
