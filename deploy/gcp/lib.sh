export CLOUDSDK_ACTIVE_CONFIG_NAME=switchboard
PROJECT="${PROJECT:-blissful-answer-516610-p4}"
REGION="${REGION:-asia-south1}"
ZONE="${ZONE:-asia-south1-a}"
VPC=switchboard-vpc
SUBNET=switchboard-subnet
IP_NAME=switchboard-ip
PSA_RANGE=switchboard-psa
SQL_INSTANCE=switchboard-pg
VM=switchboard-vm
SA_NAME=switchboard-vm
SA_EMAIL="$SA_NAME@$PROJECT.iam.gserviceaccount.com"
SECRET_DB=switchboard-database-url
SECRET_CLIENT_ID=switchboard-google-client-id
SECRET_CLIENT_SECRET=switchboard-google-client-secret
SECRET_GEMINI=switchboard-gemini-api-key
SECRET_CONTENT_KEY=switchboard-content-key
SECRETS=("$SECRET_DB" "$SECRET_CLIENT_ID" "$SECRET_CLIENT_SECRET" "$SECRET_GEMINI" "$SECRET_CONTENT_KEY")

g() { gcloud --project "$PROJECT" "$@"; }
say() { printf '%s\n' "$*"; }

ensure_secret() {
  if g secrets describe "$1" >/dev/null 2>&1; then
    say "secret $1 exists"
  else
    g secrets create "$1" --replication-policy=automatic >/dev/null
    say "secret $1 created (empty)"
  fi
}

sslip_host() {
  local ip
  ip=$(g compute addresses describe "$IP_NAME" --region "$REGION" --format='value(address)')
  printf '%s.sslip.io' "${ip//./-}"
}
