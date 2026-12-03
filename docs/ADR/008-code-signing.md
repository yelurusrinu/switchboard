# 008. Distribution: code signing and notarisation

**Status:** open — needs a decision from the project owner
**Date:** 2026-09-07

## Context

The `.dmg` produced by `mac/build-app.sh` is ad-hoc signed. Measured on this
machine rather than assumed:

```
$ codesign -dv "Work Manager.app"
Identifier=work.equal.manager
Signature=adhoc
TeamIdentifier=not set

$ spctl -a -vv "Work Manager.app"
rejected

$ security find-identity -v -p codesigning
0 valid identities found
```

A build you compile yourself runs normally, because the quarantine attribute is
only set on downloaded files. A build someone downloads is blocked with "cannot
be opened because the developer cannot be verified".

There is a second consequence that is easy to attribute to the wrong cause.
`UNUserNotificationCenter`, the modern notification API, refuses an ad-hoc
signed bundle outright: `requestAuthorization` returns "Notifications are not
allowed for this application" with no prompt a user could accept. The app falls
back to the deprecated `NSUserNotification`, which has no such requirement.

## Options

**1. Stay ad-hoc, document the workaround.** What happens today. The README
explains right-click → Open and `xattr -dr com.apple.quarantine`, and says
plainly that both mean trusting the build. Costs nothing. Every new user meets
a security dialog before they meet the app, and the modern notification API
stays out of reach.

**2. Developer ID signing and notarisation.** Requires an Apple Developer
Program membership (99 USD/year) and a Developer ID Application certificate.
Downloads then open normally, and `UNUserNotificationCenter` becomes usable.

The mechanics are already in place, so the membership is the only remaining
step. `mac/build-app.sh` looks for a Developer ID identity and uses it when one
exists, falling back to ad-hoc with a message naming the consequence;
`scripts/notarize-mac.sh` submits and staples. Neither pretends: a failed
signature stops the build, and notarising an unsigned build is refused before
the round trip to Apple rather than after it.

**3. Distribute source only.** No signing question at all, because everyone
builds their own. Rules out giving anyone a `.dmg`.

## Decision

Not yet made, but ADR 010 has raised the stakes. Work Manager is now explicitly
free to use, which implies people receiving builds rather than compiling their
own, and the first thing such a person currently meets is a Gatekeeper refusal.
Option 2 is the one that matches what the licence now promises.

## Consequences of deferring

None that accumulate, and less than before: the signing and notarisation paths
are written and exercised as far as they can be without a certificate, so
choosing option 2 is now a purchase and one `store-credentials` command rather
than a piece of work. The only ongoing cost is that the README must keep telling people how to
get past Gatekeeper, and the notification path must keep its fallback.
