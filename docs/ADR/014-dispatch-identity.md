# ADR 014: Dispatch identity and control plane

Status: accepted, step 3 (app sign-in) wired; federation and control plane not yet
Date: 2026-10-02

## What was decided by the owner

- AWS account: the default CLI profile (030027763335), region **ap-south-1**.
- A **new** Cognito user pool per environment, not a reused one.
- Product rules from `docs/PRODUCT.md`: no personal data on our servers beyond
  members' work email and name; B2B2C first, B2C (a workspace of one) kept
  possible; the owner controls who can sign in and what they can do.

## What exists now (created 2026-10-02)

| Thing | Value | Notes |
|---|---|---|
| User pool | `dispatch-stage` · `ap-south-1_eX4iObqrZ` | email as username, verified email; **admin-create-only** (no self sign-up); deletion protection on; tags Product=Dispatch, Env=stage |
| Custom attributes | `custom:workspace_id`, `custom:role` | the member's workspace and role, read from the ID token |
| Hosted domain | `dispatch-stage-equal.auth.ap-south-1.amazoncognito.com` | Cognito's hosted UI, for now |
| App client | `dispatch-desktop` · `7d8kkifomte15v699g9pvm6pr0` | public client (no secret: it ships in the app), code flow + PKCE, scopes openid email profile; callbacks `http://127.0.0.1:7788/auth/callback` and `dispatch://auth/callback`; access/ID tokens 60 min, refresh 30 days |

No identity providers yet (email and password users only). It costs nothing
until people sign in (Cognito bills monthly active users).

## The shape

```
 Dispatch app (each person's Mac)            Control plane (AWS ap-south-1)
 ┌──────────────────────────────┐   HTTPS   ┌─────────────────────────────┐
 │ local server + web UI         │ ───────▶ │ API (Lambda + API Gateway)  │
 │ mail, chats, agents, memory:  │          │ DynamoDB: workspaces,       │
 │   all stay here               │ ◀─────── │   members, devices, policy, │
 │ device token, policy cache    │  policy  │   audit (metadata only)     │
 └──────────────────────────────┘          └──────────────┬──────────────┘
          ▲  sign in (PKCE)                               │ verifies JWT
          └──────────── Cognito user pool ◀───────────────┘
                        (Google / Microsoft federated)
```

1. **Sign-in.** The app opens Cognito's hosted UI with PKCE (no secret on the
   laptop). The person picks "Continue with Google" or "Continue with
   Microsoft" (federated identity providers on the pool, one per customer
   tenant where needed). Cognito returns an ID token carrying
   `custom:workspace_id` and `custom:role`. The local server already verifies
   OIDC tokens (`internal/oidc`, `cmd/server/sso.go`); it gains Cognito as an
   issuer.
2. **Who may sign in.** Admin-create-only: a person exists in the pool only
   when an admin of a workspace invites them (or a workspace's allowed email
   domain auto-provisions them through a pre-sign-up trigger, a later step).
   Removing a member disables the Cognito user; the app's next check-in
   (minutes) signs them out.
3. **Device check-in.** Every few minutes the app calls `POST /v1/checkin`
   with its device id and app version; the answer is the member's status, the
   signed policy and the licence. Offline grace (policy, default 72 h), then
   the app pauses.
4. **Policy.** A JSON document per workspace, signed with a KMS key (Ed25519
   or ECDSA P-256), so a device cannot loosen its own. The app applies it
   locally: connector kinds allowed, may send or read-only, agent runtimes
   and folders, spend cap, approvals.
5. **Audit.** The app sends a fixed schema of action metadata (who, which
   action kind, which connector kind, counts, our own object ids). No field
   can hold free text, so content cannot leak by accident.

## Why these choices

- **Cognito**, not our own auth: managed MFA, federation with Google and
  Microsoft, and the company already runs Cognito pools in this account.
- **New pool per environment** (owner's decision): stage users never mix
  with production, and each can be torn down on its own.
- **Admin-create-only first**: the owner wanted control over who gets in. A
  domain rule ("anyone @moneyone.in") comes later as a deliberate opt-in per
  workspace.
- **Public client + PKCE**: a desktop app cannot keep a secret; PKCE is the
  standard answer, and it ends client secrets on laptops for our own sign-in
  (the Microsoft/Google connector apps follow the same path later).
- **Lambda + DynamoDB**: the control plane holds little and is read on
  check-in; serverless keeps it near zero cost until there are customers.

## Next steps (each needs a yes)

1. Add Google and Microsoft as identity providers on the pool (needs an OAuth
   client in each; Microsoft per customer tenant or a multi-tenant app).
2. A minimal control-plane API: `checkin`, `invite`, `remove`, `policy` (CDK
   stack in `deploy/control-plane`, same account and region).
3. The app: "Sign in to Dispatch" in Preferences → Account, device token in
   the keychain, check-in loop, policy cache. Off unless signed in, so
   today's single-user use keeps working unchanged.
4. Production: a second pool `dispatch-prod` the same way, when the first
   design partner is ready.

## Wired so far (2026-10-02)

- `backend/internal/dispatch`: hosted page + PKCE as a public client (no
  secret), ID token verified with `internal/oidc` (issuer, audience, nonce,
  expiry), `custom:workspace_id` and `custom:role` read from it. Refresh
  token and identity in the keychain (`dispatch:refresh`,
  `dispatch:identity`). Every 10 minutes the refresh token is used; Cognito's
  `invalid_grant` (user disabled or removed, token revoked) signs this Mac
  out. Offline keeps the sign-in.
- Routes: `GET /api/v1/dispatch`, `POST .../signin`, `.../check`,
  `.../signout` (revokes), and `GET /auth/callback` (the registered
  callback).
- Config: `~/.config/work-manager/dispatch.json` (issuer, domain, clientId,
  redirectUrl, label) or `DISPATCH_*` env. Nothing compiled in; no config
  means the feature is hidden.
- UI: Preferences → Account → "Dispatch workspace" (sign in, who, role,
  last check, sign out).
- Checked against the real stage pool with a throwaway member (since
  deleted): sign-in, restart keeps it, `admin-disable-user` → signed out at
  the next check.

Still open: the app works the same signed in or not (no policy is applied
yet); Google/Microsoft federation (step 1); control-plane API (step 2).

## Undo

The pool has deletion protection. To remove it: turn protection off, delete
the domain, then the pool:

```
aws cognito-idp update-user-pool --user-pool-id ap-south-1_eX4iObqrZ --deletion-protection INACTIVE --region ap-south-1
aws cognito-idp delete-user-pool-domain --domain dispatch-stage-equal --user-pool-id ap-south-1_eX4iObqrZ --region ap-south-1
aws cognito-idp delete-user-pool --user-pool-id ap-south-1_eX4iObqrZ --region ap-south-1
```
