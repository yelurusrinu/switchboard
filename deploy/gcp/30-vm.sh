#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

if g iam service-accounts describe "$SA_EMAIL" >/dev/null 2>&1; then
  say "service account $SA_EMAIL exists"
else
  g iam service-accounts create "$SA_NAME" --display-name="Switchboard VM"
  say "service account $SA_EMAIL created"
fi

for s in "${SECRETS[@]}"; do
  ensure_secret "$s"
  g secrets add-iam-policy-binding "$s" --member="serviceAccount:$SA_EMAIL" \
    --role=roles/secretmanager.secretAccessor --condition=None >/dev/null
done
say "secretAccessor granted on ${SECRETS[*]}"

for role in roles/logging.logWriter roles/monitoring.metricWriter roles/aiplatform.user; do
  g projects add-iam-policy-binding "$PROJECT" --member="serviceAccount:$SA_EMAIL" \
    --role="$role" --condition=None >/dev/null
done
say "logWriter and metricWriter granted"

if g compute instances describe "$VM" --zone "$ZONE" >/dev/null 2>&1; then
  say "vm $VM exists"
else
  g compute instances create "$VM" --zone "$ZONE" --machine-type=e2-small \
    --image-family=debian-12 --image-project=debian-cloud \
    --boot-disk-size=20GB --boot-disk-type=pd-balanced \
    --subnet "$SUBNET" --address "$IP_NAME" --tags=switchboard-web \
    --service-account "$SA_EMAIL" --scopes=cloud-platform \
    --shielded-secure-boot --shielded-vtpm --shielded-integrity-monitoring
  say "vm $VM created"
fi

if g compute resource-policies describe switchboard-daily --region "$REGION" >/dev/null 2>&1; then
  say "snapshot schedule switchboard-daily exists"
else
  g compute resource-policies create snapshot-schedule switchboard-daily --region "$REGION" \
    --daily-schedule --start-time=20:00 --max-retention-days=7 \
    --on-source-disk-delete=keep-auto-snapshots
  say "snapshot schedule switchboard-daily created"
fi
if g compute disks describe "$VM" --zone "$ZONE" --format='value(resourcePolicies)' | grep -q switchboard-daily; then
  say "schedule already attached to disk $VM"
else
  g compute disks add-resource-policies "$VM" --zone "$ZONE" --resource-policies=switchboard-daily
  say "schedule attached to disk $VM"
fi

host=$(sslip_host)
say "hostname:     $host"
say "public url:   https://$host"
say "oauth redirect uri: https://$host/api/v1/auth/sso/callback"
