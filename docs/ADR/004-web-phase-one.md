# 004. Phase 1 is a web application, desktop deferred

**Status:** accepted; the deferral has since been lifted, see below
**Date:** 2026-08-18

## Context

The product will eventually want to be a desktop application. Building it as one
now would mean choosing Tauri or Electron immediately, and letting that choice
shape the domain model.

## Decision

Phase 1 is a web application: a Go backend serving HTTP, WebSocket, and embedded
static assets. No desktop framework is introduced.

## Consequences

The Go API is the product boundary, so a later desktop shell is a container around
the existing application rather than a rewrite. Multiple browser tabs work for
free and are already handled safely.

The cost is no OS integration: no native notifications, no tray, no native
directory picker, so the New Session flow takes a typed path with recent projects
offered as shortcuts.

## Update, 2026-09

The desktop shell now exists (`mac/`), and the prediction held: it is a
container around the unchanged application rather than a rewrite. It embeds a
`WKWebView`, starts the bundled server on loopback, waits for it, and stops it
on quit.

The costs listed above are recovered rather than merely accepted. `NSOpenPanel`
gives the New Session flow a real directory picker, and notifications are
forwarded to macOS through a small `Notification` shim, because `WKWebView`
supplies no Web Notification implementation of its own.

Two constraints found by tracing that path are recorded in `docs/STATUS.md`:
`UNUserNotificationCenter` refuses an ad-hoc signed bundle, which is why the
deprecated `NSUserNotification` is the fallback (see ADR 008), and both Focus
and a frontmost app suppress banners silently, which looks identical to a
broken integration.
