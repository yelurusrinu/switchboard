#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

if g compute networks describe "$VPC" >/dev/null 2>&1; then
  say "network $VPC exists"
else
  g compute networks create "$VPC" --subnet-mode=custom
  say "network $VPC created"
fi

if g compute networks subnets describe "$SUBNET" --region "$REGION" >/dev/null 2>&1; then
  say "subnet $SUBNET exists"
else
  g compute networks subnets create "$SUBNET" --network "$VPC" --region "$REGION" \
    --range=10.20.0.0/24 --enable-private-ip-google-access
  say "subnet $SUBNET created"
fi

ensure_rule() {
  local name=$1; shift
  if g compute firewall-rules describe "$name" >/dev/null 2>&1; then
    say "firewall $name exists"
  else
    g compute firewall-rules create "$name" --network "$VPC" --direction=INGRESS --action=allow "$@"
    say "firewall $name created"
  fi
}
ensure_rule switchboard-allow-web --rules=tcp:80,tcp:443 --source-ranges=0.0.0.0/0 --target-tags=switchboard-web
ensure_rule switchboard-allow-iap-ssh --rules=tcp:22 --source-ranges=35.235.240.0/20 --target-tags=switchboard-web

if g compute addresses describe "$PSA_RANGE" --global >/dev/null 2>&1; then
  say "psa range $PSA_RANGE exists"
else
  g compute addresses create "$PSA_RANGE" --global --purpose=VPC_PEERING --prefix-length=24 --network "$VPC"
  say "psa range $PSA_RANGE created"
fi

if g services vpc-peerings list --network "$VPC" --format='value(peering)' 2>/dev/null | grep -q servicenetworking-googleapis-com; then
  say "private services peering exists"
else
  g services vpc-peerings connect --service=servicenetworking.googleapis.com --ranges="$PSA_RANGE" --network "$VPC"
  say "private services peering connected"
fi

if g compute addresses describe "$IP_NAME" --region "$REGION" >/dev/null 2>&1; then
  say "static ip $IP_NAME exists"
else
  g compute addresses create "$IP_NAME" --region "$REGION"
  say "static ip $IP_NAME reserved"
fi
say "external ip: $(g compute addresses describe "$IP_NAME" --region "$REGION" --format='value(address)')"
