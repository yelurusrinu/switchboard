#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

if g sql instances describe "$SQL_INSTANCE" >/dev/null 2>&1; then
  say "instance $SQL_INSTANCE exists"
else
  g sql instances create "$SQL_INSTANCE" --database-version=POSTGRES_16 --edition=ENTERPRISE \
    --tier=db-f1-micro --storage-type=HDD --storage-size=10GB --availability-type=zonal \
    --zone "$ZONE" --network "projects/$PROJECT/global/networks/$VPC" \
    --no-assign-ip --backup --backup-start-time=21:00
  say "instance $SQL_INSTANCE created"
fi

if g sql databases describe switchboard --instance "$SQL_INSTANCE" >/dev/null 2>&1; then
  say "database switchboard exists"
else
  g sql databases create switchboard --instance "$SQL_INSTANCE"
  say "database switchboard created"
fi

ensure_secret "$SECRET_DB"
has_version=$(g secrets versions list "$SECRET_DB" --limit=1 --format='value(name)')
user_exists=$(g sql users list --instance "$SQL_INSTANCE" --filter='name=switchboard' --format='value(name)')

if [[ -n "$has_version" && -n "$user_exists" ]]; then
  say "user switchboard and a $SECRET_DB version exist; password untouched"
  exit 0
fi

private_ip=$(g sql instances describe "$SQL_INSTANCE" --format='value(ipAddresses[0].ipAddress)')
pw=$(openssl rand -hex 24)
if [[ -n "$user_exists" ]]; then
  g sql users set-password switchboard --instance "$SQL_INSTANCE" --password "$pw" >/dev/null
  say "user switchboard password reset"
else
  g sql users create switchboard --instance "$SQL_INSTANCE" --password "$pw" >/dev/null
  say "user switchboard created"
fi
printf 'postgres://switchboard:%s@%s:5432/switchboard?sslmode=require' "$pw" "$private_ip" |
  g secrets versions add "$SECRET_DB" --data-file=- >/dev/null
say "dsn stored in secret $SECRET_DB (private ip $private_ip)"
