# Switchboard on GCP

One e2-small VM running Caddy (HTTPS on `<ip-with-dashes>.sslip.io`) and the Switchboard binary, one Cloud SQL Postgres 16 on a private IP in its own VPC, secrets in Secret Manager. Region asia-south1, project `blissful-answer-516610-p4`, gcloud config `switchboard`. Every script is idempotent and prints what it did; `PROJECT`, `REGION`, `ZONE` can be overridden from the environment.

## Order

1. `./00-apis.sh` enable APIs
2. `./10-network.sh` VPC, subnet, firewall, private services access, static IP
3. `./20-sql.sh` Cloud SQL, database, user; the DSN goes straight into Secret Manager
4. `./40-secrets.sh` creates the two empty Google secrets and prints the commands you run to fill them
5. `./30-vm.sh` service account, VM, daily snapshots; prints the hostname and the OAuth redirect URI
6. `./50-budget.sh` $100 budget, alerts at 50/80/100 percent
7. Create the OAuth client (below) and add its id and secret with the commands from step 4
8. `ALLOWED_EMAILS=you@example.com,friend@example.com ./60-deploy.sh`

`30-vm.sh` creates any missing secret itself, so 30 and 40 can run in either order. Your own account needs `roles/iap.tunnelResourceAccessor` and `roles/compute.osLogin` (or instance admin) for the IAP ssh and scp that 60 uses. Port 22 is open to the IAP range only.

## Cost, about $30 a month

e2-small about $15, db-f1-micro about $10, static IP, 20 GB disk, snapshots and secrets about $5. The budget only alerts; it does not stop spending.

## OAuth client (Google Cloud Console)

1. Google Auth Platform > Branding: app name, support email.
2. Audience: User type External. Leave it in Testing and add every person who may sign in under Test users (they must match `ALLOWED_EMAILS`).
3. Clients > Create client > Web application. Under Authorized redirect URIs add the exact URI printed by `30-vm.sh`: `https://<ip-with-dashes>.sslip.io/api/v1/auth/sso/callback`. No JavaScript origin is needed.
4. Copy the client id and secret into the two commands printed by `40-secrets.sh`. Then re-run `60-deploy.sh` or `sudo systemctl restart switchboard` on the VM (the secrets are re-read on every start).

The redirect URI depends on the static IP. Releasing `switchboard-ip` (teardown) changes the hostname and breaks the registered URI.

## Rollback

`./60-deploy.sh rollback` swaps `/opt/switchboard/switchboard` with `switchboard.prev` (the binary before the last deploy) and restarts. Running it twice swaps forward again. Data in `/var/lib/switchboard` and Postgres are not touched; the VM disk has 7 daily snapshots.

## What the deploy installs

Besides `switchboard.service` and Caddy: `vertexproxy.service` (127.0.0.1:7790, OpenAI-compatible front for Vertex AI, binary built from `backend/cmd/vertexproxy`) and `jcode.service` (daemon on the `vertex` provider profile, written to `/var/lib/switchboard/.jcode/config.toml` if missing). `switchboard-env` no longer fetches a Gemini API key; voice and agents use Vertex through the VM service account, which needs `roles/aiplatform.user`. Hand edits on the VM to these units are overwritten by the next `60-deploy.sh`.

## Logs and checks

`gcloud compute ssh switchboard-vm --zone asia-south1-a --tunnel-through-iap -- sudo journalctl -u switchboard -u caddy -n 100`

## Teardown

`./99-teardown.sh --yes` deletes the VM, snapshot schedule, Cloud SQL (and its data), IP, network, secrets, service account and budget. Run it again if Cloud SQL was still deleting when the peering removal was attempted.
