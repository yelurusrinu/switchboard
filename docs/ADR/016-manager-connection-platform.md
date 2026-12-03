# ADR 016: The Manager connection as a platform

Status: proposed (design only; nothing here is built yet except what is marked "exists")
Date: 2026-11-05
Asked: "the manager connection is used only for the remote phone. Make it a feature we can use for sharing links, sharing sessions or any other server based feature. Think like a solutions architect."

## 1. What exists today (read from the code, not assumed)

```
 phone ──https──▶  hosted Dispatch  /r/<id>/…  ──yamux stream──▶  the Mac  (DeviceHandler: paired-token gate)
                   hosted Dispatch  /relay/connect  ◀──wss────── the Mac dials out, holds the tunnel open
```

- `internal/relay` has two halves. **Hub** (hosted): `/relay/connect` accepts a Mac, `/r/<id>/...` forwards a request to it.
  **Client** (Mac): dials out over a WebSocket, runs a multiplexed session (yamux), and answers each stream with an `http.Handler`.
- The Mac's address is `ID(secret) = sha256(secret)[:16]` (32 hex). Only the holder of the secret can occupy it.
  The secret and the enrolment key (`JCM_RELAY_KEY`) live in the Mac's keychain, never in the database or a log.
- The hosted side **keeps nothing**: no messages, no tokens, no accounts. It terminates TLS, so it can see traffic as it passes
  (not end-to-end encrypted). A second Mac on the same address displaces the first (why `JCM_NO_RELAY` exists for test copies).
- The handler on the Mac is `DeviceHandler`: pairing, the web app, and the API for a paired device's bearer token, with a
  refusal list for what a phone may never do (`devicePathRefused`: terminal, runtimes, providers, connecting accounts, ...).
- Identity on the hosted side is still only "has the enrolment key". ADR 014 plans Cognito sign-in, device check-in and a signed
  policy, but the relay does not use them yet.

So today the connection is **one route, one audience, one credential**: phones with a token, reaching the Mac's whole API
minus a deny list. That is the right shape for a phone and the wrong shape for sharing, which needs different audiences.

## 2. What we want it to become

A **Connection** is the standing, outbound-only link between one Mac and the hosted server, plus a small set of **channels** that
ride on it. A channel is a named kind of traffic with its own audience, its own credential, its own allow-list and its own
limits. Phone is the first channel. Everything else is another channel, not another tunnel.

| Channel | Who calls it | Credential | What it may reach on the Mac | Live data? |
|---|---|---|---|---|
| `phone` (exists) | your own paired phone | device token | the app API minus the deny list | yes |
| `share` | anyone with a link | a link token (per item) | exactly one item, read only | yes, while the Mac is online |
| `invite` | a named person | their sign-in + a grant | the items shared with them | yes |
| `publish` | anyone | none (a snapshot) | nothing: served from the host | no (a frozen copy) |
| `inbound` | other servers (webhooks) | a signed secret per source | a fixed handler that queues work | n/a |
| `presence` | your other devices | device token | tiny: who is online, what is running | yes |

The important part is that **`phone` stays as it is** (same address, same gate, same QR) and the new channels are added beside
it, so nothing that works today is touched.

## 3. Two ways to serve a shared thing, and why we need both

1. **Live through the tunnel** (`share`, `invite`): the hosted server forwards to the Mac, which answers from its own data.
   The Mac is the source of truth; nothing is copied; revoking is deleting a token on the Mac. Downside: it only works while
   the Mac is awake and connected, and the hosted server sees the bytes in transit.
2. **Published snapshot** (`publish`): the Mac pushes a rendered copy (a doc, a session transcript, a view) to the hosted
   server, which stores it and serves it with no Mac online. Upside: always on, works for people with no Dispatch, fast.
   Downside: the host now holds a copy, so it is opt-in per item, labelled, expiring, revocable, and never carries live data.

Every share offers the choice in plain words: **"Live (only while your Mac is on)"** or **"Snapshot (a copy on our server, ends on
<date>)"**. The default is live. This mirrors the one hard limit Claude's live artifacts have: a link with live data needs an
authenticated viewer, and a public link must be a snapshot.

## 4. The architecture

### 4.1 One tunnel, many channels

```
 Mac ─────── wss /relay/connect ───────▶ hosted
        yamux session (one), streams tagged by channel in the first bytes of each
 hosted routes by URL prefix:
   /r/<id>/…        phone     → Mac handler "phone"   (unchanged)
   /s/<token>        share     → Mac handler "share"
   /p/<token>        publish   → served from the host's store (no Mac)
   /i/…              invite    → host checks the signed-in user, then → Mac handler "invite"
   /hook/<source>/<id>  inbound → host verifies the signature, queues, delivers to the Mac when it is online
```

The Mac registers **one handler per channel**; the hosted side never sends a request to a handler that was not registered, and
each handler enforces its own allow-list. A share handler can answer exactly three things (read the item, read its versions,
list its comments) and nothing else, so a leaked share link can never reach the app API.

### 4.2 Identity: three kinds, kept separate

- **Mac identity** (exists): the secret → ID. Proves "this is the Mac that owns this address".
- **Person identity** (ADR 014, to be wired): Cognito sign-in with Google or Microsoft, so a link can be "only for
  priya@acme.com". The host verifies the token and passes a **verified email** to the Mac in a header the Mac trusts only
  from the tunnel (a per-connection secret, so a browser cannot forge it).
- **Link identity**: a random, unguessable token, one per share, scoped to one item and one audience, with an expiry. Stored
  on the Mac (hash only) and, for snapshots, on the host. Revoking deletes it.

Rule: **a channel never accepts a credential meant for another.** A device token is refused on `/s/`, a link token on `/r/`.

### 4.3 What the host stores (and the rule that keeps it honest)

Live channels store **nothing**. The host adds a small registry only for what it must hold to function:

- `connections`: Mac id, last seen, which channels it has registered (no content).
- `snapshots`: id, owner Mac id, content (sealed), content type, created, expires, view count, revoked.
- `inbound_queue`: id, target Mac id, source, signed payload, received, delivered, expires (short, then dropped).
- `audit`: who opened what, when, by which link (metadata only, never content).

The rule: **content is stored only for a snapshot the owner chose to publish, or a webhook waiting for its Mac, both with an
expiry.** Everything else is in transit.

### 4.4 Safety properties (each is a test, not a hope)

1. **Isolation by channel.** Each channel's allow-list is a closed list of routes. A new route is not reachable by default.
2. **Least privilege per link.** A share token is tied to one item id. It cannot be used to list other items or to write.
3. **Revocation is immediate** for live shares (the Mac deletes the token; the next request fails) and best-effort-fast for
   snapshots (the host deletes the row).
4. **Expiry by default.** Links expire (default 7 days, up to 90). Snapshots expire. Webhooks in the queue expire in 24 hours.
5. **No ambient authority.** The tunnel carries requests; it never carries the Mac's own tokens or keychain.
6. **Rate limits and size limits per channel** at the host (a link cannot be used to drain the Mac or fill the host).
7. **Audit.** Opening a shared item is logged on the Mac (who, when) and shown to the owner as "opened 3 times".
8. **AI-off and sensitive data.** Mail and messages are never publishable as snapshots without an explicit confirm that names
   what will leave the Mac; shares of docs the person wrote are fine. A view's snapshot carries only the rendered result.
9. **Transport.** TLS at the host. Be honest that the host sees live traffic. Option later: end-to-end encrypt the payload with a
   key in the link's fragment (`#k=...`, never sent to the server), which makes a published snapshot unreadable to the host.
10. **Loop and abuse protection.** The Mac refuses to share through a connection that is not its own; the host refuses a second
    Mac claiming an id; share handlers do not call out.

### 4.5 Availability and honesty

- Live links say **"Priya's Mac is offline"** instead of a blank error, and the owner sees "your Mac is offline, 2 links
  are waiting".
- Reconnect already backs off and recovers. Add a **heartbeat note** to the host (last seen) so a link page can show "last online 10
  minutes ago".
- A person with no Dispatch can open a **published snapshot** or a live link in a plain browser: the host serves a small
  read-only page, so the recipient needs nothing installed.

## 5. What each feature looks like on it

- **Share a doc or a view** (first): "Share → Link". Choose Live or Snapshot, who (anyone with the link / only these emails),
  an expiry. The recipient opens `/s/<token>` read only. A shared **view** gets "Run on my data" if they have Dispatch.
  Until the connection feature ships, sharing stays as it is: the in-app link on one server, and export as a file (what you chose first).
- **Share a session** (read only): the transcript as it is now, live or as a snapshot, with the option to hide tool output. A
  later version allows **"join" with comments** from a named person (invite channel), never typing into the agent.
- **Send a file or a long result to your phone** without pairing round trips: a share to yourself.
- **Webhooks in** (GitHub, Freshdesk, Stripe, anything): a stable public URL per source that queues a signed event and delivers
  it to the Mac when it is next online, so an agent or a routine can react. Today a Mac cannot be reached by these at all.
- **Presence**: "your Mac is online", "agent X finished" pushed to your phone, so the phone does not need to poll.
- **Team features** on a shared server: an admin publishes a view; everyone runs it on their own data.
- **A pet in more than one place**: the phone talks to the same pet; later a second Mac as a read replica.

## 6. Build order (each step useful on its own, each tested)

1. **Refactor, no behaviour change:** name the channel concept in `internal/relay` (a handler registry by prefix); phone is
   channel 1; the existing tests pass unchanged. (Small, and it is what makes the rest cheap.)
2. **Share channel, live:** `/s/<token>` for a doc (read only), tokens stored hashed on the Mac, expiry, revoke, audit count,
   "Mac is offline" page. Hosted serves a minimal viewer. First user-visible win: share a doc by link.
3. **Snapshot publish:** the host's `snapshots` table, "Publish a copy", expiry and revoke, a clear confirm for what leaves.
4. **Person identity:** wire Cognito (ADR 014) so a link can be limited to named emails; verified email forwarded to the Mac.
5. **Views and sessions as shareable things** on those two channels (a view's "Run on my data" import).
6. **Inbound webhooks** with signed delivery and a queue.
7. **Presence and push** to the phone.
8. **End-to-end encrypted snapshots** (key in the link fragment).

## 7. Decisions I would take, and what each costs

| Decision | My lean | Why / cost |
|---|---|---|
| Add channels to the existing tunnel, not a second one | yes | One outbound connection to maintain, one reconnect path; the cost is a routing layer on the host. |
| Live by default, snapshot opt-in | yes | Nothing is copied unless the person chooses; the cost is "only while your Mac is on". |
| Host stores nothing for live traffic | yes | Keeps the privacy promise in `PRODUCT.md`; the cost is no offline links without a snapshot. |
| Link token per item, not a session cookie | yes | Revocable and scoped; the cost is more tokens to manage (a list in Preferences). |
| Wire Cognito for named-email links | after step 3 | Needed for "only Priya", not for the first share. |
| Keep `phone` byte-for-byte compatible | yes | An old phone app keeps working; the cost is a small compatibility shim. |
| Who runs the host | the owner's server today | A hosted product needs a multi-tenant host (ADR 014); this design does not require it to start. |

## 8. Risks and what I could not verify

- **The host sees live traffic** (TLS terminates there). Fine for the owner's own server; for a hosted product it is a trust
  statement to make loudly, with the fragment-key option as the answer.
- **A shared server is not a hosted product.** The relay's Hub assumes the operator trusts themselves. Per-tenant isolation,
  quotas and abuse handling are needed before strangers share one host.
- **Not built, so not measured:** latency of live links through the tunnel (a request is one yamux stream, so it should be a
  few tens of ms plus the Mac's own time), the number of concurrent streams one Mac sustains, and big file transfers
  (the relay caps a body at 64 MB today).
- I read the relay code and its docs; I have not run a hosted relay in this session.

## 9. Questions that change the build

1. **Is the first host your own server (the current `JCM_RELAY_KEY` host), or a multi-tenant one?** My lean: your own, because it
   is what exists, and design the tables so multi-tenant is an addition.
2. **Live-only first, or snapshots too?** My lean: live first (step 2), snapshots right after (step 3), because snapshots are what
   makes a link work when the Mac sleeps.
3. **Named-email links in the first version, or "anyone with the link" first?** My lean: the link first, with an expiry and a
   revoke, then named emails once Cognito is wired.
