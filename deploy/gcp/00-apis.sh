#!/usr/bin/env bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source "$here/lib.sh"

g services enable compute.googleapis.com sqladmin.googleapis.com servicenetworking.googleapis.com \
  secretmanager.googleapis.com iap.googleapis.com billingbudgets.googleapis.com
say "enabled: compute sqladmin servicenetworking secretmanager iap billingbudgets"
