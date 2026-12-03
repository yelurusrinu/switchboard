#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

ensure_secret "$SECRET_CLIENT_ID"
ensure_secret "$SECRET_CLIENT_SECRET"

say
say "Run these yourself, replacing VALUE (the leading space keeps them out of shell history in zsh/bash with HISTCONTROL=ignorespace):"
say " printf %s 'VALUE' | CLOUDSDK_ACTIVE_CONFIG_NAME=switchboard gcloud secrets versions add $SECRET_CLIENT_ID --project $PROJECT --data-file=-"
say " printf %s 'VALUE' | CLOUDSDK_ACTIVE_CONFIG_NAME=switchboard gcloud secrets versions add $SECRET_CLIENT_SECRET --project $PROJECT --data-file=-"
