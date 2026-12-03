#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

AMOUNT="${BUDGET_AMOUNT:-8800}"
CURRENCY="${BUDGET_CURRENCY:-INR}"
NAME=switchboard-budget

billing=$(g billing projects describe "$PROJECT" --format='value(billingAccountName)')
billing=${billing#billingAccounts/}
[[ -n "$billing" ]] || { say "project has no billing account"; exit 1; }
number=$(g projects describe "$PROJECT" --format='value(projectNumber)')

existing=$(g billing budgets list --billing-account "$billing" --filter="displayName=$NAME" --format='value(name)')
if [[ -n "$existing" ]]; then
  say "budget $NAME exists ($existing)"
  exit 0
fi
g billing budgets create --billing-account "$billing" --display-name "$NAME" \
  --budget-amount "${AMOUNT}${CURRENCY}" --filter-projects "projects/$number" \
  --threshold-rule=percent=0.5 --threshold-rule=percent=0.8 --threshold-rule=percent=1.0
say "budget $NAME created: $AMOUNT $CURRENCY, alerts at 50% 80% 100% (account $billing)"
