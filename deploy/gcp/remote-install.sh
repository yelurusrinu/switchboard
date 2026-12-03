#!/usr/bin/env bash
# Runs as root on the VM. Env in: HOST PROJECT ALLOWED_EMAILS ALLOWED_DOMAINS. Arg: install | rollback
set -euo pipefail
STAGE=/tmp/switchboard-stage
BIN=/opt/switchboard/switchboard

if [[ "${1:-install}" == rollback ]]; then
  [[ -f $BIN.prev ]] || { echo "no $BIN.prev to roll back to"; exit 1; }
  mv "$BIN" "$BIN.next"
  mv "$BIN.prev" "$BIN"
  mv "$BIN.next" "$BIN.prev"
  systemctl restart switchboard
  echo "rolled back; previous binary kept as $BIN.prev"
  exit 0
fi

export DEBIAN_FRONTEND=noninteractive
if ! command -v caddy >/dev/null; then
  apt-get update -qq
  apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https curl gpg jq ca-certificates
  curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt >/etc/apt/sources.list.d/caddy-stable.list
  apt-get update -qq
  apt-get install -y -qq caddy
  echo "caddy installed"
fi
command -v jq >/dev/null || apt-get install -y -qq jq

id switchboard >/dev/null 2>&1 || useradd --system --home-dir /var/lib/switchboard --shell /usr/sbin/nologin switchboard
install -d -o root -g root -m 0755 /opt/switchboard
install -d -o switchboard -g switchboard -m 0750 /var/lib/switchboard
install -d -o root -g root -m 0755 /etc/switchboard

[[ -f $BIN ]] && cp -f "$BIN" "$BIN.prev"
install -o root -g root -m 0755 "$STAGE/switchboard" "$BIN.new"
mv -f "$BIN.new" "$BIN"
install -o root -g root -m 0755 "$STAGE/vertexproxy" /opt/switchboard/vertexproxy.new
mv -f /opt/switchboard/vertexproxy.new /opt/switchboard/vertexproxy

cat >/etc/switchboard/deploy.env <<DEPLOY
PROJECT=$PROJECT
SWITCHBOARD_PUBLIC_URL=https://$HOST
SWITCHBOARD_ALLOWED_EMAILS=$ALLOWED_EMAILS
SWITCHBOARD_ALLOWED_DOMAINS=$ALLOWED_DOMAINS
DEPLOY
chmod 0644 /etc/switchboard/deploy.env

cat >/usr/local/bin/switchboard-env <<'ENVSCRIPT'
#!/usr/bin/env bash
set -euo pipefail
source /etc/switchboard/deploy.env
token=$(curl -sf -H 'Metadata-Flavor: Google' \
  http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token | jq -r .access_token)
secret() {
  curl -sf -H "Authorization: Bearer $token" \
    "https://secretmanager.googleapis.com/v1/projects/$PROJECT/secrets/$1/versions/latest:access" |
    jq -r .payload.data | base64 -d
}
umask 077
tmp=$(mktemp /etc/switchboard/env.XXXXXX)
{
  printf 'SWITCHBOARD_DATABASE_URL=%s\n' "$(secret switchboard-database-url)"
  printf 'SWITCHBOARD_GOOGLE_CLIENT_ID=%s\n' "$(secret switchboard-google-client-id)"
  printf 'SWITCHBOARD_GOOGLE_CLIENT_SECRET=%s\n' "$(secret switchboard-google-client-secret)"
  printf 'JCM_CONTENT_KEY=%s\n' "$(secret switchboard-content-key)"
  printf 'SWITCHBOARD_SERVER_INBOX=1\n'
  printf 'SWITCHBOARD_VERTEX_PROJECT=%s\n' "$PROJECT"
  printf 'SWITCHBOARD_VERTEX_LOCATION=asia-south1\n'
  printf 'SWITCHBOARD_VERTEX_MODEL=gemini-3.8-live\n'
  printf 'SWITCHBOARD_DEMO_DATA=1\n'
  printf 'JCM_ASSISTANT_MODEL=vertex-gemini-3.8-flash\nJCM_ASSISTANT_PROVIDER_PROFILE=vertex\n'
  printf 'JCODE_PROVIDER_PROFILE=vertex\n'
  printf 'JCODE_MODEL=vertex-gemini-3.8-flash\n'
  printf 'OPENAI_COMPAT_API_KEY=unused\n'
  printf 'JCODE_OPENAI_COMPAT_API_BASE=http://127.0.0.1:7790/v1\n'
  printf 'JCODE_OPENAI_COMPAT_DEFAULT_MODEL=vertex-gemini-3.8-flash\n'
  printf 'JCODE_OPENAI_COMPAT_LOCAL_ENABLED=1\n'
  printf 'SWITCHBOARD_PUBLIC_URL=%s\n' "$SWITCHBOARD_PUBLIC_URL"
  printf 'SWITCHBOARD_ALLOWED_EMAILS=%s\n' "$SWITCHBOARD_ALLOWED_EMAILS"
  printf 'SWITCHBOARD_ALLOWED_DOMAINS=%s\n' "$SWITCHBOARD_ALLOWED_DOMAINS"
} >"$tmp"
chmod 0600 "$tmp"
mv "$tmp" /etc/switchboard/env
ENVSCRIPT
chmod 0755 /usr/local/bin/switchboard-env

cat >/etc/systemd/system/switchboard.service <<'UNIT'
[Unit]
Description=Switchboard
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=300
StartLimitBurst=10

[Service]
Type=simple
User=switchboard
Group=switchboard
WorkingDirectory=/var/lib/switchboard
Environment=HOME=/var/lib/switchboard
Environment=PATH=/var/lib/switchboard/.local/bin:/usr/local/bin:/usr/bin:/bin
Environment=JCODE_RUNTIME_DIR=/tmp/jcode-switchboard
ExecStartPre=+/usr/local/bin/switchboard-env
EnvironmentFile=-/etc/switchboard/env
ExecStart=/opt/switchboard/switchboard -addr 127.0.0.1:7777 -origins ${SWITCHBOARD_PUBLIC_URL} -db /var/lib/switchboard/manager.db -log-json
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=full
ReadWritePaths=/var/lib/switchboard /tmp
PrivateTmp=false
StandardOutput=journal
StandardError=journal
SyslogIdentifier=switchboard

[Install]
WantedBy=multi-user.target
UNIT

cat >/etc/caddy/Caddyfile <<CADDY
$HOST {
	encode zstd gzip

	handle /api/v1/hub/publish/* {
		request_body {
			max_size 300MB
		}
		reverse_proxy 127.0.0.1:7777 {
			flush_interval -1
			header_up X-Real-IP {remote_host}
		}
	}

	handle {
		request_body {
			max_size 25MB
		}
		reverse_proxy 127.0.0.1:7777 {
			flush_interval -1
			header_up X-Real-IP {remote_host}
		}
	}
}

CADDY
ip=${HOST%.sslip.io}
alt="${ip//./-}.sslip.io"
if [ "$alt" != "$HOST" ]; then
  printf '\n%s {\n\tredir https://%s{uri} permanent\n}\n' "$alt" "$HOST" >>/etc/caddy/Caddyfile
fi

if [ ! -x /var/lib/switchboard/.local/bin/jcode ]; then
  sudo -u switchboard -H bash -c 'cd ~ && curl -fsSL https://jcode.sh/install | bash'
fi

cfg=/var/lib/switchboard/.jcode/config.toml
if ! grep -qs '^\[providers.vertex\]' "$cfg"; then
  install -d -o switchboard -g switchboard -m 0755 /var/lib/switchboard/.jcode
  cat >>"$cfg" <<'JCFG'
[providers.vertex]
type = "openai-compatible"
base_url = "http://127.0.0.1:7790/v1"
auth = "bearer"
api_key_env = "OPENAI_COMPAT_API_KEY"
default_model = "vertex-gemini-3.8-flash"
requires_api_key = true
[[providers.vertex.models]]
id = "vertex-gemini-3.8-flash"
JCFG
  chown switchboard:switchboard "$cfg"
fi

cat >/etc/systemd/system/vertexproxy.service <<'VUNIT'
[Unit]
Description=Vertex AI OpenAI-compatible proxy for jcode
After=network-online.target
Wants=network-online.target

[Service]
User=switchboard
Group=switchboard
EnvironmentFile=-/etc/switchboard/deploy.env
ExecStart=/opt/switchboard/vertexproxy -addr 127.0.0.1:7790 -project ${PROJECT}
Restart=always
RestartSec=3
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
VUNIT

# jcode's daemon owns /tmp/jcode-switchboard/jcode.sock and quits after 5 idle minutes; nothing else restarts it on a server.
cat >/etc/systemd/system/jcode.service <<'JUNIT'
[Unit]
Description=jcode daemon for Switchboard
After=network-online.target vertexproxy.service
Wants=network-online.target

[Service]
User=switchboard
Group=switchboard
WorkingDirectory=/var/lib/switchboard
Environment=HOME=/var/lib/switchboard
Environment=PATH=/var/lib/switchboard/.local/bin:/usr/local/bin:/usr/bin:/bin
Environment=JCODE_RUNTIME_DIR=/tmp/jcode-switchboard
Environment=JCODE_PROVIDER_PROFILE=vertex
Environment=JCODE_MODEL=vertex-gemini-3.8-flash
Environment=OPENAI_COMPAT_API_KEY=unused
Environment=JCODE_OPENAI_COMPAT_API_BASE=http://127.0.0.1:7790/v1
Environment=JCODE_OPENAI_COMPAT_DEFAULT_MODEL=vertex-gemini-3.8-flash
Environment=JCODE_OPENAI_COMPAT_LOCAL_ENABLED=1
ExecStart=/var/lib/switchboard/.local/bin/jcode serve
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
JUNIT

systemctl daemon-reload
systemctl enable vertexproxy jcode switchboard >/dev/null 2>&1
systemctl restart vertexproxy
systemctl restart jcode
systemctl restart switchboard
systemctl enable caddy >/dev/null 2>&1
systemctl reload caddy 2>/dev/null || systemctl restart caddy
rm -rf "$STAGE"
echo "installed; service $(systemctl is-active switchboard)"
