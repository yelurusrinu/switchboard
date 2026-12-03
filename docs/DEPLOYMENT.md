# Running Work Manager on a server

The Manager was built for one person on one machine, and the desktop app
carries a server with it. Running it on EC2 (or any remote host) is supported,
but three assumptions change, and the third is the one that surprises people.

Everything below was verified against a real binary bound to `0.0.0.0` rather
than reasoned about.

## 1. Authentication is not optional off loopback

The desktop app skips the sign-in screen because a password there guards
nothing: anyone with that user account could read the database and jcode's own
credentials directly. That reasoning does not survive a network bind, so the
Manager refuses it:

```
$ equal-work-manager -addr 0.0.0.0:7891 -local-trust
ERROR fatal error="-local-trust needs a loopback address, but 0.0.0.0:7891 is
reachable from the network; remove the flag or bind 127.0.0.1"
```

It will not start. The decision is taken from the address actually bound, never
from the flag, so a launch script copied from a laptop cannot expose an
unauthenticated Manager. Confirmed: on `0.0.0.0` the bootstrap endpoint reports
`localTrust: false`, and both `/api/v1/sessions` and the `/ws` event socket
answer 401 without a token.

## 1a. Signing in

Sign-in is Google, directly, with the deployment's own OAuth client. There is no
local account and no password. Identity is a verified Google email; who may
enter is decided by an allowlist.

Settings come from the environment, never from flags: a flag value is visible to
every user on the box through `ps`, and two of these are secrets.

```bash
export SWITCHBOARD_GOOGLE_CLIENT_ID=...
export SWITCHBOARD_GOOGLE_CLIENT_SECRET=...
export SWITCHBOARD_PUBLIC_URL=https://34-1-2-3.sslip.io
export SWITCHBOARD_ALLOWED_EMAILS=you@example.com,friend@example.com
export SWITCHBOARD_ALLOWED_DOMAINS=example.com          # optional
export SWITCHBOARD_DATABASE_URL=postgres://user:pw@host:5432/switchboard?sslmode=require
```

`SWITCHBOARD_PUBLIC_URL` plus `/api/v1/auth/sso/callback` is the redirect URI.
It is exact-matched by Google, must be registered on the OAuth client, and is
deliberately not assembled from request headers, because those are set by
whoever is calling. It must be `https://` unless it is localhost: sign-in
returns a bearer token through it.

Who may sign in: an email in the `allowed_emails` table, or an email whose
domain is in `SWITCHBOARD_ALLOWED_DOMAINS`. `SWITCHBOARD_ALLOWED_EMAILS` seeds
the table at start. Only a verified email claim counts. Every attempt, allowed
or not, is written to `sign_in_events`, and each person to `accounts`.

`SWITCHBOARD_DATABASE_URL` points at Postgres, which holds only the allowlist
and the sign-in record; everything else stays in SQLite. If it is empty, the
allowlist comes from the environment alone and nothing is recorded. If it is
set but Postgres is down, sign-in fails closed with a clear message while the
rest of the app keeps working.

Google OAuth client: in the Google Cloud console, Google Auth Platform, create
a Web application client. Add the redirect URI above. With an External
audience in Testing, add each allowed person as a test user. The client secret
is not written down in this repository.

In Google mode the server refuses to start if `SWITCHBOARD_ALLOWED_EMAILS`,
`SWITCHBOARD_ALLOWED_DOMAINS` and `SWITCHBOARD_DATABASE_URL` are all empty (no
one could ever sign in), or if `SWITCHBOARD_PUBLIC_URL` is not `https://`. The
bootstrap response reports the provider in the `ssoProvider` field, which the
web reads to label the button "Sign in with Google". Behind a proxy, the
sign-in log takes the client address from `X-Real-IP` on loopback, so the proxy
must set it (Caddy: `header_up X-Real-IP {remote_host}`).

The GCP deployment in `deploy/gcp/` creates all of this and keeps the three
secrets in Secret Manager; see its README.

The earlier Cognito settings (`JCM_SSO_*`) still work when the Google variables
are unset.

### None of this is in the native app

The desktop bundle ships the same server binary, and a `.app` or `.dmg` is a
file anyone who receives it can unpack. Because the settings come from the
environment of whoever launches the server, and the app launches it with
`-addr` and nothing else, an unconfigured environment yields an unconfigured
provider: the app falls back to local trust on loopback, which is what it
wanted anyway.

There is nothing to strip from the bundle because nothing was ever put in it.
`backend/cmd/server/embedded_secrets_test.go` builds the binary and greps it
for pool identifiers to keep that true.

## 2. jcode has to be on the server, not on your laptop

The Manager is a management layer over a jcode process on the same host. It
talks to it through a unix socket under `~/.jcode`, which is a local path.
Pointing the Manager at a remote jcode is not a thing it can do.

So the EC2 instance needs jcode installed, authenticated, and running. The
sessions it manages are sessions on that instance, working in checkouts on that
instance.

A Manager without jcode starts and serves normally rather than failing, which
is deliberate: you can reach it, sign in, and read what is wrong. Verified by
running one with an empty PATH and a socket path pointing at nothing:

- the log says `jcode is not installed or not on PATH; install jcode, then use
  the Manager's onboarding screen to recheck`
- `/` serves the UI and `/api/v1/health` answers 200
- `/api/v1/jcode/status` reports `installed: false`,
  `connectionState: DISCONNECTED`
- `/api/v1/sessions` and creating a session both answer `503
  SERVER_NOT_FOUND`, "The jcode server is not currently reachable", marked
  retryable

So a first deploy where jcode is not set up yet looks like a Manager that
loads and explains itself, not a broken one.

`POST /api/v1/jcode/recheck`, which the onboarding screen's button calls, picks
jcode up once it is there. Verified by starting a Manager pointed at a socket
that did not exist, then creating it: the status went `DISCONNECTED` to
`CONNECTED` and `/api/v1/sessions` went 503 to 200 on a running process, with
no restart.

Claude Code and Codex are subprocess runtimes and need their own CLIs and
credentials on the instance too.

The setup screen can install all three for you, on the machine the Manager is
running on, which saves an SSH round trip on a server. The command is chosen
from a fixed table in `backend/internal/api/install.go` and never taken from
the request, it needs MANAGE_SERVER (admin), and the command it will run is
shown next to the button. Signing in still has to happen in a terminal: those
CLIs open a browser flow the Manager cannot drive.

## 3. The agent has the instance's permissions

This is the one worth pausing on. Work Manager runs agents that read and write
files and execute commands. On your laptop that is your own machine. On EC2 it
is a host with an instance profile, and an agent that can run shell commands
can use that profile: read S3, call other AWS APIs, reach anything in the
security group.

Give the instance the narrowest role that lets the work happen, and treat the
Manager's password as protecting that role rather than just a UI.

## 3a. Each account works in its own directory

Browsing, cloning and starting a session are all rooted at a per-account
workspace:

```
~/workspaces/<name>-<account id>/
```

Created the first time an account needs it, mode 0700. A request for anything
outside it is refused with the same message as a path that does not exist, so
the endpoint cannot be used to find out what is on the disk.

This was not always true, and the way it failed is worth recording. The root
used to be the service user's home directory, which on a shared box holds
everybody's checkouts, customer spreadsheets and `~/.ssh`. Worse, only browsing
was rooted at all: creating a session accepted any absolute path, so the picker
refused `/etc` while the API happily started an agent there. A boundary that
one endpoint enforces and another ignores is worse than none, because people
rely on it.

`JCM_WORKSPACE_ROOT` moves the parent directory, for example to
`/srv/work-manager/users`. `JCM_BROWSE_ROOT` is still read as the same thing,
so an older install that set it is not silently widened.

Two consequences on an existing server:

- **Sessions started before this still work.** They open, stream and accept
  messages. The restriction is on where new work can begin, not on reaching
  work already done.
- **Repositories outside a workspace cannot host new sessions.** Move them in
  rather than widening the root: `mv ~/Projects/repo ~/workspaces/<you>/`.

The Manager itself should not live in anyone's workspace. Install the binary
under `/opt/equal-work-manager` so that an agent is not running inside the tree
that contains the server that is serving it.

## 3b. Agents run in a sandbox

Rooting decides where a session may *start*. It says nothing about what the
agent does once running, because the agent is a process with the service user's
permissions. Both are needed and they are different problems.

Each runtime therefore runs inside a `bubblewrap` mount namespace: the
workspaces tree bound writable, the runtime's own files bound in, and the rest
of the home directory replaced by an empty tmpfs. An agent asked to read
`~/.ssh` gets "No such file or directory" rather than a denial, so there is
nothing to probe for.

Two pieces of host setup, both required, and the Manager says so at startup if
they are missing:

```bash
sudo apt-get install -y bubblewrap
sudo cp deploy/apparmor-bwrap /etc/apparmor.d/equal-work-manager-bwrap
sudo apparmor_parser -r /etc/apparmor.d/equal-work-manager-bwrap
```

The AppArmor profile is not optional on Ubuntu 24.04, and its absence is
confusing rather than obvious: `bwrap` works from an interactive shell and
fails only under systemd, with `setting up uid map: Permission denied`. The
profile grants the namespace to that one binary. Do not set
`kernel.apparmor_restrict_unprivileged_userns=0` instead — it weakens every
process on the machine to fix one service.

Without both, the Manager still starts and logs:

```
WARN agents are NOT sandboxed: they can read this user's whole home directory
```

That is deliberate. Refusing to start would be worse, and a boundary that
quietly turns itself off is the failure this exists to prevent.

`JCM_SANDBOX=off` disables it. Reasonable on a laptop, where the Manager and
the person are the same user and the isolation only hides a sibling checkout.
It is off automatically under `-local-trust`, for the same reason.

**What it does not do.** The provider credentials in `~/.jcode` stay reachable:
the runtime authenticates with them and cannot work without them. Those tokens
already belong to the account the Manager runs as. The SSH keys, the customer
files, other accounts' workspaces, the Manager's own database and the server
binary are all out of reach. Networking is shared, so egress is not restricted.
ADR 012 has the detail and the evidence.

## 3c. Terminals are confined to the user's workspace

The Terminal runtime is an interactive shell. It uses the same bubblewrap
setup as above, and is stricter: only the caller's own workspace is bound in
(no other accounts', no `~/.jcode` credentials), `/home` and `/root` are
empty, and the environment is rebuilt. If the sandbox probe fails, Terminal is
shown disabled with the reason and cannot be opened. It never falls back to an
unconfined shell on a shared server.

Check it after deploying: open a Terminal and run `ls ~/..` and
`cat ~/.ssh/id_rsa`. Both must say "No such file or directory".
`GET /api/v1/terminal/status` reports `confinement.mechanism: "bubblewrap"`.

`JCM_TERMINAL=off` removes the option entirely. See ADR 013.

## Running it

Build for the instance's architecture. The web assets are embedded in the
binary, so this one file is the whole server:

```bash
scripts/build-server.sh arm64    # Graviton
scripts/build-server.sh amd64    # Intel/AMD
scripts/build-server.sh          # both
```

It builds the web assets first, so a stale bundle cannot end up inside a server
binary, and prints what `file` says about the result, because a wrong
architecture is otherwise only discovered on the instance as a message about
the file format that reads like a corrupt upload. The binaries are static
(`CGO_ENABLED=0`, and the SQLite driver is pure Go), so building on a Mac and
running on Amazon Linux needs no matching libc.

Output lands in `dist/server/`, which is git-ignored.

### Or build on the instance

If you would rather build where it runs, use the script rather than the obvious
commands, because two things here make them wrong.

```bash
scripts/build-on-server.sh
```

**`cd backend && go build` fails** with `no Go files in .../backend`. The module
root holds no package of its own; the server is `./cmd/server`. So the working
command is `go build -C backend ./cmd/server`.

**Building only the Go binary gives you a 404 for the UI.** The web assets are
embedded from `backend/internal/web/dist`, and only a `.gitkeep` placeholder is
committed there, so a fresh clone has nothing to embed. The build still
succeeds, the API answers normally, and `/` returns `404 page not found` -- a
combination that is hard to read backwards. Confirmed against a fresh clone.

Building the web assets there means the instance also needs Node, pnpm, and the
UI library checked out beside this repository. On a small instance that is
usually more setup than it is worth, which is why `build-server.sh` and one
`scp` is the recommended path. The script says so if pnpm is missing rather than
producing the 404 binary.

Then on the instance:

```bash
./equal-work-manager -addr 127.0.0.1:7777 -db ~/.local/share/jcode-manager/manager.db
```

The binary is `equal-work-manager`, and the data directory is still
`jcode-manager`. That mismatch is deliberate, not a leftover: the directory
holds every group, display name, tag and access token a user has built up, so
renaming it would orphan all of it and present an existing user with an empty
Manager. See `defaultDBPath` in `backend/cmd/server/main.go`.

Bind loopback and put a reverse proxy in front, rather than binding `0.0.0.0`
directly. That is what gives you TLS, and without TLS the bearer token crosses
the network in clear text on every request.

### "This site can't be reached"

Three things have to be true, and they fail in this order. Check the log first:
it states the address that was actually bound.

```
level=INFO msg="jcode manager listening" addr=127.0.0.1:7777
```

**1. The bind.** `addr=127.0.0.1:7777` means loopback only, and nothing outside
the instance can reach it however the security group is configured.
`scripts/serve.sh` binds loopback by default, which is right for a laptop and
wrong for a server, so pass the address:

```bash
JCM_ADDR=0.0.0.0:7777 scripts/serve.sh restart
```

The log should then read `addr=[::]:7777` or `addr=0.0.0.0:7777`. Prove it from
the instance before blaming the network, using the instance's own private IP
rather than loopback:

```bash
curl -sS -o /dev/null -w '%{http_code}\n' "http://$(hostname -I | awk '{print $1}'):7777/api/v1/health"
```

200 means the server is fine and anything still failing is AWS.

**2. The security group.** Inbound TCP 7777 has to be allowed from your address.
The default group allows only SSH.

```bash
aws ec2 describe-instances --instance-ids i-xxxx \
  --query 'Reservations[].Instances[].SecurityGroups' --output table

aws ec2 authorize-security-group-ingress --group-id sg-xxxx \
  --protocol tcp --port 7777 --cidr "$(curl -s https://checkip.amazonaws.com)/32"
```

Scope it to your own address rather than `0.0.0.0/0`. This is an agent that
runs commands with the instance's IAM role, so the security group is doing real
work; see the permissions note above.

A blocked security group and a loopback bind look identical in a browser: both
hang and then say the site cannot be reached. The `curl` from step 1 is what
separates them.

**Related: a 403 on `/assets/index-*.js`.** The page loads and then its own
script is refused with "This origin is not allowed". The Manager builds its
origin allowlist from the addresses the machine can see, and on EC2 that is the
private IP: the public one is NAT'd in and appears on no interface. A request
whose `Origin` matches the `Host` it was sent to is now accepted, which covers
any address the instance is reached by, so this should not recur. The startup
log lists the allowlist if it does.

**3. Network ACLs and the subnet.** Rarely the cause, but if the instance is in
a private subnet with no public route, the public IP will not answer regardless.
`aws ec2 describe-route-tables` and checking for an internet gateway settles it.

Binding `0.0.0.0` also means the bearer token is crossing the network in clear
text, so it is worth doing only to get going. A reverse proxy with TLS is the
arrangement to end up at.

### First administrator

There is no password to set up front. The first request claims the install:

```bash
curl -X POST http://127.0.0.1:7777/api/v1/bootstrap \
  -H 'Content-Type: application/json' -d '{"name":"your-name"}'
```

It answers with a token, once. Every later request carries
`Authorization: Bearer <token>`, and the browser stores it after you paste it
into the sign-in screen. A second call is refused: "The Manager is already set
up."

Verified end to end on a wildcard bind: unauthenticated `/sessions` gives 401,
the bootstrap call issues a token, and the same call with that token gives 200.

### As a service

```ini
# /etc/systemd/system/equal-work-manager.service
[Unit]
Description=Work Manager
After=network.target

[Service]
User=ubuntu
# Writable, and not left to default.
#
# systemd starts a unit in `/` unless told otherwise, which is read-only to
# the service user. Anything the Manager shells out to that writes a
# temporary file then fails in a way that names the tool rather than the
# directory: transcription broke here with "FFmpeg conversion failed" while
# ffmpeg itself was fine.
WorkingDirectory=/opt/equal-work-manager
ExecStart=/opt/equal-work-manager/equal-work-manager -addr 127.0.0.1:7777 -log-json
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

`-log-json` because journald and log shippers can read structured logs, where
the default human format has to be parsed back.

### Reverse proxy

The event stream is a WebSocket, so the proxy has to upgrade rather than buffer:

```nginx
server {
  listen 443 ssl;
  server_name manager.example.com;

  location / {
    proxy_pass http://127.0.0.1:7777;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;

    # A turn can run for minutes with nothing on the socket. The default 60s
    # read timeout closes the stream mid-turn, and the symptom is a transcript
    # that stops updating while the agent is still working.
    proxy_read_timeout 3600s;
  }
}
```

Then start the Manager with the browser origin it will be reached from, or the
WebSocket upgrade is refused as cross-origin. Verified both ways: without the
flag that origin's upgrade answers 403, with it 101, while a different origin
stays 403 either way.

```bash
./equal-work-manager -addr 127.0.0.1:7777 -origins https://manager.example.com
```

## Running it as a service, not as a process

This was learned the hard way. The Manager was started from a shell and died
with it: the log stops mid-request, with no crash, no OOM, and no reboot on a
box with 490 days of uptime. Nothing was wrong with the software. There was
simply nothing keeping it alive.

`deploy/equal-work-manager.service` is the unit. Install it, put the
environment where only root can read it, and enable it:

```bash
sudo cp deploy/equal-work-manager.service /etc/systemd/system/
sudo touch /etc/equal-work-manager.env
sudo chown root:root /etc/equal-work-manager.env
sudo chmod 600 /etc/equal-work-manager.env      # it holds a client secret
sudo systemctl daemon-reload
sudo systemctl enable --now equal-work-manager
```

Four details in that unit are load-bearing:

- **`EnvironmentFile`, not flags.** A flag is visible to every user on the box
  through `ps`, and one of these values is a client secret.
- **`Environment=PATH=/home/ubuntu/.local/bin:...`** because jcode lives in the
  user's own bin directory, which systemd does not inherit. Without it the
  Manager starts, serves the UI, and reports jcode as not installed.
- **`StartLimitIntervalSec` and `StartLimitBurst` go in `[Unit]`.** Written
  under `[Service]` they are silently ignored: systemd logs "Unknown key name
  ... ignoring" and starts anyway, so the restart limit is believed to exist
  and does not. Check with `systemd-analyze verify`.
- **The bind stays `127.0.0.1`.** nginx holds the certificate and is the only
  way in; a public bind here would serve the same API unencrypted beside it.

**`Environment=UID=` is not optional.** jcode names its socket directory from
`$UID`, falling back to `$USER`. systemd sets `USER` but not `UID`, so a bridge
started from the unit proxies to `/tmp/jcode-ubuntu/jcode.sock` while a jcode
server started from a login shell listens on `/tmp/jcode-1000/jcode.sock`. Two
directories, nothing joining them, and every request fails with `handshake:
EOF` — which reaches the user as "jcode could not complete the request".

Nothing looks broken while this is happening. The bridge is running, its socket
file exists, `jcode auth status` is healthy, and restarting the Manager appears
to help for a while. Check the two paths agree:

```bash
sudo journalctl -u equal-work-manager | grep "started jcode api-bridge" | tail -1
sudo grep "Server listening" ~/.jcode/logs/jcode-$(date +%F).log | tail -1
```

Give it about 35 seconds before checking health. On a machine where the jcode
bridge is slow to accept connections the Manager waits 30s, logs that it is
serving anyway, and then listens. A health check at 5 seconds reports a dead
server that is merely still starting.

Verify it actually survives, rather than assuming:

```bash
sudo kill -9 $(systemctl show -p MainPID --value equal-work-manager)
sleep 40 && systemctl is-active equal-work-manager   # active, with a new PID
```

### Building on the server

Two things bite here.

The distro Go is too old: `go.mod` needs 1.26.3, and Ubuntu 24.04 ships 1.22.
Install the current toolchain under `/usr/local/go` rather than replacing the
system one.

And **`pnpm` is not on a non-interactive PATH** when Node came from nvm. This
matters more than it sounds: a `bash -lc` wrapper that cannot find pnpm fails
*inside* the quoted command, `set -e` outside never sees it, and the build
reports success having skipped the web assets entirely. That is exactly the
trap described above, where the server runs and 404s its own UI. Use explicit
paths:

```bash
NODE_BIN=/home/ubuntu/.nvm/versions/node/v20.20.2/bin
cd web  && sudo -u ubuntu env PATH=$NODE_BIN:/usr/bin:/bin pnpm install --frozen-lockfile
cd web  && sudo -u ubuntu env PATH=$NODE_BIN:/usr/bin:/bin pnpm build
cd backend && sudo -u ubuntu env PATH=/usr/local/go/bin:/usr/bin:/bin HOME=/home/ubuntu \
  go build -o ../equal-work-manager ./cmd/server
```

Then check what you built, because "it compiled" is not the claim being made:

```bash
stat -c '%y' backend/internal/web/dist/index.html    # today, not last week
curl -s localhost:7777/api/v1/bootstrap              # sso field present?
```

An old binary answers `signupOpen`; the current one answers `sso`. That single
field is how I caught a server still running the previous day's build after a
successful-looking deploy.

## Putting it on a domain

DNS is the easy half and the half that does least. An A record pointing at the
instance gets you `http://manager.example.com:7777`, still on the port and
still without TLS, which means the bearer token crosses the network in clear
text on every request.

```bash
aws route53 change-resource-record-sets --hosted-zone-id ZONEID --change-batch '{
  "Changes": [{
    "Action": "UPSERT",
    "ResourceRecordSet": {
      "Name": "manager.example.com", "Type": "A", "TTL": 300,
      "ResourceRecords": [{ "Value": "203.0.113.10" }]
    }
  }]
}'
```

The useful half is a reverse proxy, which is what removes the port and adds
the certificate. On the instance:

```bash
sudo apt install -y nginx certbot python3-certbot-nginx
sudo certbot --nginx -d manager.example.com
```

certbot writes the TLS config into the server block; the proxy settings from
the nginx section above still have to be in it, particularly the WebSocket
upgrade and the long `proxy_read_timeout`, or the transcript stops updating
mid-turn.

Then move the Manager back behind loopback and tell it the browser origin:

```bash
JCM_ADDR=127.0.0.1:7777 scripts/serve.sh restart
./equal-work-manager -addr 127.0.0.1:7777 -origins https://manager.example.com
```

The certificate is what makes the sign-in worth doing. The bearer token comes
back through `JCM_SSO_REDIRECT_URL`, so on plain HTTP the whole OAuth round
trip would end with a credential sent in clear text; that is why the Manager
refuses a non-HTTPS callback anywhere but localhost. Behind the proxy the
callback is `https://manager.example.com/...` while the server itself binds
loopback, which is the arrangement those two checks are written for.

Both matter. Binding loopback means the only way in is through the proxy that
holds the certificate, and without `-origins` the WebSocket upgrade from the
proxied origin is refused as cross-origin.

Close the instance port afterwards, or the plain-HTTP route stays open beside
the encrypted one:

```bash
aws ec2 revoke-security-group-ingress --group-id sg-xxxx \
  --protocol tcp --port 7777 --cidr 0.0.0.0/0
```

## Dictation on a server

The composer shows a microphone only when a speech server answers on the
Manager's own host. That check is a TCP dial, so with nothing listening the
button is simply absent, and the absence reads as a missing feature rather
than as missing setup. It came up twice, once per environment, before anyone
went looking for a cause.

Two decisions belong to whoever runs the instance, and only the second is
technical. Audio recorded in a browser is uploaded to the Manager and
transcribed there, so on a remote deployment voice leaves the user's machine.
On a laptop the microphone and the model are the same computer and that
question does not arise.

`manager.dev.equal.in` runs `whisper.cpp` with the `base` model, which is
142 MB and transcribes a short utterance in about 3.5 seconds on 2 vCPUs.
Small enough to be unremarkable; large enough to be accurate on ordinary
speech.

```bash
sudo apt-get install -y cmake ffmpeg
sudo mkdir -p /opt/whisper && sudo chown "$USER" /opt/whisper
cd /opt/whisper && git clone --depth 1 https://github.com/ggml-org/whisper.cpp.git
cd whisper.cpp && cmake -B build -DCMAKE_BUILD_TYPE=Release -DWHISPER_BUILD_SERVER=ON
cmake --build build -j2 --target whisper-server
curl -fsSL -o /opt/whisper/models/ggml-base.bin \
  https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin
```

`ffmpeg` is required, not optional: `--convert` shells out to it for the
WebM/Opus a browser records, and without it the service exits at startup
saying so.

Three things about the unit are load-bearing, and two of them cost an hour
between them:

- **`WorkingDirectory` must be writable.** The server converts an upload by
  writing a scratch `.wav` to its *current directory*. systemd starts units
  in `/`, which the service user cannot write to, so every request failed
  with `FFmpeg conversion failed` while ffmpeg itself was perfectly healthy.
- **`--host 127.0.0.1`, never `0.0.0.0`.** This endpoint accepts audio and
  has no authentication of its own. The bind address is the only thing
  keeping it private.
- **The path does not match.** The Manager posts to
  `/v1/audio/transcriptions`, the OpenAI shape that VoiceMode serves;
  `whisper.cpp` calls the same operation `/inference`. A loopback nginx
  server block on `127.0.0.1:2023` maps one to the other, so neither side is
  patched and the Manager keeps pointing at a standard endpoint it could also
  reach on a laptop. `deploy/nginx-whisper-shim.conf` is that block.

Then tell the Manager where to look, in the environment file rather than a
flag, and restart it:

```bash
echo 'JCODE_MANAGER_SPEECH_URL=http://127.0.0.1:2023' | sudo tee -a /etc/equal-work-manager.env
sudo systemctl restart equal-work-manager
```

Verify with audio rather than with a health check, because a server that
accepts connections and cannot transcribe looks identical from the outside:

```bash
espeak-ng -w /tmp/probe.wav "testing one two three"
ffmpeg -y -i /tmp/probe.wav -c:a libopus /tmp/probe.webm   # what a browser sends
curl -s http://127.0.0.1:2023/v1/audio/transcriptions -F file=@/tmp/probe.webm
# {"text":" Testing 123.\n"}
```

## The team Inbox (shared connectors)

The hosted Manager has an Inbox too, for **team** sources only: today
Freshdesk. One connection (a helpdesk and an agent's API key) serves everyone
signed in; they all see the open tickets where the customer is waiting, and
reply or add private notes. Personal sources (Gmail, Slack, Outlook, Teams,
GitHub) are refused here and stay in the desktop app, where the accounts are
yours.

It is off until the server has a content key. Keys and ticket text are kept
sealed (AES-256-GCM) in the database with it; without one nothing is written
and the Inbox stays off rather than keeping a key in plain text.

```bash
openssl rand -base64 32          # once; keep it with the other secrets
sudo sh -c 'echo JCM_CONTENT_KEY=<that value> >> /etc/equal-work-manager.env'
sudo systemctl restart equal-work-manager
sudo journalctl -u equal-work-manager | grep "shared inbox on"
```

Losing the key loses the sealed values (the connector key and ticket text);
reconnecting Freshdesk and the next sync bring them back.

Then an administrator (Manage settings) connects it: Preferences → Connectors
→ Freshdesk, the helpdesk address and an API key (Freshdesk → Profile
settings → View API key). Use an agent account meant for this, since replies
are sent as that agent. Other roles read and answer but cannot connect,
change or disconnect it. Folders are Unassigned and Assigned (with the
agent's name); "done" resolves the ticket in Freshdesk when Privacy → Resolve
when done is on.

## Phone relay (phones over the internet)

A phone reaches a Mac on the same Wi-Fi directly. Away from it, the phone goes
through a hosted server that acts as a relay: the Mac dials out to the server
(a WebSocket carrying a multiplexed session), and a phone request to
`https://<server>/r/<id>/...` is forwarded down that tunnel to the Mac's own
paired-device gate. The server keeps nothing. Pairing and the token check still
happen on the Mac, so a phone needs the token it got when it paired.

Turn it on for a server with an access key in its environment (never a flag):

```sh
sudo sh -c 'echo JCM_RELAY_KEY=$(openssl rand -hex 24) >> /etc/equal-work-manager.env'
sudo systemctl restart equal-work-manager
```

The proxy in front must pass WebSocket upgrades (see Reverse proxy) and allow
long-lived connections. Then, on a Mac: Preferences, Phone, From anywhere, enter
the server's https address and the key. The status turns to Connected, and the
pairing QR leads with the internet address.

What to know:

- The relay terminates TLS, so whoever runs it can see phone traffic as it
  passes. It is not end-to-end encrypted. Use a server you trust.
- A Mac's address is a hash of a secret kept in its keychain, so nobody else can
  take that address. The access key is shared by everyone you give it to: anyone
  holding it can park a Mac on the relay (up to 500), but cannot read another
  Mac's traffic.
- Unpairing a phone, or switching phone access off on the Mac, stops it at once.
- A phone app built before this feature can still pair by typing the relay
  address and code, but only a newer app scans a relay QR.

## What does not come with it

The desktop app's native pieces stay on the desktop: notifications, the
directory picker, dictation. The web UI in a browser is the whole interface on a
server, and the New Session flow takes a typed path.

Signing and notarisation (ADR 008) are about the downloadable macOS app and do
not apply here.
