#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

[[ "${1:-}" == "--yes" ]] || { say "refusing: this deletes the VM, Cloud SQL, secrets, network and budget. Re-run with --yes"; exit 1; }

try() { "$@" >/dev/null 2>&1 && say "ok: $*" || say "skipped: $*"; }

try g compute instances delete "$VM" --zone "$ZONE" --quiet
try g compute resource-policies delete switchboard-daily --region "$REGION" --quiet
try g sql instances delete "$SQL_INSTANCE" --quiet
try g compute addresses delete "$IP_NAME" --region "$REGION" --quiet
try g services vpc-peerings delete --service=servicenetworking.googleapis.com --network "$VPC" --quiet
try g compute addresses delete "$PSA_RANGE" --global --quiet
try g compute firewall-rules delete switchboard-allow-web switchboard-allow-iap-ssh --quiet
try g compute networks subnets delete "$SUBNET" --region "$REGION" --quiet
try g compute networks delete "$VPC" --quiet
for s in "${SECRETS[@]}"; do try g secrets delete "$s" --quiet; done
try g iam service-accounts delete "$SA_EMAIL" --quiet
for role in roles/logging.logWriter roles/monitoring.metricWriter; do
  try g projects remove-iam-policy-binding "$PROJECT" --member="serviceAccount:$SA_EMAIL" --role="$role" --condition=None
done

billing=$(g billing projects describe "$PROJECT" --format='value(billingAccountName)' 2>/dev/null || true)
billing=${billing#billingAccounts/}
if [[ -n "$billing" ]]; then
  b=$(g billing budgets list --billing-account "$billing" --filter="displayName=switchboard-budget" --format='value(name)' 2>/dev/null || true)
  [[ -z "$b" ]] || try g billing budgets delete "$b" --billing-account "$billing"
fi
say "teardown finished; 'skipped' lines were already absent or failed (re-run to retry, sql deletion must finish before the peering can go)"
