# Force Open Session Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a user recover from “This session is open elsewhere” by pressing “Force open here”.

**Architecture:** Reuse the existing session open path, but add a forced variant that sends `allow_session_takeover: true` on `attach_session`. If the harness still refuses with `SESSION_IN_USE`, surface an explicit unsupported/refused error instead of pretending the Manager can close another terminal.

**Tech Stack:** Go backend, harness JSON protocol, React/Vitest frontend.

## Global Constraints

- Do not stop the jcode session or delete transcript data.
- Normal `open` behavior stays unchanged.
- Force open is an explicit user action only.
- If the harness refuses takeover, show a clear manual-close fallback.

---

### Task 1: Backend force-open endpoint

**Files:**
- Modify: `backend/internal/harness/ops.go`
- Modify: `backend/internal/sessions/watcher.go`
- Modify: `backend/internal/sessions/service.go`
- Modify: `backend/internal/api/handlers.go`
- Modify: `backend/internal/api/server.go`

**Steps:**
- [ ] Add `AttachSessionWithTakeover(ctx, sessionID, allowTakeover)` to emit `allow_session_takeover: true`.
- [ ] Add a `forceTakeover` flag to `Watcher` and use it during attach.
- [ ] Add `Service.ForceOpen(ctx, sessionID)` that bypasses recent refusal cache and starts a force watcher.
- [ ] Add `POST /api/v1/sessions/{id}/force-open` returning a snapshot on success.
- [ ] Map continued `SESSION_IN_USE` to a message explaining force takeover is unavailable/refused.
- [ ] Run backend tests.

### Task 2: Frontend button and tests

**Files:**
- Modify: `web/src/lib/api.ts`
- Modify: `web/src/components/SessionDetail.tsx`
- Modify: `web/src/components/SessionDetail.test.tsx`

**Steps:**
- [ ] Add `api.forceOpenSession(id)`.
- [ ] On the open-elsewhere state, show `Force open here` next to Retry.
- [ ] On success, seed the session snapshot query and refetch history/sessions.
- [ ] On unsupported/refused error, render the error text below the action.
- [ ] Add tests for success and failure flows.
- [ ] Run `npm test -- SessionDetail.test.tsx` and `npm run typecheck`.

### Task 3: Build, restart, commit

**Steps:**
- [ ] Run `npm run build`.
- [ ] Run `go build -o ../jcode-manager ./cmd/server` from `backend/`.
- [ ] Restart `127.0.0.1:7777`.
- [ ] Commit only this feature’s files.
