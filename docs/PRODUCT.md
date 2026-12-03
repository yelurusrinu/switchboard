# Dispatch: product

Dispatch (today's Work Manager) is a control plane for AI agents at work.
Each person gets a desktop app: one inbox for what needs them (Gmail, Outlook,
Slack, Teams), agents that do the work, and a pet that learns their habits.
Their company gets the controls: who may use it, what agents may do, and proof
of what happened.

## Decisions

| # | Decision | Why |
|---|---|---|
| P1 | The name is **Dispatch** | Hands work to the right agent, fast |
| P2 | **No personal data on our servers.** Mail, chats, message text, summaries, drafts, triage reads, memories, activity and tokens stay on the person's machine | Privacy is part of the product; nothing to leak, and less to certify |
| P3 | **B2B2C first**: a company (the tenant) buys, its people use it | Companies pay and bring many users; one person at a time is slow to grow |
| P4 | **B2C stays possible**: a person without a company is a workspace of one | The same model serves both; nothing to rebuild later |

## Who is who

- **Workspace** (the tenant). A company (`kind: org`), or one person
  (`kind: personal`, B2C later). Everything below belongs to a workspace.
- **Member**: a person in a workspace, with a **role**. One person can be in
  several workspaces (their company, a client that invited them, their own).
- **Device**: one installed Dispatch app, signed in as one member.

A personal workspace is an org of one whose owner is its only member: the
same policy, billing and device code paths, so B2C is a switch, not a second
product.

## What the server keeps (and what it never does)

The control plane (our server, AWS) holds only what it needs to decide who may
do what, and to bill:

| Kept on the server | Never on the server |
|---|---|
| Workspace: name, plan, email domains, policy | Mail, chats, message bodies, subjects, senders |
| Members: work email, name, role, status | Summaries, drafts, triage reads, memories |
| Devices: id, app version, last seen | OAuth tokens for Gmail, Microsoft, Slack |
| Policy versions | Session transcripts, files, prompts |
| Audit events as **action metadata only** (who, what kind, when, which connector kind, count), never content | The activity log's content (it stays local) |
| Billing: seats, plan, invoices (via Stripe) | Anything a model read or wrote |

Members' work emails and names are the one kind of personal data kept, because
sign-in and invites need them. It is the minimum, documented, and deletable on
request.

**The line in code:** the device reports events as a fixed schema (enum
fields, counts, ids of our own objects), never free text. A field that could
carry content does not exist in the schema, so it cannot be sent by accident.

## Sign-in and devices

- Sign in with the company's Google or Microsoft account through **Cognito**
  (the server already speaks OIDC, `cmd/server/sso.go`). Allowed email domains
  and invites decide who gets in.
- The app keeps a short-lived device token and checks in: licence, policy,
  still a member. Removed from the workspace means signed out everywhere on the
  next check-in (minutes), and the local data can be wiped by policy.
- Offline grace: a device keeps working for a set time without reaching the
  server (policy, default 72 hours), then pauses.

## Roles

| Role | Can do |
|---|---|
| Owner | Billing, security settings, delete the workspace |
| Admin | Invite and remove people, set policy, see the audit |
| Lead | See their team's agents and queue, approve held actions |
| Member | Their own inbox and agents, inside policy |
| Viewer | Dashboards and audit, read only |

## Policy (set by admins, enforced on the device)

Policy is a signed JSON document the device downloads and obeys. The device
is where the data is, so it is where the rules are applied; the server signs
policy so a device cannot loosen its own.

- **Connectors**: which kinds are allowed; read-only or may send; external
  recipients allowed or not.
- **Agents**: which runtimes; allowed folders; concurrent limit; a daily spend
  cap; may push code, may run shell.
- **Automation**: standing rules may act without a click or not; actions that
  always need a person.
- **Approvals**: actions held for a lead (for example, an agent's reply to a
  client domain).
- **Data**: local retention; redact before sending to a model; export allowed.

## Proof

- **Audit**: who did what, which agent acted, who approved, as metadata. The
  content stays on the device and can be shown there, to someone with access.
- **Outcomes** from real counts only (never invented): items handled, handed
  to agents, done by rule, time to first action. Computed on the device;
  aggregates may be sent.

## Plans

| Plan | For | Adds |
|---|---|---|
| Personal (free) | One person | Today's app, local only |
| Team | A team in a company | Workspace, invites, shared rules and skills, lead view |
| Business | A company | SSO and domains, roles, policy, approvals, audit export |
| Enterprise | Regulated companies | SCIM, self-hosted control plane, data residency, custom retention |

Per seat. Customers bring their own AI accounts, so model costs are theirs.
Prices come from design partners, not from guesses.

## First customers

Ops-heavy teams (support, implementation, customer success) at fintech and
BFSI service companies: much client mail, agents that can do real work,
compliance pressure. Equal, MoneyOne and OneMoney are the pilot.

## Build order

1. **Dogfood** in the company; measure the outcome numbers for real.
2. **Identity**: control plane service, workspaces, Cognito sign-in, invites,
   roles, device check-in and removal. (This also ends secrets on laptops:
   connector apps without secrets for Microsoft and Google; a server-side
   token exchange for Slack that sees codes and tokens only in passing and
   stores none.)
3. **Policy and audit**: signed policy enforced on the device; metadata audit.
4. **Team**: shared inboxes (support@) with assignment, lead view, shared
   rules and skills.
5. **Billing**: Stripe, plans, trial, self-serve sign-up (also the B2C door).
6. **Enterprise**: SCIM, self-hosting, data residency, SOC 2.

## Open questions

1. Shared inboxes without content on the server: each member's device syncs
   the mailbox itself (with delegated access) and only assignment metadata
   ("Priya has it") goes through the server. Proposed: yes.
2. ~~Where the control plane runs~~ **Decided (2026-10-02):** AWS ap-south-1 in
   the default account, a new Cognito pool per environment. Stage pool
   created; design in [ADR 014](ADR/014-dispatch-identity.md).
3. The desktop app's name on disk moves from "Work Manager" to "Dispatch" with
   the first release to others (the self-updater replaces the bundle, so the
   rename needs a one-time migration of the app path and keychain service).
