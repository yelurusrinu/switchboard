# Work Manager Phase 1: Open-Source Foundation — Implementation Plan

> **Superseded on licensing, 2026-09-07.** The title and goal below say
> "open-source". That decision was reversed: Work Manager is free to use but
> not open source, and the source is not licensed for modification or
> redistribution. See ADR 010 and the LICENSE file. Everything else in this
> plan stands; it is left as written because it is a record of what was
> planned, not a document to keep current.
>
> **Note, 2026-09-07.** This plan refers to `docs/ADR/008-runtime-registry.md`,
> which was never written. The directory is `docs/ADR/` and 008 and
> 009 are now taken by code signing and the UI library link, so a runtime
> registry record would need the next free number. Left as written otherwise:
> this is a record of what was planned, not a document to keep current.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn `jcode-manager` into Work Manager — a provider-neutral, standalone, open-source agent execution product with a runtime registry, per-project autonomy policy, and evidence capture — with no dependency on Equal Work Core.

**Architecture:** The repository already runs two agent runtimes through separate paths: jcode over a Unix-socket harness, and Claude Code as a subprocess per turn. Phase 1 does not merge them (their capabilities genuinely differ) but puts a **registry** in front of them so a third runtime is a registration rather than a new `if` in five handlers. On top of that it adds two things Phase 2 requires and a standalone product wants anyway: **autonomy policy** per project, and **evidence** captured per turn.

**Tech Stack:** Go 1.26 (backend, `internal/*` packages, `net/http` ServeMux routing, SQLite via versioned migrations), React 18 + TypeScript + Vite + Vitest (web), Playwright/CDP scripts for real-browser checks.

**Spec:** `../equal-work-core/docs/superpowers/specs/2026-09-05-equal-work-convergence-design.md`

## Global Constraints

- **The product must remain fully useful with no Equal Work Core connection.** Phase 1 adds nothing that requires Core. Any code that anticipates Core must work when Core is absent, which in Phase 1 means it is simply not called.
- **Runtime differences are reported, never faked.** Existing rule from `internal/claudecode/claudecode.go`: a runtime that cannot steer reports `Steer: false` and the UI hides the control. Never add a capability that returns a plausible-looking lie.
- **Backend unit tests run with no agent installed.** `go test ./...` must pass on a machine with neither jcode nor the Claude Code CLI. Tests that need a live agent are separate commands (`cmd/e2e`, `web/scripts/*-check.mjs`).
- **No provider credentials are ever stored by the Manager.** jcode and the Claude Code CLI own those.
- **SQLite schema changes go through `migrations` in `backend/internal/store/store.go`**, appending a new numbered entry. Never edit an existing migration; the current highest version is 4 (`claude_code_sessions`).
- **Permission constants** come from `backend/internal/store/users.go`: `PermReadServer`, `PermReadSession`, `PermSendMessage`, `PermInterrupt`, `PermManageServer`, `PermManageProject`, `PermManageMetadata`. Every authenticated route declares one.
- **Go module path** is `github.com/bhargava/jcode-manager/backend`. Phase 1 does **not** change it; the rename is user-facing, and moving the module path would churn every import for no user benefit. This is recorded as a decision in Task 1, not an oversight.
- **API version stays `/api/v1`.** Renaming the product must not break the Android app or a running desktop shell.

---

## File Structure

**New packages:**

| Path | Responsibility |
|---|---|
| `backend/internal/runtimes/registry.go` | The runtime registry: names, availability, capabilities, and which runtime owns a session id. One place that knows the set of runtimes. |
| `backend/internal/runtimes/registry_test.go` | Registry behaviour, including an unknown runtime and a runtime whose CLI is absent. |
| `backend/internal/policy/policy.go` | Autonomy policy: the rules a project's agent work must obey, and the decision function that evaluates an operation against them. |
| `backend/internal/policy/policy_test.go` | Policy evaluation, defaults, and the deny-by-default cases. |
| `backend/internal/policy/store.go` | Reading and writing a project's policy in SQLite. |
| `backend/internal/policy/store_test.go` | Round-trip, default-on-missing, and update. |
| `backend/internal/evidence/evidence.go` | Evidence records: what an agent turn produced, addressable per session and turn. |
| `backend/internal/evidence/evidence_test.go` | Recording, listing, and size bounding. |
| `backend/internal/evidence/store.go` | Evidence persistence in SQLite. |
| `backend/internal/evidence/store_test.go` | Round-trip and per-session listing. |
| `backend/internal/api/runtimes.go` | `GET /api/v1/runtimes` — the registry over HTTP. |
| `backend/internal/api/runtimes_test.go` | Route auth and shape. |
| `backend/internal/api/policy.go` | Policy routes. |
| `backend/internal/api/policy_test.go` | Route auth, validation, round-trip. |
| `backend/internal/api/evidence.go` | Evidence routes. |
| `backend/internal/api/evidence_test.go` | Route auth and listing. |
| `web/src/lib/runtimes.ts` | Frontend runtime catalogue fetched from the API rather than hardcoded. |
| `web/src/lib/runtimes.test.ts` | Catalogue parsing and the empty case. |
| `web/src/components/PolicyDialog.tsx` | Per-project policy editor. |
| `web/src/components/PolicyDialog.test.tsx` | Rendering, editing, and saving. |
| `docs/adr/0NN-runtime-registry.md` | Why a registry rather than more branches. Not written; 008 and 009 are now taken, so this needs the next free number. |
| `docs/ADR/009-autonomy-policy.md` | Why policy is enforced on the node, and why it is a product feature before Core exists. |

**Modified:**

| Path | Change |
|---|---|
| `backend/internal/store/store.go` | Migrations 5 (`project_policy`) and 6 (`evidence`). |
| `backend/internal/api/server.go` | Register the new routes; hold the registry. |
| `backend/internal/api/claude.go:392` | `isClaudeSession` delegates to the registry. |
| `backend/internal/claudecode/manager.go:217` | `ClaudeCodeCapabilities` moves behind the registry's `Capabilities` accessor, unchanged in value. |
| `README.md`, `docs/*.md` | Product rename. |
| `web/package.json`, `app/src-tauri/tauri.conf.json`, `app/src-tauri/Cargo.toml`, `scripts/*.sh` | Product rename in user-visible names only. |

---

### Task 1: Rename to Work Manager

The rename is user-facing only: the Go module path, the API prefix, the SQLite file name, and the on-disk directories stay exactly as they are. Changing them would break every existing installation and every running desktop shell for no user benefit, and the reason the product was renamed — it now drives more than one runtime — says nothing about its import paths.

**Files:**
- Modify: `README.md`
- Modify: `web/package.json` (the `name` field only)
- Modify: `app/src-tauri/tauri.conf.json` (`productName`, `identifier` left alone)
- Modify: `docs/ARCHITECTURE.md`, `docs/STATUS.md`
- Create: `docs/ADR/008-runtime-registry.md` (written here because it explains the rename's substance)
- Test: `backend/internal/api/server_test.go` (existing; must stay green)

**Interfaces:**
- Consumes: nothing.
- Produces: no code interface. Later tasks assume `docs/ADR/008-runtime-registry.md` exists and may reference it.

- [ ] **Step 1: Record the decision that fixes the rename's scope**

Create `docs/ADR/008-runtime-registry.md`:

```markdown
# 8. A runtime registry, and what the rename does not change

## Status

Accepted.

## Context

This started as a control centre for jcode sessions and was named for it.
It now also drives Claude Code, through a completely different mechanism:
jcode is a long-lived bridge the Manager attaches to over a Unix socket,
Claude Code is a process per turn with its own conversation on disk. A name
that says "jcode" misdescribes the product, and a third runtime would
misdescribe it further.

Adding Claude Code was done by branching: `isClaudeSession(id)` at the top
of each shared handler, and a `/claude` group beside the jcode routes. That
was the right size for two. For three it means every shared handler grows a
second branch, and the set of runtimes exists only as a pattern spread
across files rather than as a thing that can be listed.

## Decision

The product is called **Work Manager**. A `runtimes` package holds the
registry: which runtimes exist, whether each is available on this machine,
what each can do, and which one owns a given session id. Handlers ask the
registry instead of testing for a specific runtime.

**The rename is user-facing only.** The Go module path stays
`github.com/bhargava/jcode-manager/backend`, the HTTP prefix stays
`/api/v1`, the SQLite file keeps its name, and the harness code keeps
speaking to jcode as before. Renaming those would break every installed
copy, every Android client pointed at a Manager, and every desktop shell
carrying a bundled server, to make internal identifiers match a marketing
decision. The name of a Go import is not a product surface.

## Consequences

- A new runtime is a registration plus its own driver package, not an edit
  to five handlers.
- The registry is the single place that can answer "what can this session
  do", which is what the UI needs to hide controls honestly.
- Someone reading the import path will see the old name. This ADR is why.
```

- [ ] **Step 2: Rename the product in the README's first paragraph**

In `README.md`, replace lines 1-7:

```markdown
# Work Manager

A web control center for managing many agent sessions at once: see what every
agent is doing, open one, send prompts, watch streaming output, and act on
whichever needs attention, without opening a terminal per session.

It drives two runtimes today, jcode and Claude Code, and is built to take
more. The agent runtimes do the work; this is the management layer around
them. The Go import path still says `jcode-manager`, deliberately — see
`docs/ADR/008-runtime-registry.md`.
```

- [ ] **Step 3: Rename in the web package manifest**

In `web/package.json`, change the `name` field:

```json
  "name": "work-manager-web",
```

- [ ] **Step 4: Rename the desktop product name**

In `app/src-tauri/tauri.conf.json`, change `productName` to `Work Manager`. Leave `identifier` unchanged: it is the macOS bundle identifier, and changing it makes the operating system treat an upgrade as a different application, orphaning its permissions and its keychain entries.

- [ ] **Step 5: Verify nothing broke**

Run: `cd backend && go build ./... && go test ./...`
Expected: builds and all tests PASS. No Go source changed in this task, so a failure here means something was edited that should not have been.

Run: `cd web && pnpm test`
Expected: PASS. The suite asserts on rendered strings; if a test referenced the product name in an assertion, update the assertion, not the product name.

- [ ] **Step 6: Commit**

```bash
git add README.md web/package.json app/src-tauri/tauri.conf.json docs/ADR/008-runtime-registry.md docs/ARCHITECTURE.md docs/STATUS.md
git commit -m "Call it Work Manager, and say what the rename does not touch"
```

---

### Task 2: The runtime registry

**Files:**
- Create: `backend/internal/runtimes/registry.go`
- Test: `backend/internal/runtimes/registry_test.go`

**Interfaces:**
- Consumes: `claudecode.Available()`, `claudecode.ClaudeCodeCapabilities()` from `backend/internal/claudecode`.
- Produces:
  - `type Capabilities struct { Steer, Queue, Compact, Clear, Insights, Interrupt, Resume bool }` with JSON tags matching `claudecode.Capabilities` exactly.
  - `type Runtime struct { ID, Label string; Available bool; Version string; Capabilities Capabilities }`
  - `func New(claudeAvailable func() bool) *Registry`
  - `func (r *Registry) List() []Runtime`
  - `func (r *Registry) Get(id string) (Runtime, bool)`
  - `func (r *Registry) CapabilitiesFor(id string) Capabilities`

- [ ] **Step 1: Write the failing test**

Create `backend/internal/runtimes/registry_test.go`:

```go
package runtimes

import "testing"

// The registry must list every runtime the product knows about, including
// ones that are not installed here. A runtime missing from the list is a
// runtime the UI cannot explain the absence of: the New Session dialog would
// simply not offer it, which reads as a bug rather than as "install the CLI".
func TestListIncludesUnavailableRuntimes(t *testing.T) {
	registry := New(func() bool { return false })

	listed := registry.List()
	if len(listed) != 2 {
		t.Fatalf("List() returned %d runtimes, want 2 (jcode and claude-code)", len(listed))
	}

	byID := map[string]Runtime{}
	for _, runtime := range listed {
		byID[runtime.ID] = runtime
	}

	claude, ok := byID["claude-code"]
	if !ok {
		t.Fatal("claude-code is absent from the registry")
	}
	if claude.Available {
		t.Error("claude-code reports available with no CLI installed")
	}
	if claude.Label == "" {
		t.Error("claude-code has no human label; the picker would render a blank row")
	}
}

// Availability is asked at call time, not captured at construction. The CLI
// can be installed while the Manager is running, and a registry built at
// startup would report it missing until a restart.
func TestAvailabilityIsEvaluatedPerCall(t *testing.T) {
	installed := false
	registry := New(func() bool { return installed })

	if runtime, _ := registry.Get("claude-code"); runtime.Available {
		t.Fatal("claude-code available before the CLI was installed")
	}

	installed = true

	runtime, ok := registry.Get("claude-code")
	if !ok {
		t.Fatal("claude-code disappeared from the registry")
	}
	if !runtime.Available {
		t.Error("installing the CLI did not make the runtime available")
	}
}

// jcode's availability is not the registry's to judge: the harness supervisor
// already owns starting and finding the bridge, and a second opinion here
// would be a second thing to contradict it.
func TestJcodeIsAlwaysListedAsTheDefaultRuntime(t *testing.T) {
	registry := New(func() bool { return false })

	runtime, ok := registry.Get("jcode")
	if !ok {
		t.Fatal("jcode is absent from the registry")
	}
	if !runtime.Capabilities.Steer {
		t.Error("jcode reports it cannot steer; it can, and the control would be hidden")
	}
	if !runtime.Capabilities.Queue {
		t.Error("jcode reports no queue; the held-message list would be hidden")
	}
}

// An unknown id must be refused rather than answered with a zero value. A
// zero Capabilities says every control is unsupported, so a typo would
// silently produce a session page with nothing on it.
func TestUnknownRuntimeIsRefused(t *testing.T) {
	registry := New(func() bool { return true })

	if _, ok := registry.Get("cursor"); ok {
		t.Error("Get(\"cursor\") succeeded for a runtime that does not exist")
	}
}

// Claude Code's capabilities come from the package that drives it, not from a
// copy here. A second copy is a second thing to drift, which is exactly how
// the platform repo's authz scopes diverged.
func TestClaudeCapabilitiesMatchTheDrivingPackage(t *testing.T) {
	registry := New(func() bool { return true })

	got := registry.CapabilitiesFor("claude-code")
	if got.Steer {
		t.Error("claude-code reports steer; a subprocess has no mid-turn channel")
	}
	if !got.Interrupt {
		t.Error("claude-code reports it cannot interrupt; signalling the process works")
	}
	if !got.Resume {
		t.Error("claude-code reports it cannot resume; --resume works")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/runtimes/ -v`
Expected: FAIL to build, with `undefined: New` and `undefined: Runtime`.

- [ ] **Step 3: Write the implementation**

Create `backend/internal/runtimes/registry.go`:

```go
// Package runtimes is the registry of agent runtimes this Manager can drive.
//
// Two exist today and they are not alike: jcode is a long-lived bridge the
// Manager attaches to over a Unix socket, and Claude Code is a process per
// turn with its own conversation on disk. They are deliberately not unified
// behind one driver interface, because pretending they are the same means
// either crippling jcode to what a subprocess can do or offering Claude Code
// controls that can only fail.
//
// What IS shared is the set of questions the rest of the Manager asks about a
// runtime: does it exist, is it installed here, and what can it do. Those live
// here, so a third runtime is a registration rather than another branch in
// every shared handler.
package runtimes

import "github.com/bhargava/jcode-manager/backend/internal/claudecode"

// Capabilities is what a runtime can actually do. The field set and its JSON
// tags match claudecode.Capabilities exactly, because the browser already
// reads that shape from the session snapshot and a second shape would mean a
// second set of UI checks.
type Capabilities struct {
	Steer     bool `json:"steer"`
	Queue     bool `json:"queue"`
	Compact   bool `json:"compact"`
	Clear     bool `json:"clear"`
	Insights  bool `json:"insights"`
	Interrupt bool `json:"interrupt"`
	Resume    bool `json:"resume"`
}

// Runtime is one agent runtime as the API reports it.
type Runtime struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Available is whether this machine can actually run it. False is a
	// normal, explainable state, not an error: the CLI may simply not be
	// installed.
	Available bool `json:"available"`
	// Version is the runtime's own reported version, or "" when it is not
	// installed or does not report one.
	Version      string       `json:"version,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
}

// Registry answers which runtimes exist and what each can do.
type Registry struct {
	// claudeAvailable is injected rather than called directly so a test can
	// exercise both states without installing or removing a CLI.
	claudeAvailable func() bool
}

// New builds the registry. claudeAvailable reports whether the Claude Code
// CLI is on PATH; pass claudecode.Available in production.
func New(claudeAvailable func() bool) *Registry {
	if claudeAvailable == nil {
		claudeAvailable = claudecode.Available
	}
	return &Registry{claudeAvailable: claudeAvailable}
}

// jcodeCapabilities is what the harness runtime supports. Stated here rather
// than probed, because these are protocol facts verified in
// docs/HARNESS_API_MAPPING.md, not per-installation ones.
func jcodeCapabilities() Capabilities {
	return Capabilities{
		Steer:     true,
		Queue:     true,
		Compact:   true,
		Clear:     true,
		Insights:  true,
		Interrupt: true,
		Resume:    true,
	}
}

// fromClaudeCode converts the driving package's capabilities without
// restating them, so the two cannot drift.
func fromClaudeCode(c claudecode.Capabilities) Capabilities {
	return Capabilities{
		Steer:     c.Steer,
		Queue:     c.Queue,
		Compact:   c.Compact,
		Clear:     c.Clear,
		Insights:  c.Insights,
		Interrupt: c.Interrupt,
		Resume:    c.Resume,
	}
}

// List returns every runtime, installed or not.
//
// Unavailable ones are included on purpose: a runtime missing from the list
// is one whose absence the UI cannot explain, so the picker would silently
// lack an option rather than saying "install the CLI".
func (r *Registry) List() []Runtime {
	return []Runtime{
		{
			ID:           "jcode",
			Label:        "jcode",
			Available:    true,
			Capabilities: jcodeCapabilities(),
		},
		{
			ID:           "claude-code",
			Label:        "Claude Code",
			Available:    r.claudeAvailable(),
			Capabilities: fromClaudeCode(claudecode.ClaudeCodeCapabilities()),
		},
	}
}

// Get returns one runtime by id. The second return is false for an unknown
// id, rather than a zero Runtime: a zero Capabilities claims every control is
// unsupported, so a typo would produce an empty session page instead of an
// error.
func (r *Registry) Get(id string) (Runtime, bool) {
	for _, runtime := range r.List() {
		if runtime.ID == id {
			return runtime, true
		}
	}
	return Runtime{}, false
}

// CapabilitiesFor returns what a runtime supports, or the zero value for an
// unknown one. The zero value denies everything, which is the safe direction:
// an unknown runtime offers no controls rather than all of them.
func (r *Registry) CapabilitiesFor(id string) Capabilities {
	runtime, ok := r.Get(id)
	if !ok {
		return Capabilities{}
	}
	return runtime.Capabilities
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `cd backend && go test ./internal/runtimes/ -v`
Expected: all five tests PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/runtimes/
git commit -m "Ask a registry which runtimes exist, rather than each handler"
```

---

### Task 3: Serve the registry over HTTP

**Files:**
- Create: `backend/internal/api/runtimes.go`
- Test: `backend/internal/api/runtimes_test.go`
- Modify: `backend/internal/api/server.go` (add the `Runtimes` field and the route)

**Interfaces:**
- Consumes: `runtimes.New`, `runtimes.Registry`, `(*Registry).List` from Task 2; `store.PermReadServer`; the `newTestServer`/`do` helpers in `backend/internal/api/server_test.go`.
- Produces: `GET /api/v1/runtimes` returning `{"runtimes": [...]}`; `func (s *Server) registry() *runtimes.Registry` on `Server`.

- [ ] **Step 1: Write the failing test**

Create `backend/internal/api/runtimes_test.go`:

```go
package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bhargava/jcode-manager/backend/internal/store"
)

// The New Session dialog asks what it may offer. Hardcoding the list in the
// browser meant a runtime added to the backend was invisible until the
// frontend was rebuilt, which is exactly the frontend/backend coupling the
// platform's ui-engine exists to kill.
func TestRuntimesAreListedOverHTTP(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", "/api/v1/runtimes", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("runtimes = %d, body %s", res.Code, res.Body.String())
	}

	var body struct {
		Runtimes []struct {
			ID           string `json:"id"`
			Label        string `json:"label"`
			Available    bool   `json:"available"`
			Capabilities struct {
				Steer     bool `json:"steer"`
				Interrupt bool `json:"interrupt"`
			} `json:"capabilities"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("runtimes body: %v", err)
	}
	if len(body.Runtimes) < 2 {
		t.Fatalf("listed %d runtimes, want at least jcode and claude-code", len(body.Runtimes))
	}

	byID := map[string]bool{}
	for _, runtime := range body.Runtimes {
		byID[runtime.ID] = true
		if runtime.Label == "" {
			t.Errorf("runtime %q has no label; the picker would render a blank row", runtime.ID)
		}
	}
	if !byID["jcode"] || !byID["claude-code"] {
		t.Errorf("runtimes = %v, want both jcode and claude-code", byID)
	}
}

// Every route that describes the server is authenticated, per the rule that
// there is no anonymous surface beyond health and bootstrap.
func TestRuntimesRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	res := do(handler, "GET", "/api/v1/runtimes", "", "")
	if res.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated runtimes = %d, want 401", res.Code)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/api/ -run TestRuntimes -v`
Expected: FAIL. `TestRuntimesAreListedOverHTTP` gets 404 because the route does not exist; `TestRuntimesRequireAToken` may pass incidentally on the 404, which is why the first test is the real one.

- [ ] **Step 3: Add the handler**

Create `backend/internal/api/runtimes.go`:

```go
package api

// The runtime catalogue, over HTTP.
//
// The browser used to hold this list itself, which meant the set of runtimes
// existed twice and a backend addition was invisible until the frontend was
// rebuilt and shipped. One list, served, is the same reasoning that put the
// nav registry in one file rather than three.

import "net/http"

func (s *Server) handleListRuntimes(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"runtimes": s.registry().List(),
	})
}
```

- [ ] **Step 4: Hold the registry on the server and route to it**

In `backend/internal/api/server.go`, add the import:

```go
	"github.com/bhargava/jcode-manager/backend/internal/runtimes"
```

Add to the `Server` struct, immediately after the `claudeManager` field:

```go
	// The runtime catalogue. Built once, but every availability question it
	// answers is evaluated per call, so installing a CLI takes effect without
	// a restart.
	registryOnce sync.Once
	runtimes     *runtimes.Registry
```

Add the accessor at the end of `server.go`:

```go
// registry returns the runtime catalogue, built on first use.
func (s *Server) registry() *runtimes.Registry {
	s.registryOnce.Do(func() {
		s.runtimes = runtimes.New(nil)
	})
	return s.runtimes
}
```

In `Routes`, add beside the other server-description routes (next to the `/api/v1/diagnostics` line):

```go
	mux.HandleFunc("GET /api/v1/runtimes", authed(store.PermReadServer, s.handleListRuntimes))
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/api/ -run TestRuntimes -v`
Expected: both tests PASS.

Run: `cd backend && go test ./...`
Expected: PASS. Nothing else changed behaviour.

- [ ] **Step 6: Commit**

```bash
git add backend/internal/api/runtimes.go backend/internal/api/runtimes_test.go backend/internal/api/server.go
git commit -m "Serve the runtime catalogue instead of hardcoding it in the browser"
```

---

### Task 4: Route session-ownership questions through the registry

`isClaudeSession` is the one place that answers "which runtime owns this id", and it does so by asking the Claude Code manager directly. A third runtime would mean a second such function and a second branch in each of the six shared handlers that call it. This task changes the answer's shape without changing any behaviour.

**Files:**
- Modify: `backend/internal/api/claude.go:391-395`
- Test: `backend/internal/api/runtime_ownership_test.go` (create)

**Interfaces:**
- Consumes: `(*Server).claude()` and `(*Server).registry()`.
- Produces: `func (s *Server) runtimeFor(id string) string` returning `"claude-code"`, or `"jcode"` when no other runtime claims the id. `isClaudeSession` remains, implemented in terms of it, so the six existing call sites are untouched by this task.

- [ ] **Step 1: Write the failing test**

Create `backend/internal/api/runtime_ownership_test.go`:

```go
package api

import (
	"testing"
	"time"
)

// One question, asked once: which runtime owns this session. Six shared
// handlers branch on the answer, and each new runtime would otherwise add its
// own predicate beside isClaudeSession until the handlers carried a chain of
// them.
func TestRuntimeForIdentifiesTheOwningRuntime(t *testing.T) {
	server, _ := newTestServer(t)

	const claudeID = "6f6b6f11-1111-2222-3333-444444444444"
	server.claude().Adopt(claudeID, t.TempDir(), time.Now(), false)

	if got := server.runtimeFor(claudeID); got != "claude-code" {
		t.Errorf("runtimeFor(a claude session) = %q, want claude-code", got)
	}
}

// jcode is the default rather than a lookup, because the harness owns ids the
// Manager never minted: a session created in a terminal is jcode's and this
// process has no record of it. Answering "unknown" would send a real session
// down the not-found path.
func TestRuntimeForDefaultsToJcode(t *testing.T) {
	server, _ := newTestServer(t)

	if got := server.runtimeFor("session_spider_unknown_to_this_process"); got != "jcode" {
		t.Errorf("runtimeFor(an unrecorded id) = %q, want jcode", got)
	}
}

// The existing predicate keeps working, because six handlers call it and
// changing them all in one commit would make the diff about routing rather
// than about this.
func TestIsClaudeSessionStillAnswers(t *testing.T) {
	server, _ := newTestServer(t)

	const claudeID = "7a7b7c11-1111-2222-3333-555555555555"
	server.claude().Adopt(claudeID, t.TempDir(), time.Now(), false)

	if !server.isClaudeSession(claudeID) {
		t.Error("isClaudeSession is false for an adopted claude session")
	}
	if server.isClaudeSession("session_spider_unknown") {
		t.Error("isClaudeSession is true for a jcode id")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/api/ -run TestRuntimeFor -v`
Expected: FAIL to build, with `server.runtimeFor undefined`.

- [ ] **Step 3: Implement it**

In `backend/internal/api/claude.go`, replace `isClaudeSession` (currently lines 391-395) with:

```go
/**
 * runtimeFor says which runtime owns a session id.
 *
 * jcode is the default rather than one branch of a lookup, and that asymmetry
 * is deliberate: the harness owns sessions this process never created — one
 * started in a terminal, one from a previous install — so an id with no local
 * record is far more likely to be jcode's than unknown. Answering "unknown"
 * would route a real session to the not-found path.
 */
func (s *Server) runtimeFor(id string) string {
	if _, ok := s.claude().Get(id); ok {
		return "claude-code"
	}
	return "jcode"
}

// isClaudeSession says whether an id belongs to the Claude Code runtime. Kept
// as the predicate the shared handlers already call, expressed in terms of
// the one ownership question above.
func (s *Server) isClaudeSession(id string) bool {
	return s.runtimeFor(id) == "claude-code"
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/api/ -run 'TestRuntimeFor|TestIsClaudeSession' -v`
Expected: all three tests PASS.

Run: `cd backend && go test ./internal/api/`
Expected: PASS, including the existing `TestSharedRoutesDelegateClaudeSessions`, which is the regression guard for these six call sites.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/api/claude.go backend/internal/api/runtime_ownership_test.go
git commit -m "Ask which runtime owns a session, not whether it is Claude Code"
```

---

### Task 5: Autonomy policy — the domain

Policy is what a project permits an agent to do. It exists in Phase 1, before any Core connection, because a standalone Work Manager driving an agent against a real repository needs the same guardrails a delegated one does. Phase 2 sends work from Core; policy is what makes accepting that work safe.

**Files:**
- Create: `backend/internal/policy/policy.go`
- Test: `backend/internal/policy/policy_test.go`
- Create: `docs/ADR/009-autonomy-policy.md`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `type Policy struct { AllowWrite, AllowCommit, AllowPush, AllowPullRequest, AllowNetwork bool; ForbiddenPaths []string; MaxTurnMinutes int }`
  - `func Default() Policy`
  - `type Operation struct { Kind string; Path string }` where `Kind` is one of `"write"`, `"commit"`, `"push"`, `"pull_request"`, `"network"`.
  - `type Decision struct { Allowed bool; Reason string }`
  - `func Evaluate(p Policy, op Operation) Decision`

- [ ] **Step 1: Write the failing test**

Create `backend/internal/policy/policy_test.go`:

```go
package policy

import "testing"

// The default has to be usable, or every project starts by editing settings.
// Writing files is the job; pushing to a shared branch is not something to
// discover an agent did.
func TestDefaultAllowsLocalWorkAndWithholdsPublishing(t *testing.T) {
	p := Default()

	if !p.AllowWrite {
		t.Error("the default forbids writing files, which is the whole job")
	}
	if !p.AllowCommit {
		t.Error("the default forbids committing; local history is how work is reviewed")
	}
	if p.AllowPush {
		t.Error("the default allows pushing; publishing must be a decision, not a default")
	}
	if p.AllowPullRequest {
		t.Error("the default allows opening pull requests without being asked")
	}
}

// An operation nobody wrote a rule for is refused. The alternative is that
// adding a new operation kind silently permits it everywhere, which is how a
// guardrail becomes decorative.
func TestUnknownOperationsAreRefused(t *testing.T) {
	decision := Evaluate(Default(), Operation{Kind: "deploy"})

	if decision.Allowed {
		t.Error("an unrecognised operation was allowed")
	}
	if decision.Reason == "" {
		t.Error("a refusal with no reason cannot be shown to the user")
	}
}

// Forbidden paths are the case a boolean cannot express: writing is allowed
// in general and specifically not here.
func TestForbiddenPathsBeatAGeneralPermission(t *testing.T) {
	p := Default()
	p.ForbiddenPaths = []string{".env", "infra/"}

	if decision := Evaluate(p, Operation{Kind: "write", Path: "src/main.go"}); !decision.Allowed {
		t.Errorf("an ordinary write was refused: %s", decision.Reason)
	}

	decision := Evaluate(p, Operation{Kind: "write", Path: ".env"})
	if decision.Allowed {
		t.Error("a write to a forbidden path was allowed")
	}
	if decision.Reason == "" {
		t.Error("the refusal does not say which rule stopped it")
	}
}

// A prefix rule covers a directory's contents, or "infra/" would forbid only
// a file literally named that.
func TestForbiddenDirectoriesCoverTheirContents(t *testing.T) {
	p := Default()
	p.ForbiddenPaths = []string{"infra/"}

	if decision := Evaluate(p, Operation{Kind: "write", Path: "infra/main.tf"}); decision.Allowed {
		t.Error("a write inside a forbidden directory was allowed")
	}
}

// Turning a permission on has to actually turn it on, which is the case a
// deny-by-default test can pass without.
func TestGrantingAPermissionAllowsIt(t *testing.T) {
	p := Default()
	p.AllowPush = true

	if decision := Evaluate(p, Operation{Kind: "push"}); !decision.Allowed {
		t.Errorf("push was refused after being allowed: %s", decision.Reason)
	}
}

// A path is checked even when the caller passes none, so an operation kind
// that forgot to carry its path cannot bypass a path rule.
func TestPathRulesDoNotApplyToPathlessOperations(t *testing.T) {
	p := Default()
	p.AllowNetwork = true
	p.ForbiddenPaths = []string{".env"}

	if decision := Evaluate(p, Operation{Kind: "network"}); !decision.Allowed {
		t.Errorf("a network call was refused by a path rule: %s", decision.Reason)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/policy/ -v`
Expected: FAIL to build, with `undefined: Default` and `undefined: Evaluate`.

- [ ] **Step 3: Write the implementation**

Create `backend/internal/policy/policy.go`:

```go
// Package policy is what a project permits an agent to do.
//
// This exists before there is anything delegating work to this Manager, and
// that ordering is deliberate: an agent running against a real repository on
// someone's machine needs the same guardrails whether the goal came from a
// person sitting here or from a control plane. Adding the rules afterwards
// would mean the first delegated work item ran with none.
//
// The rules are deliberately coarse. A fine-grained permission model that
// nobody configures is weaker than five booleans people actually set, and the
// agent runtimes have their own permission prompts underneath this.
package policy

import (
	"fmt"
	"strings"
)

// Policy is one project's rules.
type Policy struct {
	// AllowWrite covers modifying files in the working directory.
	AllowWrite bool `json:"allowWrite"`
	// AllowCommit covers writing local git history.
	AllowCommit bool `json:"allowCommit"`
	// AllowPush covers publishing to a remote, which is the first rule whose
	// breach other people see.
	AllowPush bool `json:"allowPush"`
	// AllowPullRequest covers opening a pull request.
	AllowPullRequest bool `json:"allowPullRequest"`
	// AllowNetwork covers outbound calls made by tools, not by the model
	// provider: talking to the model is how the agent works at all.
	AllowNetwork bool `json:"allowNetwork"`
	// ForbiddenPaths are refused even when the matching permission is granted.
	// A trailing slash marks a directory, whose contents are covered too.
	ForbiddenPaths []string `json:"forbiddenPaths"`
	// MaxTurnMinutes bounds a single turn. Zero means no bound.
	MaxTurnMinutes int `json:"maxTurnMinutes"`
}

/**
 * Default is what a project gets before anyone configures it.
 *
 * Writing and committing are on, because they are the work: a policy that
 * forbids them by default means every project begins with a settings trip and
 * the feature gets switched off wholesale. Pushing and opening pull requests
 * are off, because those are the actions other people see, and "the agent
 * pushed to main" must be something someone chose rather than something they
 * failed to prevent.
 */
func Default() Policy {
	return Policy{
		AllowWrite:       true,
		AllowCommit:      true,
		AllowPush:        false,
		AllowPullRequest: false,
		AllowNetwork:     true,
		ForbiddenPaths:   nil,
		MaxTurnMinutes:   0,
	}
}

// Operation is a thing an agent is about to do.
type Operation struct {
	// Kind is "write", "commit", "push", "pull_request", or "network".
	Kind string
	// Path is the file the operation touches, for kinds that touch one.
	Path string
}

// Decision is the answer, with the reason a refusal can be shown with.
type Decision struct {
	Allowed bool
	Reason  string
}

func allow() Decision { return Decision{Allowed: true} }

func refuse(format string, args ...any) Decision {
	return Decision{Allowed: false, Reason: fmt.Sprintf(format, args...)}
}

/**
 * Evaluate answers whether an operation is permitted.
 *
 * Unknown kinds are refused. The alternative — treating anything unrecognised
 * as allowed — means that adding an operation kind quietly permits it in every
 * existing project, so the guardrail weakens every time the vocabulary grows.
 */
func Evaluate(p Policy, op Operation) Decision {
	// The path rule runs first, because it is the one that overrides a granted
	// permission: writing may be allowed in general and still not here.
	if op.Path != "" {
		if rule, forbidden := matchForbidden(p.ForbiddenPaths, op.Path); forbidden {
			return refuse("%q is covered by the forbidden path %q", op.Path, rule)
		}
	}

	switch op.Kind {
	case "write":
		if !p.AllowWrite {
			return refuse("this project does not allow an agent to modify files")
		}
	case "commit":
		if !p.AllowCommit {
			return refuse("this project does not allow an agent to commit")
		}
	case "push":
		if !p.AllowPush {
			return refuse("this project does not allow an agent to push")
		}
	case "pull_request":
		if !p.AllowPullRequest {
			return refuse("this project does not allow an agent to open a pull request")
		}
	case "network":
		if !p.AllowNetwork {
			return refuse("this project does not allow agent tools to reach the network")
		}
	default:
		return refuse("%q is not an operation this policy knows how to judge", op.Kind)
	}
	return allow()
}

// matchForbidden reports the first rule covering path, if any. A rule ending
// in "/" covers everything beneath it; anything else must match exactly.
func matchForbidden(rules []string, path string) (string, bool) {
	clean := strings.TrimPrefix(path, "./")
	for _, rule := range rules {
		if rule == "" {
			continue
		}
		if strings.HasSuffix(rule, "/") {
			if strings.HasPrefix(clean, rule) {
				return rule, true
			}
			continue
		}
		if clean == rule {
			return rule, true
		}
	}
	return "", false
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/policy/ -v`
Expected: all six tests PASS.

- [ ] **Step 5: Record the decision**

Create `docs/ADR/009-autonomy-policy.md`:

```markdown
# 9. Autonomy policy lives on the machine that runs the agent

## Status

Accepted.

## Context

An agent with a shell in a repository can do everything the person running it
can. Until now the only limits were the runtime's own permission prompts,
which are per-tool and per-turn, and the fact that a human was watching.

Work Manager is about not watching every turn, and Phase 2 will let a control
plane send work here. Both remove the human who was the actual guardrail.

## Decision

Each project carries a policy: whether an agent may write, commit, push, open
a pull request, or make network calls through its tools, plus paths that are
refused regardless and a bound on a single turn.

**It is enforced here, on the machine that runs the agent**, not by whatever
asked for the work. That is the only place with the facts — the real path
being written, the real remote being pushed to — and the only place that can
refuse before the action rather than complain after it.

Phase 3 adds a second enforcement point in Equal Work Core, at acceptance.
Two points is deliberate: a modified node must not be able to launder a
forbidden action into an accepted outcome by simply not enforcing the rule.

Defaults allow writing and committing and withhold pushing and pull requests.
A default that forbade the work would be switched off wholesale on the first
project; a default that permitted publishing would make "the agent pushed to
main" something nobody chose.

## Consequences

- Policy is a product feature with no Core in sight, which is what makes the
  open-source Manager safe to leave running.
- The rules are coarse. Five booleans people set beat a permission matrix
  nobody configures.
- An unrecognised operation is refused, so extending the vocabulary cannot
  quietly widen what existing projects permit.
```

- [ ] **Step 6: Commit**

```bash
git add backend/internal/policy/ docs/ADR/009-autonomy-policy.md
git commit -m "Give a project rules an agent has to obey, and refuse what has none"
```

---

### Task 6: Persist policy per project

**Files:**
- Create: `backend/internal/policy/store.go`
- Test: `backend/internal/policy/store_test.go`
- Modify: `backend/internal/store/store.go` (append migration 5)

**Interfaces:**
- Consumes: `Policy`, `Default()` from Task 5.
- Produces:
  - `type Store struct { db *sql.DB }`
  - `func NewStore(db *sql.DB) *Store`
  - `func (s *Store) For(ctx context.Context, projectPath string) (Policy, error)` returning `Default()` when nothing is stored.
  - `func (s *Store) Set(ctx context.Context, projectPath string, p Policy) error`

- [ ] **Step 1: Add the migration**

In `backend/internal/store/store.go`, append to the `migrations` slice, after the `version: 4` entry:

```go
	{
		version: 5,
		name:    "project_policy",
		stmts: []string{
			// One row per project, keyed by its absolute path rather than by a
			// project id: a policy has to be findable from a session's working
			// directory, which is the only thing an agent operation carries.
			// The rules themselves are JSON because they are read and written
			// whole; querying individual permissions across projects is not a
			// thing anything needs to do.
			`CREATE TABLE IF NOT EXISTS project_policy (
				project_path TEXT PRIMARY KEY,
				rules TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
```

- [ ] **Step 2: Write the failing test**

Create `backend/internal/policy/store_test.go`:

```go
package policy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bhargava/jcode-manager/backend/internal/store"
)

func testStore(t *testing.T) *Store {
	t.Helper()

	dir, err := os.MkdirTemp("", "work-manager-policy-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	db, err := store.Open(filepath.Join(dir, "policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewStore(db.DB())
}

// A project nobody has configured must still have rules. Returning a zero
// Policy would forbid writing, so an agent would refuse its own job until
// someone visited settings.
func TestAnUnconfiguredProjectGetsTheDefault(t *testing.T) {
	s := testStore(t)

	p, err := s.For(context.Background(), "/tmp/never-configured")
	if err != nil {
		t.Fatal(err)
	}
	if !p.AllowWrite {
		t.Error("an unconfigured project forbids writing; the default was not applied")
	}
	if p.AllowPush {
		t.Error("an unconfigured project allows pushing")
	}
}

func TestPolicySurvivesARoundTrip(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	want := Default()
	want.AllowPush = true
	want.ForbiddenPaths = []string{".env", "infra/"}
	want.MaxTurnMinutes = 45

	if err := s.Set(ctx, "/repos/api", want); err != nil {
		t.Fatal(err)
	}

	got, err := s.For(ctx, "/repos/api")
	if err != nil {
		t.Fatal(err)
	}
	if !got.AllowPush {
		t.Error("AllowPush did not survive")
	}
	if got.MaxTurnMinutes != 45 {
		t.Errorf("MaxTurnMinutes = %d, want 45", got.MaxTurnMinutes)
	}
	if len(got.ForbiddenPaths) != 2 || got.ForbiddenPaths[0] != ".env" {
		t.Errorf("ForbiddenPaths = %v, want [.env infra/]", got.ForbiddenPaths)
	}
}

// Saving twice must replace rather than fail on the primary key, because
// editing a policy is the common case.
func TestSavingAgainReplacesTheRules(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	first := Default()
	first.AllowPush = true
	if err := s.Set(ctx, "/repos/api", first); err != nil {
		t.Fatal(err)
	}

	second := Default()
	second.AllowPush = false
	if err := s.Set(ctx, "/repos/api", second); err != nil {
		t.Fatalf("saving a second time: %v", err)
	}

	got, err := s.For(ctx, "/repos/api")
	if err != nil {
		t.Fatal(err)
	}
	if got.AllowPush {
		t.Error("the second save did not take effect")
	}
}

// One project's rules must not answer for another's, which a missing WHERE
// clause would silently produce.
func TestProjectsHaveSeparatePolicies(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	loose := Default()
	loose.AllowPush = true
	if err := s.Set(ctx, "/repos/scratch", loose); err != nil {
		t.Fatal(err)
	}

	got, err := s.For(ctx, "/repos/production")
	if err != nil {
		t.Fatal(err)
	}
	if got.AllowPush {
		t.Error("a policy set on one project applied to another")
	}
}
```

- [ ] **Step 3: Run the test to verify it fails**

Run: `cd backend && go test ./internal/policy/ -run TestAnUnconfigured -v`
Expected: FAIL to build, with `undefined: NewStore` and `db.DB undefined`.

- [ ] **Step 4: Expose the database handle**

In `backend/internal/store/store.go`, add beside `Close`:

```go
// DB returns the underlying handle, for packages that own their own tables.
//
// Deliberately narrow in purpose: policy and evidence each own a table and
// their own SQL, and threading every one of their queries through this
// package would make it a junk drawer of unrelated methods. They still share
// one database and one migration history, which is what keeps a single file
// the whole of the Manager's state.
func (s *Store) DB() *sql.DB { return s.db }
```

- [ ] **Step 5: Write the policy store**

Create `backend/internal/policy/store.go`:

```go
package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Store reads and writes project policies.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

/**
 * For returns a project's rules, or the default when it has none.
 *
 * The default rather than an error, because "not configured" is the state
 * every project starts in and the caller's only sensible response would be to
 * apply the default anyway. Making that the store's job means one place
 * decides what unconfigured means.
 */
func (s *Store) For(ctx context.Context, projectPath string) (Policy, error) {
	var rules string
	err := s.db.QueryRowContext(ctx,
		`SELECT rules FROM project_policy WHERE project_path = ?`, projectPath).Scan(&rules)
	if err == sql.ErrNoRows {
		return Default(), nil
	}
	if err != nil {
		return Policy{}, fmt.Errorf("reading policy for %s: %w", projectPath, err)
	}

	// Start from the default so a policy stored before a field existed gets
	// that field's default rather than its zero value. Without this, adding
	// AllowWrite later would silently forbid writing on every configured
	// project.
	p := Default()
	if err := json.Unmarshal([]byte(rules), &p); err != nil {
		return Policy{}, fmt.Errorf("decoding policy for %s: %w", projectPath, err)
	}
	return p, nil
}

// Set writes a project's rules, replacing whatever was there.
func (s *Store) Set(ctx context.Context, projectPath string, p Policy) error {
	encoded, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encoding policy: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO project_policy (project_path, rules, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(project_path) DO UPDATE SET rules = excluded.rules, updated_at = excluded.updated_at`,
		projectPath, string(encoded), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("saving policy for %s: %w", projectPath, err)
	}
	return nil
}
```

- [ ] **Step 6: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/policy/ -v`
Expected: all ten tests PASS (six from Task 5, four here).

Run: `cd backend && go test ./internal/store/`
Expected: PASS. Migration 5 applies cleanly on a fresh database.

- [ ] **Step 7: Commit**

```bash
git add backend/internal/policy/store.go backend/internal/policy/store_test.go backend/internal/store/store.go
git commit -m "Remember each project's rules, and default the ones it has none for"
```

---

### Task 7: Policy over HTTP

**Files:**
- Create: `backend/internal/api/policy.go`
- Test: `backend/internal/api/policy_test.go`
- Modify: `backend/internal/api/server.go` (routes and the store accessor)

**Interfaces:**
- Consumes: `policy.Store`, `policy.Policy`, `policy.Default` from Tasks 5-6; `store.PermReadServer`, `store.PermManageProject`.
- Produces:
  - `GET /api/v1/policy?project=<abs path>` returning the policy JSON.
  - `PUT /api/v1/policy?project=<abs path>` taking the policy JSON and returning the saved value.
  - `func (s *Server) policies() *policy.Store` on `Server`.

- [ ] **Step 1: Write the failing test**

Create `backend/internal/api/policy_test.go`:

```go
package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/bhargava/jcode-manager/backend/internal/store"
)

func policyPath(project string) string {
	return "/api/v1/policy?project=" + url.QueryEscape(project)
}

// Reading a policy for a project nobody configured returns the default, so
// the settings dialog opens on real values rather than on empty checkboxes
// that would save a policy forbidding everything.
func TestReadingAnUnconfiguredPolicyReturnsTheDefault(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", policyPath("/repos/fresh"), token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("policy = %d, body %s", res.Code, res.Body.String())
	}

	var got struct {
		AllowWrite bool `json:"allowWrite"`
		AllowPush  bool `json:"allowPush"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatalf("policy body: %v", err)
	}
	if !got.AllowWrite {
		t.Error("the default policy forbids writing")
	}
	if got.AllowPush {
		t.Error("the default policy allows pushing")
	}
}

func TestPolicyCanBeSavedAndReadBack(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	body := `{"allowWrite":true,"allowCommit":true,"allowPush":true,"allowPullRequest":false,` +
		`"allowNetwork":true,"forbiddenPaths":[".env"],"maxTurnMinutes":30}`
	res := do(handler, "PUT", policyPath("/repos/api"), token, body)
	if res.Code != http.StatusOK {
		t.Fatalf("save = %d, body %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", policyPath("/repos/api"), token, "")
	var got struct {
		AllowPush      bool     `json:"allowPush"`
		ForbiddenPaths []string `json:"forbiddenPaths"`
		MaxTurnMinutes int      `json:"maxTurnMinutes"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatalf("policy body: %v", err)
	}
	if !got.AllowPush {
		t.Error("AllowPush did not survive the round trip")
	}
	if got.MaxTurnMinutes != 30 {
		t.Errorf("MaxTurnMinutes = %d, want 30", got.MaxTurnMinutes)
	}
	if len(got.ForbiddenPaths) != 1 || got.ForbiddenPaths[0] != ".env" {
		t.Errorf("ForbiddenPaths = %v, want [.env]", got.ForbiddenPaths)
	}
}

// A policy with no project is meaningless, and defaulting to "all projects"
// would let one careless call widen every project at once.
func TestPolicyRequiresAProject(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", "/api/v1/policy", token, "")
	if res.Code != http.StatusBadRequest {
		t.Errorf("policy with no project = %d, want 400", res.Code)
	}
}

// Loosening a policy is a privileged act: it is the control that decides
// whether an agent may push to someone's repository.
func TestChangingAPolicyNeedsPermission(t *testing.T) {
	server, handler := newTestServer(t)
	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "PUT", policyPath("/repos/api"), viewerToken, `{"allowPush":true}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer changing a policy = %d, want 403", res.Code)
	}
}

func TestPolicyRoutesRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	if res := do(handler, "GET", policyPath("/repos/api"), "", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated read = %d, want 401", res.Code)
	}
	if res := do(handler, "PUT", policyPath("/repos/api"), "", `{}`); res.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated write = %d, want 401", res.Code)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/api/ -run TestPolicy -v`
Expected: FAIL with 404s, because the routes do not exist.

- [ ] **Step 3: Write the handlers**

Create `backend/internal/api/policy.go`:

```go
package api

// Per-project autonomy policy, over HTTP.
//
// Keyed by the project's absolute path rather than by an id, because the
// thing that needs to find a policy is an agent operation, and all an
// operation carries is a working directory.

import (
	"net/http"
	"strings"

	"github.com/bhargava/jcode-manager/backend/internal/policy"
	"github.com/bhargava/jcode-manager/backend/internal/sessions"
)

// project reads and validates the project parameter, replying and returning
// false when it is missing.
//
// Required rather than defaulted: a policy call with no project would have to
// mean "all of them", and one careless request would then widen every project
// at once.
func (s *Server) project(w http.ResponseWriter, r *http.Request) (string, bool) {
	path := strings.TrimSpace(r.URL.Query().Get("project"))
	if path == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A project path is required.", nil)
		return "", false
	}
	return path, true
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	path, ok := s.project(w, r)
	if !ok {
		return
	}
	p, err := s.policies().For(r.Context(), path)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
			"Could not read this project's policy.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleSetPolicy(w http.ResponseWriter, r *http.Request) {
	path, ok := s.project(w, r)
	if !ok {
		return
	}

	// Decoded onto the default, so a body that omits a field gets that
	// field's default rather than its zero value. Omitting allowWrite must
	// not silently forbid writing.
	p := policy.Default()
	if !s.decode(w, r, &p) {
		return
	}

	if err := s.policies().Set(r.Context(), path, p); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
			"Could not save this project's policy.", err)
		return
	}
	// The saved value is returned so the caller updates its cache from this
	// reply instead of refetching.
	s.writeJSON(w, http.StatusOK, p)
}
```

- [ ] **Step 4: Wire the store and the routes**

In `backend/internal/api/server.go`, add the import:

```go
	"github.com/bhargava/jcode-manager/backend/internal/policy"
```

Add to the `Server` struct, after the registry fields:

```go
	policyOnce  sync.Once
	policyStore *policy.Store
```

Add the accessor beside `registry()`:

```go
// policies returns the project policy store, built on first use.
func (s *Server) policies() *policy.Store {
	s.policyOnce.Do(func() {
		s.policyStore = policy.NewStore(s.Store.DB())
	})
	return s.policyStore
}
```

In `Routes`, add beside the other project routes:

```go
	mux.HandleFunc("GET /api/v1/policy", authed(store.PermReadServer, s.handleGetPolicy))
	// Loosening a policy decides whether an agent may push to a repository, so
	// it sits with the other project-management permissions rather than with
	// ordinary reads.
	mux.HandleFunc("PUT /api/v1/policy", authed(store.PermManageProject, s.handleSetPolicy))
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/api/ -run TestPolicy -v`
Expected: all five tests PASS.

Run: `cd backend && go test ./... && go test -race ./internal/api/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add backend/internal/api/policy.go backend/internal/api/policy_test.go backend/internal/api/server.go
git commit -m "Read and set a project's policy over the API, gated on managing projects"
```

---

### Task 8: Evidence — the domain and its storage

Evidence is what a turn produced, kept so an outcome can be reviewed without reading the whole transcript. Phase 3's acceptance gate is made against it; a standalone Manager wants it because "what did the agent actually change" is the question every session ends on.

**Files:**
- Create: `backend/internal/evidence/evidence.go`
- Create: `backend/internal/evidence/store.go`
- Test: `backend/internal/evidence/evidence_test.go`
- Test: `backend/internal/evidence/store_test.go`
- Modify: `backend/internal/store/store.go` (append migration 6)

**Interfaces:**
- Consumes: `store.Open` and the new `(*store.Store).DB()` from Task 6.
- Produces:
  - `type Record struct { ID int64; SessionID, Kind, Summary, Body string; CreatedAt time.Time }` with `Kind` one of `"diff"`, `"command"`, `"test"`, `"link"`, `"note"`.
  - `const MaxBodyBytes = 64 * 1024`
  - `func Validate(r Record) error`
  - `func Truncate(body string) string`
  - `type Store struct { db *sql.DB }`, `func NewStore(db *sql.DB) *Store`
  - `func (s *Store) Add(ctx context.Context, r Record) (Record, error)`
  - `func (s *Store) ForSession(ctx context.Context, sessionID string) ([]Record, error)`

- [ ] **Step 1: Write the failing domain test**

Create `backend/internal/evidence/evidence_test.go`:

```go
package evidence

import (
	"strings"
	"testing"
)

// A record with no session is unreachable: nothing lists evidence except by
// session, so an empty id writes a row nobody can ever read.
func TestARecordNeedsASession(t *testing.T) {
	err := Validate(Record{Kind: "note", Summary: "did a thing"})
	if err == nil {
		t.Error("a record with no session was accepted")
	}
}

// The kind decides how the UI renders it, so an unknown kind renders as
// nothing at all.
func TestUnknownKindsAreRejected(t *testing.T) {
	err := Validate(Record{SessionID: "s1", Kind: "screenshot", Summary: "a picture"})
	if err == nil {
		t.Error("an unknown evidence kind was accepted")
	}
}

// The summary is the line shown in the list. Without one the row is blank and
// the only way to see what happened is to open it.
func TestASummaryIsRequired(t *testing.T) {
	err := Validate(Record{SessionID: "s1", Kind: "diff", Body: "--- a/x\n+++ b/x"})
	if err == nil {
		t.Error("a record with no summary was accepted")
	}
}

func TestAValidRecordPasses(t *testing.T) {
	err := Validate(Record{SessionID: "s1", Kind: "diff", Summary: "3 files changed"})
	if err != nil {
		t.Errorf("a valid record was rejected: %v", err)
	}
}

// A diff or a test log can be enormous, and the database is one file on
// someone's laptop. Truncating with a visible marker beats either storing
// megabytes per turn or dropping the evidence entirely.
func TestOversizedBodiesAreTruncatedVisibly(t *testing.T) {
	body := strings.Repeat("x", MaxBodyBytes+5000)

	got := Truncate(body)

	if len(got) > MaxBodyBytes+200 {
		t.Errorf("truncated body is %d bytes, want about %d", len(got), MaxBodyBytes)
	}
	if !strings.Contains(got, "truncated") {
		t.Error("the truncation is silent; a reader would think this was the whole thing")
	}
}

// Anything within the bound is stored exactly, so a small diff is not
// disturbed by a rule meant for a large one.
func TestSmallBodiesAreUntouched(t *testing.T) {
	body := "--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new\n"

	if got := Truncate(body); got != body {
		t.Error("a small body was modified")
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `cd backend && go test ./internal/evidence/ -v`
Expected: FAIL to build, with `undefined: Validate`, `undefined: Record`, `undefined: MaxBodyBytes`.

- [ ] **Step 3: Write the domain**

Create `backend/internal/evidence/evidence.go`:

```go
// Package evidence is what an agent turn produced.
//
// A transcript says what the agent said. Evidence says what it did: the diff,
// the command it ran, the test output, the branch it pushed. The two are
// different questions, and answering the second by reading the first is why
// reviewing agent work is slow.
//
// This exists in the standalone product because "what changed" is the question
// every session ends on. Phase 3's acceptance gate in Equal Work Core is made
// against these records, but nothing here knows or cares whether that exists.
package evidence

import (
	"fmt"
	"time"
)

// MaxBodyBytes bounds one record's body.
//
// The database is a single file on someone's machine, and an unbounded diff
// or test log would grow it without limit for the sake of content nobody
// reads past the first screen. 64KB holds a large real diff.
const MaxBodyBytes = 64 * 1024

// Record is one piece of evidence.
type Record struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId"`
	// Kind is "diff", "command", "test", "link", or "note". It decides how the
	// body is rendered, so an unrecognised one would display as nothing.
	Kind string `json:"kind"`
	// Summary is the line shown in the list, e.g. "3 files changed".
	Summary string `json:"summary"`
	// Body is the full content, truncated to MaxBodyBytes.
	Body      string    `json:"body,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

var validKinds = map[string]bool{
	"diff":    true,
	"command": true,
	"test":    true,
	"link":    true,
	"note":    true,
}

// Validate reports why a record cannot be stored, or nil.
func Validate(r Record) error {
	if r.SessionID == "" {
		// Evidence is only ever listed by session, so a record without one
		// could be written and never read again.
		return fmt.Errorf("evidence needs a session id")
	}
	if !validKinds[r.Kind] {
		return fmt.Errorf("%q is not an evidence kind", r.Kind)
	}
	if r.Summary == "" {
		return fmt.Errorf("evidence needs a summary; it is the only line the list shows")
	}
	return nil
}

/**
 * Truncate bounds a body, saying so where it cut.
 *
 * The marker matters more than the bound. Silently storing the first 64KB of a
 * diff produces a record that looks complete and is not, and someone accepting
 * an outcome from it would be reviewing a fragment they believed was the whole.
 */
func Truncate(body string) string {
	if len(body) <= MaxBodyBytes {
		return body
	}
	return body[:MaxBodyBytes] + fmt.Sprintf(
		"\n\n[truncated: %d bytes of %d shown]", MaxBodyBytes, len(body))
}
```

- [ ] **Step 4: Run the domain test to verify it passes**

Run: `cd backend && go test ./internal/evidence/ -v`
Expected: all six tests PASS.

- [ ] **Step 5: Add the migration**

In `backend/internal/store/store.go`, append after the `version: 5` entry:

```go
	{
		version: 6,
		name:    "evidence",
		stmts: []string{
			// What each turn produced, per session. Not a foreign key to
			// anything: a jcode session id belongs to jcode, and this table
			// must be writable for a session whose row this database has never
			// seen.
			`CREATE TABLE IF NOT EXISTS evidence (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				session_id TEXT NOT NULL,
				kind TEXT NOT NULL,
				summary TEXT NOT NULL,
				body TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			// The only query is "everything for this session, newest first".
			`CREATE INDEX IF NOT EXISTS evidence_by_session
				ON evidence (session_id, id DESC)`,
		},
	},
```

- [ ] **Step 6: Write the failing store test**

Create `backend/internal/evidence/store_test.go`:

```go
package evidence

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/jcode-manager/backend/internal/store"
)

func testStore(t *testing.T) *Store {
	t.Helper()

	dir, err := os.MkdirTemp("", "work-manager-evidence-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	db, err := store.Open(filepath.Join(dir, "evidence.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewStore(db.DB())
}

func TestEvidenceIsStoredAndListedNewestFirst(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	if _, err := s.Add(ctx, Record{SessionID: "s1", Kind: "command", Summary: "go test ./..."}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, Record{SessionID: "s1", Kind: "diff", Summary: "3 files changed"}); err != nil {
		t.Fatal(err)
	}

	listed, err := s.ForSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed %d records, want 2", len(listed))
	}
	// Newest first: the last thing an agent did is what a reviewer opens on.
	if listed[0].Summary != "3 files changed" {
		t.Errorf("first record = %q, want the newest", listed[0].Summary)
	}
}

// One session's evidence must not appear under another's, which is the
// failure a missing WHERE clause produces and which no single-session test
// can see.
func TestEvidenceIsScopedToItsSession(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	if _, err := s.Add(ctx, Record{SessionID: "s1", Kind: "note", Summary: "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, Record{SessionID: "s2", Kind: "note", Summary: "two"}); err != nil {
		t.Fatal(err)
	}

	listed, err := s.ForSession(ctx, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Summary != "two" {
		t.Errorf("s2's evidence = %v, want only its own", listed)
	}
}

// An invalid record is refused at the store, not only at the API, so a caller
// that skips the handler cannot write an unreadable row.
func TestTheStoreRefusesAnInvalidRecord(t *testing.T) {
	s := testStore(t)

	if _, err := s.Add(context.Background(), Record{SessionID: "s1", Kind: "diff"}); err == nil {
		t.Error("a record with no summary was stored")
	}
}

// The bound is applied on the way in, so an oversized body cannot reach the
// database by way of a caller that forgot to truncate.
func TestOversizedBodiesAreBoundedOnWrite(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	huge := strings.Repeat("x", MaxBodyBytes+10000)
	if _, err := s.Add(ctx, Record{SessionID: "s1", Kind: "diff", Summary: "huge", Body: huge}); err != nil {
		t.Fatal(err)
	}

	listed, err := s.ForSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed[0].Body) > MaxBodyBytes+200 {
		t.Errorf("stored body is %d bytes; it was not bounded on write", len(listed[0].Body))
	}
}

// A session with nothing recorded returns an empty list, not an error: it is
// the state every session starts in.
func TestASessionWithNoEvidenceListsEmpty(t *testing.T) {
	s := testStore(t)

	listed, err := s.ForSession(context.Background(), "never-used")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Errorf("listed %d records for a fresh session", len(listed))
	}
}
```

- [ ] **Step 7: Run it to verify it fails**

Run: `cd backend && go test ./internal/evidence/ -run TestEvidenceIsStored -v`
Expected: FAIL to build, with `undefined: NewStore`.

- [ ] **Step 8: Write the store**

Create `backend/internal/evidence/store.go`:

```go
package evidence

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Store persists evidence records.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

/**
 * Add stores one record, validating and bounding it first.
 *
 * Both checks are here rather than only in the handler, because the handler is
 * not the only caller: a turn's completion writes evidence directly, and a
 * rule enforced at one entrance is not a rule.
 */
func (s *Store) Add(ctx context.Context, r Record) (Record, error) {
	if err := Validate(r); err != nil {
		return Record{}, err
	}
	r.Body = Truncate(r.Body)
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}

	result, err := s.db.ExecContext(ctx,
		`INSERT INTO evidence (session_id, kind, summary, body, created_at) VALUES (?, ?, ?, ?, ?)`,
		r.SessionID, r.Kind, r.Summary, r.Body, r.CreatedAt.Format(time.RFC3339))
	if err != nil {
		return Record{}, fmt.Errorf("storing evidence for %s: %w", r.SessionID, err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Record{}, fmt.Errorf("reading the stored evidence id: %w", err)
	}
	r.ID = id
	return r, nil
}

// ForSession returns a session's evidence, newest first.
func (s *Store) ForSession(ctx context.Context, sessionID string) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, session_id, kind, summary, body, created_at
		 FROM evidence WHERE session_id = ? ORDER BY id DESC`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("listing evidence for %s: %w", sessionID, err)
	}
	defer rows.Close()

	// Non-nil so an empty result encodes as [] rather than null, which a
	// browser would have to special-case before iterating.
	out := []Record{}
	for rows.Next() {
		var r Record
		var created string
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Kind, &r.Summary, &r.Body, &created); err != nil {
			return nil, fmt.Errorf("reading an evidence row: %w", err)
		}
		if parsed, err := time.Parse(time.RFC3339, created); err == nil {
			r.CreatedAt = parsed
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
```

- [ ] **Step 9: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/evidence/ -v`
Expected: all eleven tests PASS.

Run: `cd backend && go test ./internal/store/`
Expected: PASS. Migration 6 applies cleanly.

- [ ] **Step 10: Commit**

```bash
git add backend/internal/evidence/ backend/internal/store/store.go
git commit -m "Keep what a turn produced, bounded and readable per session"
```

---

### Task 9: Evidence over HTTP

**Files:**
- Create: `backend/internal/api/evidence.go`
- Test: `backend/internal/api/evidence_test.go`
- Modify: `backend/internal/api/server.go` (routes and store accessor)

**Interfaces:**
- Consumes: `evidence.Store`, `evidence.Record` from Task 8; `store.PermReadSession`, `store.PermSendMessage`.
- Produces:
  - `GET /api/v1/sessions/{id}/evidence` returning `{"evidence": [...]}`.
  - `POST /api/v1/sessions/{id}/evidence` taking `{kind, summary, body}` and returning the stored record.
  - `func (s *Server) evidence() *evidence.Store` on `Server`.

- [ ] **Step 1: Write the failing test**

Create `backend/internal/api/evidence_test.go`:

```go
package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bhargava/jcode-manager/backend/internal/store"
)

func TestEvidenceCanBeRecordedAndRead(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	const id = "session_spider_evidence"
	body := `{"kind":"diff","summary":"3 files changed","body":"--- a/x\n+++ b/x\n"}`
	res := do(handler, "POST", "/api/v1/sessions/"+id+"/evidence", token, body)
	if res.Code != http.StatusCreated {
		t.Fatalf("record = %d, body %s", res.Code, res.Body.String())
	}

	res = do(handler, "GET", "/api/v1/sessions/"+id+"/evidence", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d, body %s", res.Code, res.Body.String())
	}
	var listed struct {
		Evidence []struct {
			Kind    string `json:"kind"`
			Summary string `json:"summary"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatalf("evidence body: %v", err)
	}
	if len(listed.Evidence) != 1 {
		t.Fatalf("listed %d records, want 1", len(listed.Evidence))
	}
	if listed.Evidence[0].Summary != "3 files changed" {
		t.Errorf("summary = %q", listed.Evidence[0].Summary)
	}
}

// An unrecognised kind is refused with a 400 rather than stored, because the
// kind decides how the body renders and an unknown one displays as nothing.
func TestAnUnknownEvidenceKindIsRefused(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "POST", "/api/v1/sessions/s1/evidence", token,
		`{"kind":"screenshot","summary":"a picture"}`)
	if res.Code != http.StatusBadRequest {
		t.Errorf("unknown kind = %d, want 400", res.Code)
	}
}

// A session with no evidence answers with an empty list rather than a 404: it
// is the state every session starts in, and a 404 would make the panel look
// broken on a healthy session.
func TestAFreshSessionHasEmptyEvidence(t *testing.T) {
	server, handler := newTestServer(t)
	_, token, err := server.Store.CreateUser(t.Context(), "admin", store.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	res := do(handler, "GET", "/api/v1/sessions/fresh/evidence", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d, body %s", res.Code, res.Body.String())
	}
	var listed struct {
		Evidence []json.RawMessage `json:"evidence"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &listed); err != nil {
		t.Fatalf("evidence body: %v", err)
	}
	if len(listed.Evidence) != 0 {
		t.Errorf("a fresh session listed %d records", len(listed.Evidence))
	}
}

// Reading is a session read; writing evidence is claiming an agent did
// something, which is the same trust level as driving one.
func TestEvidenceRoutesAreGated(t *testing.T) {
	server, handler := newTestServer(t)
	_, viewerToken, err := server.Store.CreateUser(t.Context(), "viewer", store.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}

	if res := do(handler, "GET", "/api/v1/sessions/s1/evidence", viewerToken, ""); res.Code != http.StatusOK {
		t.Errorf("viewer reading evidence = %d, want 200", res.Code)
	}
	res := do(handler, "POST", "/api/v1/sessions/s1/evidence", viewerToken,
		`{"kind":"note","summary":"x"}`)
	if res.Code != http.StatusForbidden {
		t.Errorf("viewer writing evidence = %d, want 403", res.Code)
	}
}

func TestEvidenceRoutesRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	if res := do(handler, "GET", "/api/v1/sessions/s1/evidence", "", ""); res.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated read = %d, want 401", res.Code)
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `cd backend && go test ./internal/api/ -run TestEvidence -v`
Expected: FAIL with 404s.

- [ ] **Step 3: Write the handlers**

Create `backend/internal/api/evidence.go`:

```go
package api

// Evidence, over HTTP.
//
// Addressed under a session because that is the only way it is ever read: the
// question is always "what did THIS agent produce". A top-level evidence
// collection would need a filter on every call and answer no question anyone
// asks.

import (
	"errors"
	"net/http"

	"github.com/bhargava/jcode-manager/backend/internal/evidence"
	"github.com/bhargava/jcode-manager/backend/internal/sessions"
)

func (s *Server) handleListEvidence(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	records, err := s.evidence().ForSession(r.Context(), id)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
			"Could not read this session's evidence.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"evidence": records})
}

func (s *Server) handleRecordEvidence(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
		Body    string `json:"body"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	stored, err := s.evidence().Add(r.Context(), evidence.Record{
		SessionID: id,
		Kind:      body.Kind,
		Summary:   body.Summary,
		Body:      body.Body,
	})
	if err != nil {
		// The store's validation errors are about the request, not about the
		// server: an unknown kind or a missing summary is a 400, and reporting
		// it as a 500 would send someone looking at logs for their own typo.
		var invalid *evidence.InvalidError
		if errors.As(err, &invalid) {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, invalid.Error(), err)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
			"Could not record this evidence.", err)
		return
	}
	s.writeJSON(w, http.StatusCreated, stored)
}
```

- [ ] **Step 4: Give validation failures a distinguishable type**

The handler above needs to tell a bad request from a broken database. In `backend/internal/evidence/evidence.go`, add above `Validate`:

```go
// InvalidError is a record the caller got wrong, as opposed to a storage
// failure. The two need different HTTP statuses, and a caller cannot tell
// them apart from an untyped error without matching on message text.
type InvalidError struct {
	Reason string
}

func (e *InvalidError) Error() string { return e.Reason }
```

Then change `Validate`'s three returns to use it:

```go
func Validate(r Record) error {
	if r.SessionID == "" {
		return &InvalidError{Reason: "evidence needs a session id"}
	}
	if !validKinds[r.Kind] {
		return &InvalidError{Reason: fmt.Sprintf("%q is not an evidence kind", r.Kind)}
	}
	if r.Summary == "" {
		return &InvalidError{Reason: "evidence needs a summary; it is the only line the list shows"}
	}
	return nil
}
```

- [ ] **Step 5: Wire the store and the routes**

In `backend/internal/api/server.go`, add the import:

```go
	"github.com/bhargava/jcode-manager/backend/internal/evidence"
```

Add to the `Server` struct:

```go
	evidenceOnce  sync.Once
	evidenceStore *evidence.Store
```

Add the accessor:

```go
// evidence returns the evidence store, built on first use.
func (s *Server) evidence() *evidence.Store {
	s.evidenceOnce.Do(func() {
		s.evidenceStore = evidence.NewStore(s.Store.DB())
	})
	return s.evidenceStore
}
```

In `Routes`, add beside the other session routes:

```go
	mux.HandleFunc("GET /api/v1/sessions/{id}/evidence", authed(store.PermReadSession, s.handleListEvidence))
	// Writing evidence claims an agent did something, which is the same trust
	// level as driving one.
	mux.HandleFunc("POST /api/v1/sessions/{id}/evidence", authed(store.PermSendMessage, s.handleRecordEvidence))
```

- [ ] **Step 6: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/evidence/ ./internal/api/ -v -run 'Evidence'`
Expected: all evidence tests PASS, in both packages.

Run: `cd backend && go test ./... && go test -race ./...`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add backend/internal/api/evidence.go backend/internal/api/evidence_test.go backend/internal/api/server.go backend/internal/evidence/evidence.go
git commit -m "Record and read a session's evidence, refusing kinds nothing can render"
```

---

### Task 10: The frontend reads the runtime catalogue

**Files:**
- Create: `web/src/lib/runtimes.ts`
- Test: `web/src/lib/runtimes.test.ts`
- Modify: `web/src/lib/api.ts` (add one member to the exported `api` object)
- Modify: `web/src/App.tsx:1619` (the hardcoded `value: 'claude-code'` in `CreateSessionModal`)

**Interfaces:**
- Consumes: `GET /api/v1/runtimes` from Task 3; the `request<T>(path, init)` helper in `web/src/lib/api.ts:502`, which already prefixes `/api/v1` and attaches the bearer token.
- Produces:
  - `export interface RuntimeOption { id: string; label: string; available: boolean; version?: string }`
  - `export function selectableRuntimes(all: RuntimeOption[]): RuntimeOption[]`
  - `api.runtimes(): Promise<{ runtimes: RuntimeOption[] }>` on the existing `api` object.

- [ ] **Step 1: Write the failing test**

Create `web/src/lib/runtimes.test.ts`:

```ts
import { describe, expect, it } from 'vitest';
import { selectableRuntimes, type RuntimeOption } from './runtimes';

const all: RuntimeOption[] = [
  { id: 'jcode', label: 'jcode', available: true },
  { id: 'claude-code', label: 'Claude Code', available: false },
];

describe('selectableRuntimes', () => {
  // Offering a runtime whose CLI is missing produces a session that fails on
  // its first turn, which is worse than not offering it.
  it('offers only the runtimes this machine can actually run', () => {
    const offered = selectableRuntimes(all);

    expect(offered.map((r) => r.id)).toEqual(['jcode']);
  });

  it('offers every available runtime', () => {
    const offered = selectableRuntimes([
      { id: 'jcode', label: 'jcode', available: true },
      { id: 'claude-code', label: 'Claude Code', available: true },
    ]);

    expect(offered.map((r) => r.id)).toEqual(['jcode', 'claude-code']);
  });

  // An empty catalogue must not throw. The API can answer before anything is
  // installed, and a crash on the New Session dialog would be worse than an
  // empty picker.
  it('survives an empty catalogue', () => {
    expect(selectableRuntimes([])).toEqual([]);
  });
});
```

- [ ] **Step 2: Run it to verify it fails**

Run: `cd web && pnpm test src/lib/runtimes.test.ts`
Expected: FAIL, unable to resolve `./runtimes`.

- [ ] **Step 3: Write the module**

Create `web/src/lib/runtimes.ts`:

```ts
// The runtime catalogue, fetched rather than hardcoded.
//
// The New Session dialog used to name its options in JSX, which meant the set
// of runtimes existed in two places: here and in the backend. A runtime added
// to the server was invisible until the frontend was rebuilt and shipped.

export interface RuntimeOption {
  id: string;
  label: string;
  /** Whether this machine can actually run it. */
  available: boolean;
  version?: string;
}

/**
 * The runtimes worth offering in the picker.
 *
 * Unavailable ones are filtered here rather than server-side, because the
 * catalogue itself must still list them: a settings screen wants to say
 * "Claude Code is not installed", which it cannot do if the API omitted it.
 */
export function selectableRuntimes(all: RuntimeOption[]): RuntimeOption[] {
  return all.filter((runtime) => runtime.available);
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `cd web && pnpm test src/lib/runtimes.test.ts`
Expected: all three tests PASS.

- [ ] **Step 5: Add the fetch to the existing API object**

The client is one exported object of methods over a shared `request<T>` helper (`web/src/lib/api.ts:502`), which already prefixes `/api/v1` and attaches the bearer token. A second fetch path in `runtimes.ts` would bypass the 401 handling that helper owns, so the call belongs on the object with every other one.

In `web/src/lib/api.ts`, add the import at the top:

```ts
import type { RuntimeOption } from './runtimes';
```

Then add a member to the exported `api` object, beside `health`:

```ts
  /**
   * The agent runtimes this Manager can drive.
   *
   * Includes ones that are not installed here, so a settings screen can say
   * which are missing rather than silently omitting them; the picker filters
   * with selectableRuntimes.
   */
  runtimes: () => request<{ runtimes: RuntimeOption[] }>('/runtimes'),
```

- [ ] **Step 6: Verify the whole frontend still builds and passes**

Run: `cd web && pnpm typecheck && pnpm test`
Expected: typecheck clean, all tests PASS.

- [ ] **Step 7: Commit**

```bash
git add web/src/lib/runtimes.ts web/src/lib/runtimes.test.ts web/src/lib/api.ts
git commit -m "Fetch the runtime catalogue instead of naming runtimes in JSX"
```

---

### Task 11: Real-browser check for the new surfaces

jsdom does no layout, so it cannot see whether the policy dialog is reachable or whether the evidence list renders. This follows the repository's existing pattern of a Node script driving headless Chromium against a running Manager.

**Files:**
- Create: `web/scripts/policy-evidence-check.mjs`
- Modify: `docs/TESTING.md` (register the check in the layers table)

**Interfaces:**
- Consumes: a running Manager on `http://127.0.0.1:7777` and the routes from Tasks 3, 7, and 9.
- Produces: an executable check that exits non-zero on failure, matching the convention in `web/scripts/browser-check.mjs`.

- [ ] **Step 1: Read the existing check's structure so this one matches it**

Run: `cd web && sed -n '1,60p' scripts/auth-check.mjs`

Use the same CDP connection helper, the same `check(ok, label, detail)` reporting, and the same non-zero exit. Do not invent a second style.

- [ ] **Step 2: Write the check**

Create `web/scripts/policy-evidence-check.mjs`:

```js
#!/usr/bin/env node
// Policy and evidence, through the real HTTP API of a running Manager.
//
// Deliberately API-level rather than DOM-level. The jsdom suite already covers
// the components, and what these two features can get wrong is not layout: it
// is a policy that saves and does not persist, or evidence that lists another
// session's records. Both are invisible to a component test because neither
// crosses the HTTP boundary.
//
// Usage:
//   1. start the Manager:  scripts/serve.sh
//   2. WM_TOKEN=<token> node web/scripts/policy-evidence-check.mjs

const BASE = process.env.WM_URL ?? 'http://127.0.0.1:7777';
const TOKEN = process.env.WM_TOKEN;

if (!TOKEN) {
  console.error('WM_TOKEN is required: sign in and pass the bearer token.');
  process.exit(2);
}

let failures = 0;
const check = (ok, label, detail = '') => {
  if (!ok) failures += 1;
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${label}${detail ? `  | ${detail}` : ''}`);
};

const call = async (method, path, body) => {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${TOKEN}`,
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  });
  const text = await res.text();
  let parsed = null;
  try {
    parsed = text ? JSON.parse(text) : null;
  } catch {
    // A non-JSON body is itself the finding; leave parsed null and let the
    // caller's assertion fail with the status.
  }
  return { status: res.status, body: parsed, text };
};

try {
  const project = `/tmp/work-manager-check-${Date.now()}`;
  const session = `check-session-${Date.now()}`;

  const runtimes = await call('GET', '/api/v1/runtimes');
  check(runtimes.status === 200, 'the runtime catalogue is served', `status ${runtimes.status}`);
  const ids = (runtimes.body?.runtimes ?? []).map((r) => r.id);
  check(ids.includes('jcode') && ids.includes('claude-code'),
    'both runtimes are listed', ids.join(', '));

  const fresh = await call('GET', `/api/v1/policy?project=${encodeURIComponent(project)}`);
  check(fresh.status === 200, 'an unconfigured project has a policy', `status ${fresh.status}`);
  check(fresh.body?.allowWrite === true, 'the default allows writing');
  check(fresh.body?.allowPush === false, 'the default withholds pushing');

  const saved = await call('PUT', `/api/v1/policy?project=${encodeURIComponent(project)}`, {
    allowWrite: true,
    allowCommit: true,
    allowPush: true,
    allowPullRequest: false,
    allowNetwork: true,
    forbiddenPaths: ['.env'],
    maxTurnMinutes: 30,
  });
  check(saved.status === 200, 'a policy saves', `status ${saved.status}`);

  const reread = await call('GET', `/api/v1/policy?project=${encodeURIComponent(project)}`);
  check(reread.body?.allowPush === true, 'the saved policy persisted across the request');
  check(reread.body?.maxTurnMinutes === 30, 'the turn bound persisted',
    `got ${reread.body?.maxTurnMinutes}`);

  const recorded = await call('POST', `/api/v1/sessions/${session}/evidence`, {
    kind: 'diff',
    summary: '3 files changed',
    body: '--- a/x\n+++ b/x\n',
  });
  check(recorded.status === 201, 'evidence records', `status ${recorded.status}`);

  const rejected = await call('POST', `/api/v1/sessions/${session}/evidence`, {
    kind: 'screenshot',
    summary: 'a picture',
  });
  check(rejected.status === 400, 'an unknown evidence kind is refused',
    `status ${rejected.status}`);

  const listed = await call('GET', `/api/v1/sessions/${session}/evidence`);
  check(listed.status === 200, 'evidence lists', `status ${listed.status}`);
  check((listed.body?.evidence ?? []).length === 1,
    'exactly the recorded evidence comes back',
    `${(listed.body?.evidence ?? []).length} records`);

  const other = await call('GET', `/api/v1/sessions/${session}-other/evidence`);
  check((other.body?.evidence ?? []).length === 0,
    'one session cannot see another session evidence',
    `${(other.body?.evidence ?? []).length} records`);
} catch (err) {
  console.log(`EXCEPTION: ${err.message}`);
  failures += 1;
}

console.log(`\n${failures === 0 ? 'RESULT: ALL CHECKS PASSED' : `RESULT: ${failures} FAILED`}`);
process.exit(failures === 0 ? 0 : 1);
```

- [ ] **Step 3: Run it against a real Manager**

```bash
cd /Users/bhargava/Data/Projects/jcode-manager
scripts/serve.sh
# sign in at http://127.0.0.1:7777, copy the bearer token from the browser
WM_TOKEN=<token> node web/scripts/policy-evidence-check.mjs
```

Expected: `RESULT: ALL CHECKS PASSED`, with 12 PASS lines.

- [ ] **Step 4: Register it in the testing docs**

In `docs/TESTING.md`, add a row to the layers table after the `session-fields-check.mjs` row:

```markdown
| `node scripts/policy-evidence-check.mjs` | no | Policy persists across requests and evidence is scoped to its session — both cross the HTTP boundary, which neither the Go tests nor the jsdom suite do |
```

- [ ] **Step 5: Commit**

```bash
git add web/scripts/policy-evidence-check.mjs docs/TESTING.md
git commit -m "Check policy and evidence across the HTTP boundary neither suite crosses"
```

---

### Task 12: Document the Phase 1 product

**Files:**
- Modify: `README.md` (a section on policy and evidence)
- Modify: `docs/STATUS.md` (what Phase 1 added)
- Modify: `docs/API.md` (the five new routes)

**Interfaces:**
- Consumes: everything built in Tasks 1-11.
- Produces: no code interface.

- [ ] **Step 1: Document the API surface**

In `docs/API.md`, add:

```markdown
## Runtimes

`GET /api/v1/runtimes` — the catalogue. Requires `READ_SERVER`.

```json
{"runtimes":[
  {"id":"jcode","label":"jcode","available":true,
   "capabilities":{"steer":true,"queue":true,"compact":true,"clear":true,
                   "insights":true,"interrupt":true,"resume":true}},
  {"id":"claude-code","label":"Claude Code","available":false,
   "capabilities":{"steer":false,"queue":false,"compact":false,"clear":false,
                   "insights":false,"interrupt":true,"resume":true}}
]}
```

Unavailable runtimes are listed. A settings screen needs to say "Claude Code
is not installed", which it cannot do if the API omitted it; the picker
filters them out itself.

## Policy

`GET /api/v1/policy?project=<absolute path>` — requires `READ_SERVER`.
`PUT /api/v1/policy?project=<absolute path>` — requires `MANAGE_PROJECT`.

```json
{"allowWrite":true,"allowCommit":true,"allowPush":false,
 "allowPullRequest":false,"allowNetwork":true,
 "forbiddenPaths":[".env","infra/"],"maxTurnMinutes":30}
```

A project with no stored policy returns the default rather than a 404: every
project starts unconfigured, and the caller's only sensible response would be
to apply the default anyway.

`project` is required. Defaulting it would have to mean "all projects", so one
careless call could widen every project at once.

A `PUT` body that omits a field gets that field's default, not its zero value.
Omitting `allowWrite` must not silently forbid writing.

## Evidence

`GET /api/v1/sessions/{id}/evidence` — requires `READ_SESSION`.
`POST /api/v1/sessions/{id}/evidence` — requires `SEND_MESSAGE`.

```json
{"kind":"diff","summary":"3 files changed","body":"--- a/x\n+++ b/x\n"}
```

`kind` is one of `diff`, `command`, `test`, `link`, `note`. An unknown kind is
a 400: the kind decides how the body renders, so an unrecognised one would
display as nothing.

Bodies over 64KB are truncated with a visible marker. Silently storing the
first 64KB of a diff produces a record that looks complete and is not.
```

- [ ] **Step 2: Record what Phase 1 delivered**

In `docs/STATUS.md`, add after the "Verified working" section:

```markdown
## Phase 1 as the open-source foundation

The product is Work Manager, and the rename is the smallest part of it.

- **A runtime registry** (`internal/runtimes`). The set of runtimes is a list
  that can be served, not a pattern spread across handlers. `GET
  /api/v1/runtimes` is what the New Session dialog reads, so adding a runtime
  no longer requires a frontend release.
- **One ownership question.** `runtimeFor(id)` replaced `isClaudeSession` as
  the thing shared handlers ask, with jcode as the default because the harness
  owns ids this process never minted.
- **Autonomy policy** (`internal/policy`). Per project: write, commit, push,
  open a pull request, reach the network, plus forbidden paths and a turn
  bound. Writing and committing default on; pushing and pull requests default
  off. An operation the policy has no rule for is refused.
- **Evidence** (`internal/evidence`). What a turn produced, per session,
  bounded at 64KB with a visible truncation marker.

None of it requires Equal Work Core, and that is the point: the Manager is a
complete product on its own, and the control plane is an upgrade rather than a
dependency.
```

- [ ] **Step 3: Verify everything together**

Run:

```bash
cd backend && go build ./... && go test ./... && go test -race ./...
cd ../web && pnpm typecheck && pnpm test
```

Expected: all green.

- [ ] **Step 4: Commit**

```bash
git add README.md docs/STATUS.md docs/API.md
git commit -m "Write down what Phase 1 added and why none of it needs a control plane"
```

---

## Self-Review

**Spec coverage.** The spec's Phase 1 is: "Rename and provider-neutral abstraction over Jcode and Claude Code, standalone console, project and workspace management, evidence capture, autonomy policies, and clean packaging with docs."

| Spec item | Tasks |
|---|---|
| Rename | 1 |
| Provider-neutral abstraction | 2, 3, 4, 10 |
| Standalone console | Already exists; Task 10 keeps it working, Task 1 keeps its name honest |
| Evidence capture | 8, 9, 11 |
| Autonomy policies | 5, 6, 7, 11 |
| Docs | 1 (ADR 8), 5 (ADR 9), 11, 12 |
| "Fully useful with no Core" | Global constraint; no task adds a Core dependency |

**Project and workspace management** is the one Phase 1 item this plan does not build: projects already exist in the store (`UpsertProject`, used by `handleCreateClaudeSession`), and per-work-item isolated workspaces are meaningless until Phase 2 delivers work to isolate. Deferred to the Phase 2 plan, where the lease that owns a workspace also exists.

**Type consistency.** `runtimes.Capabilities` duplicates `claudecode.Capabilities`' field set deliberately and converts between them in `fromClaudeCode` rather than aliasing, so the driving package stays free to add a field the registry has not adopted. `policy.Policy` JSON tags match the API bodies in Task 7 and the check in Task 11. `evidence.Record` JSON tags match Task 9's handler and Task 11's assertions. `InvalidError` is introduced in Task 9 Step 4 before Task 9 Step 3's handler is run, which is why the handler step precedes it in reading order but the test run comes after both.

**Known adaptation point.** None. Task 10 originally assumed a `api(method, path)` fetch wrapper; the real client (`web/src/lib/api.ts:502`) is an object of methods over a shared `request<T>(path, init)` helper that already prefixes `/api/v1`, and the task was corrected to add a member to that object rather than open a second fetch path around it.

**Verified while writing.** `store.RoleAdmin` / `RoleViewer` exist (`backend/internal/store/users.go:33-35`); `RoleViewer` holds only `READ_SERVER` and `READ_SESSION`, so Task 7's and Task 9's 403 assertions hold. `CreateUser(ctx, name, role)` returns `(*User, string, error)`, matching every test's `_, token, err :=`. `store.Open(path)` returns `(*Store, error)`. `database/sql` is already imported in `store.go`, and `sync` in `api/server.go`, so the added `DB()` accessor and the three `sync.Once` fields need no new imports.
