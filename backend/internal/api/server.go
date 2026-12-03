// Package api is the Manager's HTTP and WebSocket surface.
//
// The browser knows only this API and the Manager domain model. It never sees
// jcode socket paths, harness wire frames, or jcode internal structures.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/bhargava/equal-work-manager/backend/internal/dispatch"
	"github.com/bhargava/equal-work-manager/backend/internal/hubclient"
	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/appversion"
	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/codex"
	"github.com/bhargava/equal-work-manager/backend/internal/costs"
	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
	"github.com/bhargava/equal-work-manager/backend/internal/relay"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/speechsetup"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/terminal"
	"github.com/bhargava/equal-work-manager/backend/internal/update"
)

// Server holds the API dependencies.
type Server struct {
	// Meetings being written up now (by id): the meeting view shows it, and
	// a write-up that outlived its request is not started twice.
	meetingWriting sync.Map
	// Phones paired with this Mac (devices.go): the second listener's state,
	// and the app it serves once a device's token is checked.
	pair     *pairing
	pairOnce sync.Once
	phoneApp http.Handler
	// phoneOffMarker: a file whose presence means phone access was switched off.
	phoneOffMarker string
	// The tunnel to a hosted relay (relay.go), when this Mac uses one, and
	// the hosted side (set on a server started with JCM_RELAY_KEY).
	relay relayState
	Relay *relay.Hub
	// Dictation setup on the desktop app (speechsetup.go); nil elsewhere.
	Speech    *speechsetup.Manager
	speechCtx context.Context

	Sessions *sessions.Service
	// WorkingDirFor overrides how a session's directory is resolved. Only set in
	// tests, which have no harness to ask; nil means use Sessions.
	WorkingDirFor func(ctx context.Context, sessionID string) (string, error)
	Store         *store.Store
	Bus           *events.Bus
	petAsks       petAskBook
	petDrafts     petDraftBook
	petEdits      petEditBook
	routines      routineEngine
	// routineSend replaces the real hand-over to an agent session (tests only).
	routineSend func(ctx context.Context, sessionID, text string) (int, []byte)
	// loopCreate and loopLastReply replace starting an agent session and reading its last reply (tests only).
	loopCreate func(ctx context.Context, dir, prompt string) (string, error)
	// loopSessionDir says which folder an existing session works in, and whether it exists (tests only).
	loopSessionDir func(ctx context.Context, id string) (string, bool)
	loopLastReply  func(ctx context.Context, sessionID string) string
	// handoverSendFn and handoverStartFn replace the real hand-over to an agent session (tests only).
	handoverSendFn  func(ctx context.Context, sessionID, text string) error
	handoverStartFn func(ctx context.Context, workingDir, text string) (string, error)
	Log             *slog.Logger

	// InsightsRoot overrides jcode's state directory, from which the side panel
	// reads todos and memories. Only set in tests; nil means ~/.jcode.
	InsightsRoot *insights.Root
	// Usage overrides the provider usage fetcher. Only set in tests, which must
	// not shell out to jcode; nil means the shared process-wide fetcher.
	Usage *insights.UsageFetcher
	// AuthStatus overrides the provider auth-status fetcher, for the same reason
	// as Usage; nil means the shared process-wide fetcher.
	AuthStatus *insights.AuthStatusFetcher

	// Version is the Manager build version, reported in diagnostics.
	Version string

	/**
	 * Which jcode binary the interview shells out to.
	 *
	 * Empty means "jcode" on PATH, which is what production wants. Tests set it
	 * to a stub script, because an interview endpoint that really called a
	 * model would be a test that costs money and takes fifteen seconds.
	 */
	JcodeBinary string

	/**
	 * Which client builds this server will serve.
	 *
	 * Zero value gates nothing, which is the only safe default: a Manager
	 * that has not been told a policy must not decide that every app is too
	 * old to run. See internal/appversion.
	 */
	AppVersions appversion.Policy
	// AllowedOrigins are the exact browser origins permitted for CORS and
	// WebSocket upgrades. Unrestricted origins are never allowed.
	AllowedOrigins []string
	// DevMode relaxes nothing about auth; it only enables verbose diagnostics.
	DevMode bool

	/**
	 * LocalTrust serves the API without a password.
	 *
	 * Set only by the desktop app, which starts this server itself on a random
	 * loopback port for the one person sitting at the machine. A password there
	 * guards nothing an attacker with that user account could not already take,
	 * and it costs a sign-in wall in front of a local tool.
	 *
	 * Never set from a flag or a config file directly: main.go grants it only
	 * when the address actually bound is loopback, so a copied launch script
	 * cannot expose an unauthenticated Manager. See localtrust.go.
	 */
	LocalTrust bool

	/**
	 * SSO is the identity provider people sign in through.
	 *
	 * A zero value disables it, which is what the desktop app and a local dev
	 * server run with: on loopback the person at the machine is already
	 * trusted. Any Manager reachable from the network needs this, because
	 * without it there is now no way to sign in at all: passwords are gone.
	 */
	SSO SSOConfig
	// SSOHTTPClient overrides the client used for the token exchange. Only set
	// in tests, which must not reach the real provider.
	SSOHTTPClient *http.Client
	SignIns       SignInStore
	ssoFlows      *ssoFlows
	// The hub (hub.go): where published releases are kept, the key the release script publishes with, and sign-ins in progress.
	// HubClient is this Mac's side (a desktop app only): it signs in to the hub, pulls the setup file, and gives the updater its token.
	HubClient     *hubclient.Client
	HubDir        string
	HubPublishKey string
	hubFlows      hubFlows
	ssoOnce       sync.Once
	ssoVerify     *oidc.Verifier

	requestCount atomic.Uint64
	// routes is the finished handler, so tools can call the app's own
	// routes in-process (mcp_tools.go); tools is their registry.
	routes http.Handler
	tools  *mcp.Registry
	// The email outbox (undo send).
	outbox     *outbox
	outboxOnce sync.Once
	errorCount atomic.Uint64
	wsClients  atomic.Int64

	/**
	 * The Claude Code runtime, created on first use.
	 *
	 * Lazy because most installations never touch it: the CLI may not be
	 * installed, and constructing a manager for a runtime nobody asked for
	 * would be work done on every start for nothing.
	 */
	claudeOnce sync.Once
	// CostRunner overrides how ccusage is run (tests).
	CostRunner *costs.Runner

	claudeManager *claudecode.Manager

	codexOnce    sync.Once
	codexManager *codex.Manager

	// The Terminal runtime; see terminal.go.
	terminalOnce    sync.Once
	terminalManager *terminal.Manager

	// Inbox (ROADMAP I1): Gmail and Slack, single-user only. Nil on a shared
	// server, where connected accounts and keychain tokens would belong to
	// whoever runs the host rather than to the person asking.
	Inbox *inbox.Service
	// Updater is the desktop app's self-update (M2); nil elsewhere.
	Updater *update.Updater
	// Dispatch is the workspace sign-in (ADR 014); nil when not set up.
	Dispatch *dispatch.Service
}

// Error is the API error envelope. Every failure carries a stable code and a
// request id so a user can report it without a stack trace.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId"`
	Details   string `json:"details,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

type errorResponse struct {
	Error Error `json:"error"`
}

type contextKey string

const (
	ctxRequestID contextKey = "requestId"
	ctxUser      contextKey = "user"
	// ctxViaPhone is set by DeviceHandler (the phone listener and the relay) on every request it lets through.
	// It cannot be set by a caller: a context value is not something a request can carry in.
	ctxViaPhone contextKey = "viaPhone"
)

func requestID(ctx context.Context) string {
	if v, ok := ctx.Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

func userFrom(ctx context.Context) *store.User {
	if u, ok := ctx.Value(ctxUser).(*store.User); ok {
		return u
	}
	return nil
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Agent output can contain anything; stop a browser from sniffing it into
	// something executable.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.Log.Error("write response", "error", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, status int, code sessions.ManagerErrorCode, message string, err error) {
	s.errorCount.Add(1)
	resp := errorResponse{Error: Error{
		Code:      string(code),
		Message:   message,
		RequestID: requestID(r.Context()),
		Retryable: status >= 500 || code == sessions.CodeTimeout || code == sessions.CodeServerConnectionFailed,
	}}
	if err != nil {
		s.Log.Warn("request failed",
			"requestId", resp.Error.RequestID,
			"code", code,
			"path", r.URL.Path,
			"error", err)
		// Raw upstream text is diagnostic detail, never the primary message, and
		// only in dev mode so production responses cannot leak internals.
		if s.DevMode {
			resp.Error.Details = err.Error()
		}
	}
	s.writeJSON(w, status, resp)
}

// failFromHarness maps an upstream error to an HTTP status and stable code.
func (s *Server) failFromHarness(w http.ResponseWriter, r *http.Request, err error) {
	code := sessions.MapHarnessError(err)
	status := http.StatusBadGateway
	message := "jcode could not complete the request."

	switch code {
	case sessions.CodeSessionNotFound:
		status, message = http.StatusNotFound, "This session is no longer available on the jcode server."
	case sessions.CodeInvalidInput:
		status, message = http.StatusBadRequest, "jcode rejected the request as invalid."
	case sessions.CodeHarnessAPIUnsupported:
		status, message = http.StatusNotImplemented, "This jcode version does not support that operation."
	case sessions.CodeTimeout:
		status, message = http.StatusGatewayTimeout, "The request to jcode timed out."
	case sessions.CodeServerNotFound, sessions.CodeServerConnectionFailed:
		status, message = http.StatusServiceUnavailable, "The jcode server is not currently reachable."
	case sessions.CodeSessionInUse:
		// Not a failure: the session is fine and is open somewhere else. 409
		// rather than 502, so a client can tell "try again later" from "broken".
		status = http.StatusConflict
		message = "This session is open in a jcode window. Close it there to open it here."
	}
	// Not yet started is not a failure: the session is real and this Manager owns
	// it, it simply has no content for jcode to attach to. 409 rather than 404,
	// so a client can tell "send something to begin it" from "it is gone".
	if errors.Is(err, sessions.ErrSessionNotStarted) {
		status, code = http.StatusConflict, sessions.CodeSessionNotStarted
		message = "This session has not started yet. Send a message to begin it."
	}
	if errors.Is(err, sessions.ErrSessionMismatch) {
		status, code = http.StatusNotFound, sessions.CodeSessionNotFound
		message = "This session is no longer available on the jcode server."
	}
	s.fail(w, r, status, code, message, err)
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return s.decodeLimited(w, r, dst, 2<<20)
}

// decodeLimited decodes a JSON body with an explicit size bound.
//
// Most endpoints take small bodies, and 2MB is generous for them. A pasted image
// arrives base64-encoded, which inflates it by a third, so the image route needs
// its own limit or a normal screenshot would be rejected as malformed JSON before
// the handler could explain why.
func (s *Server) decodeLimited(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	// Bound the body so a malformed or hostile request cannot exhaust memory.
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The request body is not valid.", err)
		return false
	}
	return true
}

// adminOnlyInboxPrefixes are the routes whose handlers read the inbox; with the
// admin-only server inbox they need PermManageServer. Other handlers that touch it
// go through inboxReady, which checks the same.
var adminOnlyInboxPrefixes = []string{"/api/v1/inbox", "/api/v1/calendar", "/api/v1/dayplan",
	"/api/v1/whatsapp", "/api/v1/writing", "/api/v1/triage", "/api/v1/outbox",
	"/api/v1/contacts", "/api/v1/pet/drafts", "/api/v1/pet/draft-edits", "/api/v1/pet/routines",
	"/api/v1/routines", "/api/v1/pet/briefing"}

// personalFeatures: the pet and routines run on the desktop, and on a server with the
// admin-only inbox (their routes are behind adminOnlyInboxPrefixes there).
func (s *Server) personalFeatures() bool {
	return s.LocalTrust || (s.Inbox != nil && s.Inbox.AdminOnly)
}

// RestrictMCPToSuperAdmins: on the server, agent sessions get the MCP wiring only when a
// super_admin created them, and the assistant gets its read tools only for a super_admin.
// /mcp tokens are per client, not per user, so this is what keeps the inbox gate.
func (s *Server) RestrictMCPToSuperAdmins() {
	claudecode.MCPAllowed = s.superAdminSession
	codex.MCPAllowed = s.superAdminSession
	assistantMCPAllowed = func(ctx context.Context) bool { return !s.inboxHiddenFor(ctx) }
}

func (s *Server) superAdminSession(sessionID string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	owner, err := s.Store.SessionOwner(ctx, "local", sessionID)
	if err != nil || owner == "" {
		return false
	}
	u, err := s.Store.UserByID(ctx, owner)
	return err == nil && store.Can(u.Role, store.PermManageServer)
}

// inboxHiddenFor: with the admin-only server inbox, inbox-derived data is left out
// for anyone without PermManageServer. Always false on the desktop.
func (s *Server) inboxHiddenFor(ctx context.Context) bool {
	if s.Inbox == nil || !s.Inbox.AdminOnly {
		return false
	}
	u := userFrom(ctx)
	return u == nil || !store.Can(u.Role, store.PermManageServer)
}

// viewInboxSources are the view sources that read the inbox (see inboxSourcesFor in views.go).
var viewInboxSources = map[string]bool{"mail": true, "chat": true, "github": true, "tickets": true}

func (s *Server) allowedViewSources(ctx context.Context, sources []string) []string {
	if !s.inboxHiddenFor(ctx) {
		return sources
	}
	out := make([]string, 0, len(sources))
	for _, k := range sources {
		if !viewInboxSources[k] {
			out = append(out, k)
		}
	}
	return out
}

func adminOnlyInboxPath(path string) bool {
	for _, prefix := range adminOnlyInboxPrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// Routes builds the HTTP handler.
func (s *Server) Routes(webFS http.Handler) http.Handler {
	mux := http.NewServeMux()
	// Sign-ins awaiting their callback. Created here rather than in a
	// constructor because this Server is built as a struct literal by main and
	// by every test, and a nil map would be a panic on the first sign-in
	// rather than a compile error.
	if s.ssoFlows == nil {
		s.ssoFlows = newSSOFlows()
	}

	// Unauthenticated: onboarding needs to know whether a token is required
	// before it has one, and health must work for process supervision.
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /healthz", handleHealthz)
	// Unauthenticated: the provider redirects the browser here; the connect's state guards it.
	mux.HandleFunc("GET /api/oauth/{source}/callback", s.handleInboxOAuthCallback)
	/**
	 * Unauthenticated, deliberately.
	 *
	 * An app that is too old to be supported may also be too old to sign in
	 * correctly, and "you cannot log in" is a bad way to learn you need to
	 * update. The answer carries no user data: a version, a verdict, and
	 * where to get the new build.
	 */
	mux.HandleFunc("GET /api/v1/app-version", s.handleAppVersion)
	mux.HandleFunc("GET /api/v1/bootstrap", s.handleBootstrap)
	mux.HandleFunc("POST /api/v1/bootstrap", s.handleBootstrapClaim)

	/**
	 * Sign in with Google, through the company's Cognito pool.
	 *
	 * Both unauthenticated, necessarily: they are what a person calls before
	 * they have an account. Start hands out a redirect; the callback is what
	 * the provider sends the browser back to. See sso.go.
	 *
	 * There is no register endpoint any more, and no password login. Who may
	 * sign in is decided by the email domain on a verified identity, not by
	 * whoever reaches the port first.
	 */
	mux.HandleFunc("GET /api/v1/auth/sso/start", s.handleSSOStart)
	mux.HandleFunc("GET /api/v1/auth/sso/callback", s.handleSSOCallback)

	/**
	 * The hub (hub.go). Present only on a hosted Manager with sign-in; on a Mac they answer 404.
	 * login and poll are open (they are how a Mac gets its token). The rest need that token, or the publish key, or an administrator.
	 */
	mux.HandleFunc("GET /api/v1/hub/login", s.handleHubLogin)
	mux.HandleFunc("POST /api/v1/hub/poll", s.handleHubPoll)
	mux.HandleFunc("GET /api/v1/hub/config", s.hubDeviceAuth(s.handleHubConfigPull))
	mux.HandleFunc("GET /api/v1/hub/latest.json", s.hubDeviceAuth(s.handleHubDownload))
	mux.HandleFunc("GET /api/v1/hub/download/{name}", s.hubDeviceAuth(s.handleHubDownload))
	mux.HandleFunc("PUT /api/v1/hub/publish/{name}", s.handleHubPublish)

	authed := func(permission string, h http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(permission, h)
	}
	// Same, plus "and you may see this session". Every route carrying {id}
	// uses this; see requireSessionAccess.
	sessionAuthed := func(permission string, h http.HandlerFunc) http.HandlerFunc {
		return s.requireSessionAccess(permission, h)
	}

	mux.HandleFunc("GET /api/v1/me", authed(store.PermReadServer, s.handleMe))
	/**
	 * Teams.
	 *
	 * Administration is MANAGE_USERS, not MANAGE_SETTINGS: membership decides
	 * who can write where, so managing a team is managing access, and it
	 * belongs with the permission that governs accounts.
	 *
	 * `my` is the exception and has to be, because it is how the UI learns
	 * which role the caller holds where. It returns only the caller's own
	 * memberships. See teams.go.
	 */
	mux.HandleFunc("GET /api/v1/teams/my", authed(store.PermReadServer, s.handleMyTeams))
	// The hub's administrators: the same sign-in and roles as the rest of the Manager.
	mux.HandleFunc("GET /api/v1/hub/admin", authed(store.PermManageUsers, s.handleHubAdmin))
	mux.HandleFunc("POST /api/v1/hub/members", authed(store.PermManageUsers, s.handleHubDecide))
	mux.HandleFunc("PUT /api/v1/hub/config", authed(store.PermManageUsers, s.handleHubConfigSet))
	mux.HandleFunc("DELETE /api/v1/hub/devices/{id}", authed(store.PermManageUsers, s.handleHubDeviceEnd))
	mux.HandleFunc("GET /api/v1/teams", authed(store.PermManageUsers, s.handleListTeams))
	mux.HandleFunc("POST /api/v1/teams", authed(store.PermManageUsers, s.handleCreateTeam))
	mux.HandleFunc("DELETE /api/v1/teams/{id}", authed(store.PermManageUsers, s.handleDeleteTeam))
	mux.HandleFunc("GET /api/v1/teams/{id}/members", authed(store.PermManageUsers, s.handleTeamMembers))
	mux.HandleFunc("POST /api/v1/teams/{id}/members", authed(store.PermManageUsers, s.handleAddTeamMember))
	mux.HandleFunc("DELETE /api/v1/teams/{id}/members/{userId}", authed(store.PermManageUsers, s.handleRemoveTeamMember))
	mux.HandleFunc("POST /api/v1/teams/{id}/projects", authed(store.PermManageUsers, s.handleSetTeamProject))
	mux.HandleFunc("DELETE /api/v1/teams/{id}/projects/{projectId}", authed(store.PermManageUsers, s.handleRemoveTeamProject))

	/**
	 * Sharing a session.
	 *
	 * Owner-only, through requireSessionOwner rather than sessionAuthed: being
	 * able to see a session must not carry the right to pass it on, or one
	 * grant would quietly become transitive.
	 *
	 * The subject list is here rather than under /users because picking a
	 * colleague to share with is not administering accounts; behind
	 * MANAGE_USERS it would mean only admins could share. See shares.go.
	 */
	mux.HandleFunc("GET /api/v1/sessions/{id}/shares", s.requireSessionOwner(s.handleSessionShares))
	mux.HandleFunc("POST /api/v1/sessions/{id}/shares", s.requireSessionOwner(s.handleShareSession))
	mux.HandleFunc("DELETE /api/v1/sessions/{id}/shares/{kind}/{subjectId}", s.requireSessionOwner(s.handleUnshareSession))
	mux.HandleFunc("GET /api/v1/share-subjects", authed(store.PermReadSession, s.handleShareableSubjects))

	/**
	 * Browsing for a folder, and cloning into one.
	 *
	 * MANAGE_PROJECT rather than READ_SERVER: both put files on the machine or
	 * disclose what is on it, which is a developer's privilege and not an
	 * operator's. Rooted at the user's home; see browse.go, where the rooting
	 * is the whole of the security.
	 */
	mux.HandleFunc("GET /api/v1/browse", authed(store.PermManageProject, s.handleBrowse))
	mux.HandleFunc("GET /api/v1/browse/file", authed(store.PermManageProject, s.handleBrowseFile))
	mux.HandleFunc("POST /api/v1/clone", authed(store.PermManageProject, s.handleClone))
	mux.HandleFunc("POST /api/v1/folders", authed(store.PermManageProject, s.handleMakeFolder))
	/*
	 * Starting a new project: the questions, and the brief they become.
	 *
	 * Gated by PermManageProject like browse, clone and folders, because this
	 * is the same act — bringing a new working directory into existence — and a
	 * separate permission for one step of it could only ever drift.
	 */
	mux.HandleFunc("POST /api/v1/interview", authed(store.PermManageProject, s.handleInterview))
	mux.HandleFunc("POST /api/v1/projects/brief", authed(store.PermManageProject, s.handleProjectBrief))

	mux.HandleFunc("GET /api/v1/servers", authed(store.PermReadServer, s.handleServers))
	mux.HandleFunc("GET /api/v1/diagnostics", authed(store.PermReadServer, s.handleDiagnostics))
	// Provider limits belong to the account, not to a session.
	mux.HandleFunc("GET /api/v1/usage", authed(store.PermReadServer, s.handleUsage))

	// The jcode installation itself. These answer while jcode is missing, which
	// is the whole point: onboarding has to be servable before jcode works.
	mux.HandleFunc("GET /api/v1/jcode/status", authed(store.PermReadServer, s.handleJcodeStatus))
	mux.HandleFunc("GET /api/v1/jcode/update", authed(store.PermReadServer, s.handleJcodeUpdateCheck))
	mux.HandleFunc("POST /api/v1/jcode/update", authed(store.PermManageServer, s.handleJcodeUpdate))
	mux.HandleFunc("POST /api/v1/jcode/recheck", authed(store.PermManageServer, s.handleJcodeRecheck))
	// Installs a runtime on the machine the Manager runs on. MANAGE_SERVER,
	// same as the harness connection and provider credentials; the command is
	// chosen from a fixed table and never taken from the request. See
	// install.go for why that matters.
	mux.HandleFunc("POST /api/v1/jcode/install/{runtime}", authed(store.PermManageServer, s.handleInstallRuntime))
	mux.HandleFunc("GET /api/v1/jcode/auth", authed(store.PermReadServer, s.handleJcodeAuth))
	// Keys are handed to jcode, which persists them. The Manager stores none.
	mux.HandleFunc("POST /api/v1/jcode/providers/{id}/api-key", authed(store.PermManageServer, s.handleSetProviderKey))
	mux.HandleFunc("DELETE /api/v1/jcode/providers/{id}/api-key", authed(store.PermManageServer, s.handleClearProviderKey))
	// The subscription sign-ins that used to need a terminal. Two halves: one
	// hands the browser an authorize URL, the other takes back what the
	// provider redirected to. See login.go.
	mux.HandleFunc("POST /api/v1/jcode/providers/{provider}/login", authed(store.PermManageServer, s.handleStartProviderLogin))
	mux.HandleFunc("POST /api/v1/jcode/providers/{provider}/login/complete", authed(store.PermManageServer, s.handleCompleteProviderLogin))
	// On this Mac: run the sign-in here, it opens the browser and finishes itself.
	mux.HandleFunc("POST /api/v1/jcode/providers/{provider}/login/local", authed(store.PermManageServer, s.handleLocalProviderLogin))

	mux.HandleFunc("GET /api/v1/sessions", authed(store.PermReadSession, s.handleListSessions))
	mux.HandleFunc("GET /api/v1/fleet", authed(store.PermReadSession, s.handleFleet))
	mux.HandleFunc("GET /api/v1/templates", authed(store.PermReadSession, s.handleTemplates))
	mux.HandleFunc("POST /api/v1/templates", authed(store.PermSendMessage, s.handleTemplateSave))
	mux.HandleFunc("PUT /api/v1/templates/{id}", authed(store.PermSendMessage, s.handleTemplateSave))
	mux.HandleFunc("DELETE /api/v1/templates/{id}", authed(store.PermSendMessage, s.handleTemplateDelete))
	mux.HandleFunc("POST /api/v1/templates/{id}/used", authed(store.PermReadSession, s.handleTemplateUsed))
	mux.HandleFunc("POST /api/v1/sessions", authed(store.PermSendMessage, s.handleCreateSession))
	mux.HandleFunc("POST /api/v1/import/parse", authed(store.PermSendMessage, s.handleParseImport))
	mux.HandleFunc("GET /api/v1/sessions/{id}", sessionAuthed(store.PermReadSession, s.handleGetSession))
	mux.HandleFunc("GET /api/v1/sessions/{id}/history", sessionAuthed(store.PermReadSession, s.handleHistory))
	mux.HandleFunc("POST /api/v1/sessions/{id}/open", sessionAuthed(store.PermReadSession, s.handleOpenSession))
	mux.HandleFunc("POST /api/v1/sessions/{id}/force-open", sessionAuthed(store.PermReadSession, s.handleForceOpenSession))
	mux.HandleFunc("POST /api/v1/sessions/{id}/close", sessionAuthed(store.PermReadSession, s.handleCloseSession))
	mux.HandleFunc("POST /api/v1/sessions/{id}/message", sessionAuthed(store.PermSendMessage, s.handleSendMessage))
	// The wand in the message box: write or rewrite the next message to the agent (nothing is sent).
	mux.HandleFunc("POST /api/v1/sessions/{id}/compose", sessionAuthed(store.PermSendMessage, s.handleSessionCompose))
	mux.HandleFunc("POST /api/v1/claude/sessions/{id}/compose", sessionAuthed(store.PermSendMessage, s.handleSessionCompose))
	mux.HandleFunc("POST /api/v1/codex/sessions/{id}/compose", sessionAuthed(store.PermSendMessage, s.handleSessionCompose))
	mux.HandleFunc("POST /api/v1/sessions/{id}/steer", sessionAuthed(store.PermSendMessage, s.handleSteer))
	mux.HandleFunc("POST /api/v1/sessions/{id}/interrupt", sessionAuthed(store.PermInterrupt, s.handleInterrupt))
	mux.HandleFunc("DELETE /api/v1/sessions/{id}/queue/{messageId}", sessionAuthed(store.PermSendMessage, s.handleDeleteQueuedMessage))
	// Editing a held prompt is sending a message, not interrupting one: the
	// turn in flight is untouched, only text that has not gone anywhere yet.
	mux.HandleFunc("PATCH /api/v1/sessions/{id}/queue/{messageId}", sessionAuthed(store.PermSendMessage, s.handleEditQueuedMessage))
	/**
	 * Force-push delivers a queued message, so it needs SEND_MESSAGE.
	 *
	 * It was gated on INTERRUPT, which was harmless while only admins and
	 * write-capable operators held that permission. Operator is now read-only
	 * and keeps INTERRUPT deliberately, so stopping a runaway agent stays
	 * available to whoever is watching — and this route would have let that
	 * same person push a message into the session, which is exactly how files
	 * get written. Found by a test asserting the old meaning.
	 */
	mux.HandleFunc("POST /api/v1/sessions/{id}/queue/{messageId}/force", sessionAuthed(store.PermSendMessage, s.handleForcePushQueuedMessage))
	// Context management. Compact is a summarise-and-continue; clear discards
	// the transcript, so it takes the same permission as archiving rather than
	// the ordinary send permission.
	mux.HandleFunc("POST /api/v1/sessions/{id}/compact", sessionAuthed(store.PermSendMessage, s.handleCompact))
	mux.HandleFunc("POST /api/v1/sessions/{id}/fork", sessionAuthed(store.PermSendMessage, s.handleForkSession))
	mux.HandleFunc("POST /api/v1/sessions/{id}/memories", sessionAuthed(store.PermSendMessage, s.handleRemember))
	mux.HandleFunc("POST /api/v1/sessions/{id}/clear", sessionAuthed(store.PermArchiveSession, s.handleClear))
	mux.HandleFunc("POST /api/v1/sessions/{id}/acknowledge", sessionAuthed(store.PermReadSession, s.handleAcknowledge))
	mux.HandleFunc("POST /api/v1/sessions/{id}/archive", sessionAuthed(store.PermArchiveSession, s.handleArchive))
	mux.HandleFunc("POST /api/v1/sessions/{id}/restore", sessionAuthed(store.PermArchiveSession, s.handleRestore))
	mux.HandleFunc("POST /api/v1/sessions/{id}/rename", sessionAuthed(store.PermManageMetadata, s.handleRename))
	// Pasted images are written to disk and referenced by path, because protocol
	// v1 cannot carry an image in a message. Sending is what it supports.
	mux.HandleFunc("POST /api/v1/sessions/{id}/images", sessionAuthed(store.PermSendMessage, s.handleUploadImage))
	// Voice dictation. Recorded audio is forwarded to a local speech server and
	// comes back as text for the composer; nothing leaves the machine.
	mux.HandleFunc("GET /api/v1/speech/status", authed(store.PermReadSession, s.handleSpeechStatus))
	mux.HandleFunc("POST /api/v1/speech/transcribe", authed(store.PermSendMessage, s.handleTranscribe))
	mux.HandleFunc("POST /api/v1/speech/speak", authed(store.PermReadSession, s.handleSpeak))
	mux.HandleFunc("GET /api/v1/speech/setup", authed(store.PermReadSession, s.handleSpeechSetupStatus))
	mux.HandleFunc("POST /api/v1/speech/setup", authed(store.PermSendMessage, s.handleSpeechSetupStart))
	mux.HandleFunc("GET /api/v1/speech/fn", authed(store.PermReadSession, s.handleFnState))
	mux.HandleFunc("POST /api/v1/speech/fn", authed(store.PermSendMessage, s.handleFnSet))
	mux.HandleFunc("GET /api/v1/sessions/{id}/models", sessionAuthed(store.PermReadSession, s.handleModels))
	// Read-only, and permissioned as reading the session: both are scoped by
	// the bridge to that session's working directory.
	mux.HandleFunc("GET /api/v1/sessions/{id}/search", sessionAuthed(store.PermReadSession, s.handleSearchText))
	mux.HandleFunc("GET /api/v1/sessions/{id}/file", sessionAuthed(store.PermReadSession, s.handleReadFile))
	// Side panel. Read-only context, todos, and project memories.
	mux.HandleFunc("GET /api/v1/sessions/{id}/insights", sessionAuthed(store.PermReadSession, s.handleSessionInsights))
	// Docs (docs/PLAN-docs.md). Session routes use {id} and so get the session check; the rest check the doc itself.
	mux.HandleFunc("GET /api/v1/sessions/{id}/docs", sessionAuthed(store.PermReadSession, s.handleSessionDocs))
	mux.HandleFunc("POST /api/v1/sessions/{id}/docs", sessionAuthed(store.PermSendMessage, s.handleCreateSessionDoc))
	mux.HandleFunc("GET /api/v1/docs", authed(store.PermReadSession, s.handleAllDocs))
	// Views: a doc pinned to the Inbox, refreshed by the pet (docs/PLAN-custom-views.md).
	mux.HandleFunc("GET /api/v1/views", authed(store.PermReadSession, s.handleViews))
	mux.HandleFunc("PUT /api/v1/views", authed(store.PermSendMessage, s.handleViewSave))
	mux.HandleFunc("POST /api/v1/views/new", authed(store.PermSendMessage, s.handleViewCreate))
	mux.HandleFunc("POST /api/v1/views/write", authed(store.PermSendMessage, s.handleViewWrite))
	mux.HandleFunc("DELETE /api/v1/views/{id}", authed(store.PermSendMessage, s.handleViewDelete))
	mux.HandleFunc("POST /api/v1/views/{id}/refresh", authed(store.PermSendMessage, s.handleViewRefresh))
	mux.HandleFunc("POST /api/v1/views/{id}/bookmark", authed(store.PermSendMessage, s.handleViewBookmark))
	mux.HandleFunc("POST /api/v1/views/{id}/move", authed(store.PermSendMessage, s.handleViewMove))
	mux.HandleFunc("GET /api/v1/views/{id}/export", authed(store.PermReadSession, s.handleViewExport))
	mux.HandleFunc("POST /api/v1/views/import", authed(store.PermSendMessage, s.handleViewImport))
	mux.HandleFunc("GET /api/v1/shared-docs/{token}", authed(store.PermReadSession, s.handleSharedDoc))
	mux.HandleFunc("GET /api/v1/docs/{docId}", authed(store.PermReadSession, s.handleDoc))
	mux.HandleFunc("PUT /api/v1/docs/{docId}", authed(store.PermSendMessage, s.handleSaveDoc))
	mux.HandleFunc("DELETE /api/v1/docs/{docId}", authed(store.PermSendMessage, s.handleDeleteDoc))
	mux.HandleFunc("GET /api/v1/docs/{docId}/versions", authed(store.PermReadSession, s.handleDocVersions))
	mux.HandleFunc("POST /api/v1/docs/{docId}/versions/{version}/restore", authed(store.PermSendMessage, s.handleRestoreDoc))
	mux.HandleFunc("POST /api/v1/docs/{docId}/share", authed(store.PermSendMessage, s.handleShareDoc))
	mux.HandleFunc("PUT /api/v1/docs/{docId}/session", authed(store.PermSendMessage, s.handleMoveDoc))
	/*
	 * Memories, which the panel could previously only display.
	 *
	 * Not under /sessions/{id}/ even though the UI reaches them from a
	 * session's panel: a memory belongs to a project and is shared by every
	 * session in it, so a session-scoped route would imply that deleting one
	 * affects only that session.
	 */
	// Reading the review list is a read; acting on it goes through the two
	// routes below.
	mux.HandleFunc("GET /api/v1/memories/review", authed(store.PermReadSession, s.handleReviewMemories))
	mux.HandleFunc("PATCH /api/v1/memories/{id}", authed(store.PermManageMetadata, s.handleUpdateMemory))
	mux.HandleFunc("DELETE /api/v1/memories/{id}", authed(store.PermManageMetadata, s.handleDeleteMemory))
	/*
	 * What the session changed on disk. Read-only: reporting on a repository
	 * is a much smaller promise than being able to alter one, and there is no
	 * undo for a management pane that stages or commits by accident.
	 */
	mux.HandleFunc("GET /api/v1/sessions/{id}/git", sessionAuthed(store.PermReadSession, s.handleSessionGit))
	mux.HandleFunc("GET /api/v1/sessions/{id}/git/diff", sessionAuthed(store.PermReadSession, s.handleSessionGitDiff))
	mux.HandleFunc("GET /api/v1/sessions/{id}/pr", sessionAuthed(store.PermReadSession, s.handleSessionPR))
	mux.HandleFunc("GET /api/v1/sessions/{id}/cost", sessionAuthed(store.PermReadSession, s.handleSessionCost))
	mux.HandleFunc("GET /api/v1/costs/daily", authed(store.PermReadSession, s.handleDailyCosts))
	// Skills the session can be asked to run. Read from disk, like todos and
	// memory: protocol v1 does not list them.
	mux.HandleFunc("GET /api/v1/sessions/{id}/skills", sessionAuthed(store.PermReadSession, s.handleSessionSkills))
	mux.HandleFunc("GET /api/v1/skills", authed(store.PermReadSession, s.handleSkills))
	// Pending tasks (ROADMAP X1). Access follows the task's session.
	mux.HandleFunc("GET /api/v1/tasks", authed(store.PermReadSession, s.handleListTasks))
	// Inbox (ROADMAP I1): single-user; each handler refuses when it is off.
	mux.HandleFunc("POST /api/v1/assistant", authed(store.PermSendMessage, s.handleAssistant))
	mux.HandleFunc("POST /api/v1/diagnostics/typing", authed(store.PermReadSession, s.handleTypingSample))
	mux.HandleFunc("POST /api/v1/assistant/files", authed(store.PermSendMessage, s.handleAssistantFile))
	mux.HandleFunc("POST /api/v1/assistant/reset", authed(store.PermSendMessage, s.handleAssistantReset))
	// The pet's own memory of the person: see, add, edit, pin, forget, start over.
	mux.HandleFunc("GET /api/v1/pet/briefing", authed(store.PermReadSession, s.handlePetBriefing))
	mux.HandleFunc("POST /api/v1/pet/briefing", authed(store.PermSendMessage, s.handlePetBriefingNow))
	mux.HandleFunc("POST /api/v1/pet/briefing/seen", authed(store.PermReadSession, s.handlePetBriefingSeen))
	mux.HandleFunc("PUT /api/v1/pet/briefing/settings", authed(store.PermSendMessage, s.handlePetBriefingSettings))
	mux.HandleFunc("GET /api/v1/pet/memory", authed(store.PermReadSession, s.handlePetMemory))
	mux.HandleFunc("GET /api/v1/pet/sent", authed(store.PermReadSession, s.handlePetSent))
	mux.HandleFunc("GET /api/v1/pet/asks", authed(store.PermReadSession, s.handlePetAsks))
	mux.HandleFunc("GET /api/v1/writing/exclude", authed(store.PermReadSession, s.handleWritingExcludeGet))
	mux.HandleFunc("PUT /api/v1/writing/exclude", authed(store.PermSendMessage, s.handleWritingExcludePut))
	mux.HandleFunc("GET /api/v1/writing/greetings", authed(store.PermReadSession, s.handleWritingGreetings))
	mux.HandleFunc("PUT /api/v1/writing/greetings/pin", authed(store.PermSendMessage, s.handleWritingPin))
	mux.HandleFunc("DELETE /api/v1/writing/greetings", authed(store.PermSendMessage, s.handleWritingGreetingsForget))
	mux.HandleFunc("POST /api/v1/writing/style-from-sent", authed(store.PermSendMessage, s.handleWritingStyleFromSent))
	mux.HandleFunc("POST /api/v1/writing/learn-sent", authed(store.PermSendMessage, s.handleWritingLearnSent))
	mux.HandleFunc("DELETE /api/v1/pet/asks/{id}", authed(store.PermSendMessage, s.handlePetAskDismiss))
	mux.HandleFunc("GET /api/v1/loops", authed(store.PermReadSession, s.handleLoops))
	mux.HandleFunc("GET /api/v1/loops/{id}", authed(store.PermReadSession, s.handleLoop))
	mux.HandleFunc("GET /api/v1/loops/{id}/memory", authed(store.PermReadSession, s.handleLoopMemory))
	mux.HandleFunc("DELETE /api/v1/loops/memory/{id}", authed(store.PermSendMessage, s.handleLoopMemoryForget))
	mux.HandleFunc("POST /api/v1/loops", authed(store.PermSendMessage, s.handleLoopStart))
	mux.HandleFunc("POST /api/v1/loops/{id}/decide", authed(store.PermSendMessage, s.handleLoopDecide))
	mux.HandleFunc("GET /api/v1/routines", authed(store.PermReadSession, s.handleRoutines))
	mux.HandleFunc("GET /api/v1/routines/runs", authed(store.PermReadSession, s.handleRoutineRuns))
	mux.HandleFunc("PUT /api/v1/routines", authed(store.PermSendMessage, s.handleRoutineSave))
	mux.HandleFunc("DELETE /api/v1/routines/{id}", authed(store.PermSendMessage, s.handleRoutineDelete))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/routine/try", authed(store.PermReadSession, s.handleRoutineTry))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/routine/draft", authed(store.PermReadSession, s.handleRoutineDraft))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/routine/wrong/suggest", authed(store.PermReadSession, s.handleRoutineWrongSuggest))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/routine/wrong", authed(store.PermSendMessage, s.handleRoutineWrong))
	mux.HandleFunc("PUT /api/v1/routines/{id}/notes", authed(store.PermSendMessage, s.handleRoutineNotes))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/routine/start", authed(store.PermSendMessage, s.handleRoutineStart))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/routine/runs", authed(store.PermReadSession, s.handleItemRoutineRuns))
	mux.HandleFunc("PUT /api/v1/inbox/items/{id}/routine", authed(store.PermSendMessage, s.handleRoutineSetMatch))
	mux.HandleFunc("GET /api/v1/pet/routines", authed(store.PermReadSession, s.handlePetRoutines))
	mux.HandleFunc("DELETE /api/v1/pet/routines/{id}", authed(store.PermSendMessage, s.handlePetRoutineSeen))
	mux.HandleFunc("GET /api/v1/pet/drafts", authed(store.PermReadSession, s.handlePetDrafts))
	mux.HandleFunc("GET /api/v1/pet/draft-edits", authed(store.PermReadSession, s.handlePetDraftEdits))
	mux.HandleFunc("DELETE /api/v1/pet/draft-edits/{id}", authed(store.PermSendMessage, s.handlePetDraftEditDismiss))
	mux.HandleFunc("POST /api/v1/pet/draft-edits/{id}/answer", authed(store.PermSendMessage, s.handlePetDraftEditAnswer))
	mux.HandleFunc("DELETE /api/v1/pet/drafts/{id}", authed(store.PermSendMessage, s.handlePetDraftDismiss))
	mux.HandleFunc("PUT /api/v1/pet/drafts/off", authed(store.PermSendMessage, s.handlePetDraftsOff))
	mux.HandleFunc("POST /api/v1/pet/sent", authed(store.PermSendMessage, s.handlePetSentAdd))
	mux.HandleFunc("POST /api/v1/pet/memory", authed(store.PermSendMessage, s.handlePetMemoryAdd))
	mux.HandleFunc("PATCH /api/v1/pet/memory/{id}", authed(store.PermSendMessage, s.handlePetMemoryEdit))
	mux.HandleFunc("DELETE /api/v1/pet/memory/{id}", authed(store.PermSendMessage, s.handlePetMemoryForget))
	mux.HandleFunc("DELETE /api/v1/pet/memory", authed(store.PermSendMessage, s.handlePetMemoryForget))
	mux.HandleFunc("GET /api/v1/assistant", authed(store.PermReadSession, s.handleAssistantInfo))
	mux.HandleFunc("GET /api/v1/assistant/history", authed(store.PermReadSession, s.handleAssistantHistory))
	mux.HandleFunc("PUT /api/v1/assistant/history", authed(store.PermSendMessage, s.handleAssistantHistorySave))
	mux.HandleFunc("GET /api/v1/inbox", authed(store.PermReadSession, s.handleInbox))
	mux.HandleFunc("GET /api/v1/inbox/state", authed(store.PermReadSession, s.handleInboxState))
	mux.HandleFunc("GET /api/v1/inbox/page", authed(store.PermReadSession, s.handleInboxPage))
	mux.HandleFunc("GET /api/v1/inbox/brief", authed(store.PermReadSession, s.handleInboxBrief))
	mux.HandleFunc("GET /api/v1/inbox/by-task/{task}", authed(store.PermReadSession, s.handleInboxItemByTask))
	mux.HandleFunc("GET /api/v1/inbox/counts", authed(store.PermReadSession, s.handleInboxCounts))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}", authed(store.PermReadSession, s.handleInboxItemGet))
	mux.HandleFunc("POST /api/v1/inbox/sync", authed(store.PermSendMessage, s.handleInboxSync))
	mux.HandleFunc("POST /api/v1/inbox/credentials", authed(store.PermSendMessage, s.handleInboxCredentials))
	mux.HandleFunc("GET /api/v1/inbox/setup", authed(store.PermReadSession, s.handleInboxSetup))
	mux.HandleFunc("POST /api/v1/inbox/sources/{source}/pinned", authed(store.PermSendMessage, s.handleInboxPin))
	mux.HandleFunc("GET /api/v1/inbox/actions", authed(store.PermReadSession, s.handleInboxActions))
	mux.HandleFunc("GET /api/v1/inbox/drafts", authed(store.PermReadSession, s.handleInboxDrafts))
	mux.HandleFunc("POST /api/v1/inbox/actions", authed(store.PermSendMessage, s.handleInboxActionSave))
	mux.HandleFunc("POST /api/v1/inbox/actions/observe", authed(store.PermSendMessage, s.handleInboxActionObserve))
	mux.HandleFunc("POST /api/v1/inbox/actions/dismiss", authed(store.PermSendMessage, s.handleInboxActionDismiss))
	mux.HandleFunc("POST /api/v1/inbox/actions/{id}/used", authed(store.PermSendMessage, s.handleInboxActionUsed))
	mux.HandleFunc("DELETE /api/v1/inbox/actions/{id}", authed(store.PermSendMessage, s.handleInboxActionDelete))
	mux.HandleFunc("GET /api/v1/inbox/sources/{src}/counts", authed(store.PermReadSession, s.handleInboxFolderCounts))
	mux.HandleFunc("GET /api/v1/inbox/setup/export", authed(store.PermSendMessage, s.handleInboxSetupExport))
	mux.HandleFunc("POST /api/v1/inbox/sources/{source}/connect", authed(store.PermSendMessage, s.handleInboxConnect))
	mux.HandleFunc("GET /api/v1/inbox/microsoft/orgs", authed(store.PermReadSession, s.handleMicrosoftOrgs))
	mux.HandleFunc("PUT /api/v1/inbox/microsoft/orgs", authed(store.PermSendMessage, s.handleMicrosoftOrgSecret))
	mux.HandleFunc("DELETE /api/v1/inbox/sources/{source}", authed(store.PermSendMessage, s.handleInboxDisconnect))
	mux.HandleFunc("DELETE /api/v1/inbox/sources/{source}/data", authed(store.PermSendMessage, s.handleInboxPurge))
	mux.HandleFunc("PUT /api/v1/inbox/sources/{source}/settings", authed(store.PermSendMessage, s.handleInboxSettings))
	mux.HandleFunc("GET /api/v1/inbox/sources/{source}/options", authed(store.PermReadSession, s.handleInboxOptions))
	mux.HandleFunc("POST /api/v1/inbox/sources/{source}/mute", authed(store.PermSendMessage, s.handleInboxMute))
	mux.HandleFunc("DELETE /api/v1/inbox/sources/{source}/mute", authed(store.PermSendMessage, s.handleInboxUnmute))
	mux.HandleFunc("POST /api/v1/inbox/done", authed(store.PermSendMessage, s.handleInboxBulkDone))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/github/review", authed(store.PermSendMessage, s.handleGitHubReview))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/github/review-reply", authed(store.PermSendMessage, s.handleGitHubReviewReply))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/github/review-state", authed(store.PermReadSession, s.handleGitHubReviewState))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/reply", authed(store.PermSendMessage, s.handleInboxReply))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/reply-to", authed(store.PermReadSession, s.handleInboxReplyTo))
	mux.HandleFunc("GET /api/v1/inbox/signature", authed(store.PermReadSession, s.handleAccountSignature))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/signature", authed(store.PermReadSession, s.handleInboxSignature))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/source", authed(store.PermSendMessage, s.handleInboxSourceAction))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/move", authed(store.PermSendMessage, s.handleInboxMove))
	mux.HandleFunc("GET /api/v1/calendar", authed(store.PermReadSession, s.handleCalendar))
	mux.HandleFunc("GET /api/v1/calendar/now", authed(store.PermReadSession, s.handleCalendarNow))
	mux.HandleFunc("POST /api/v1/calendar/events", authed(store.PermSendMessage, s.handleCalendarCreate))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/unsubscribe", authed(store.PermSendMessage, s.handleInboxUnsubscribe))
	// Phones (mobile app): pair with a QR, list, unpair, switch off.
	mux.HandleFunc("POST /api/v1/devices/code", authed(store.PermSendMessage, s.handleDeviceCode))
	mux.HandleFunc("GET /api/v1/devices", authed(store.PermReadSession, s.handleDevices))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", authed(store.PermSendMessage, s.handleDeviceRemove))
	mux.HandleFunc("POST /api/v1/devices/off", authed(store.PermSendMessage, s.handleDevicesOff))
	mux.HandleFunc("GET /api/v1/devices/relay", authed(store.PermReadSession, s.handleRelayStatus))
	mux.HandleFunc("PUT /api/v1/devices/relay", authed(store.PermSendMessage, s.handleRelaySet))
	mux.HandleFunc("DELETE /api/v1/devices/relay", authed(store.PermSendMessage, s.handleRelayRemove))
	// The hosted relay: Macs dial in, phones come through /r/<id>/. Open to
	// the network by design; each side is gated (access key, paired token).
	if s.Relay != nil {
		mux.HandleFunc("/relay/connect", s.Relay.Connect)
		mux.HandleFunc("/r/", s.Relay.Serve)
	}
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/remind", authed(store.PermSendMessage, s.handleInboxRemind))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/safety", authed(store.PermReadSession, s.handleInboxSafety))
	mux.HandleFunc("GET /api/v1/inbox/person", authed(store.PermReadSession, s.handleInboxPerson))
	mux.HandleFunc("GET /api/v1/inbox/search", authed(store.PermReadSession, s.handleInboxSearch))
	// Spaces: the Inbox by what things are about (spaces.go), for the map.
	mux.HandleFunc("GET /api/v1/inbox/spaces", authed(store.PermReadSession, s.handleInboxSpaces))
	mux.HandleFunc("GET /api/v1/inbox/group-notes", authed(store.PermReadSession, s.handleGroupNotes))
	mux.HandleFunc("PUT /api/v1/inbox/group-notes/definition", authed(store.PermSendMessage, s.handleGroupDefinition))
	mux.HandleFunc("GET /api/v1/inbox/group-rules", authed(store.PermReadSession, s.handleGroupRules))
	mux.HandleFunc("PUT /api/v1/inbox/group-rules", authed(store.PermSendMessage, s.handleGroupRuleSave))
	mux.HandleFunc("DELETE /api/v1/inbox/group-rules/{id}", authed(store.PermSendMessage, s.handleGroupRuleDelete))
	mux.HandleFunc("POST /api/v1/inbox/group-rules/preview", authed(store.PermReadSession, s.handleGroupRulePreview))
	mux.HandleFunc("POST /api/v1/inbox/group-notes/lesson", authed(store.PermSendMessage, s.handleGroupLesson))
	mux.HandleFunc("DELETE /api/v1/inbox/group-notes/{id}", authed(store.PermSendMessage, s.handleGroupNoteDelete))
	mux.HandleFunc("PUT /api/v1/inbox/items/{id}/space", authed(store.PermSendMessage, s.handleInboxSetSpace))
	mux.HandleFunc("POST /api/v1/inbox/spaces/sort", authed(store.PermSendMessage, s.handleInboxSpacesSort))
	mux.HandleFunc("PUT /api/v1/inbox/spaces/rename", authed(store.PermSendMessage, s.handleInboxSpaceRename))
	mux.HandleFunc("POST /api/v1/inbox/compose", authed(store.PermSendMessage, s.handleInboxComposeNew))
	mux.HandleFunc("GET /api/v1/outbox/{id}", authed(store.PermReadSession, s.handleOutboxGet))
	mux.HandleFunc("DELETE /api/v1/outbox/{id}", authed(store.PermSendMessage, s.handleOutboxUndo))
	mux.Handle("POST /api/v1/whatsapp/snapshot", loopbackOnly(authed(store.PermSendMessage, s.handleWhatsAppSnapshot)))
	mux.HandleFunc("GET /api/v1/whatsapp/state", authed(store.PermReadSession, s.handleWhatsAppState))
	mux.HandleFunc("GET /api/v1/whatsapp/photo", authed(store.PermReadSession, s.handleWhatsAppPhoto))
	mux.Handle("POST /api/v1/whatsapp/history", loopbackOnly(authed(store.PermReadSession, s.handleWhatsAppHistory)))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/forward", authed(store.PermSendMessage, s.handleInboxForward))
	// Every action as a tool (Phase 0, internal/mcp).
	// Desktop only: the tools act on this Mac's Inbox and sessions as the
	// person at it (local trust), which a shared server has no notion of.
	s.tools = s.appTools()
	if s.personalFeatures() {
		mux.Handle("POST /mcp", loopbackOnly(s.mcpServer()))
	}
	mux.HandleFunc("GET /api/v1/tools", authed(store.PermReadSession, s.handleToolsList))
	mux.HandleFunc("POST /api/v1/tools/{name}", authed(store.PermSendMessage, s.handleToolCall))
	mux.HandleFunc("GET /api/v1/mcp/approvals", authed(store.PermReadSession, s.handleApprovals))
	mux.HandleFunc("POST /api/v1/mcp/approvals/{id}", authed(store.PermSendMessage, s.handleApprovalDecide))
	mux.HandleFunc("GET /api/v1/mcp/clients", authed(store.PermReadSession, s.handleMCPClients))
	mux.HandleFunc("POST /api/v1/mcp/clients", authed(store.PermSendMessage, s.handleMCPClientAdd))
	mux.HandleFunc("PATCH /api/v1/mcp/clients/{id}", authed(store.PermSendMessage, s.handleMCPClientPatch))
	// This Mac's hub sign-in (hub_mac.go). On a hosted Manager these are the same paths' other half, so the Mac's carry /mac.
	mux.HandleFunc("GET /api/v1/hub/mac", authed(store.PermReadSession, s.handleHubStatus))
	mux.HandleFunc("POST /api/v1/hub/mac/domain", authed(store.PermSendMessage, s.handleHubSetDomain))
	mux.HandleFunc("POST /api/v1/hub/mac/signin", authed(store.PermSendMessage, s.handleHubSignInStart))
	mux.HandleFunc("POST /api/v1/hub/mac/signout", authed(store.PermSendMessage, s.handleHubSignOutLocal))
	mux.HandleFunc("POST /api/v1/hub/mac/pull", authed(store.PermSendMessage, s.handleHubPullNow))
	mux.HandleFunc("GET /api/v1/dispatch", authed(store.PermReadSession, s.handleDispatchStatus))
	mux.HandleFunc("POST /api/v1/dispatch/signin", authed(store.PermSendMessage, s.handleDispatchSignIn))
	mux.HandleFunc("POST /api/v1/dispatch/check", authed(store.PermReadSession, s.handleDispatchCheck))
	mux.HandleFunc("POST /api/v1/dispatch/signout", authed(store.PermSendMessage, s.handleDispatchSignOut))
	mux.HandleFunc("GET /auth/callback", s.handleDispatchCallback)
	mux.HandleFunc("GET /api/v1/update", authed(store.PermReadSession, s.handleUpdateState))
	mux.HandleFunc("POST /api/v1/update/check", authed(store.PermReadSession, s.handleUpdateCheck))
	mux.HandleFunc("POST /api/v1/update/install", authed(store.PermSendMessage, s.handleUpdateInstall))
	mux.HandleFunc("GET /api/v1/schedules", authed(store.PermReadSession, s.handleListSchedules))
	mux.HandleFunc("POST /api/v1/schedules", authed(store.PermSendMessage, s.handlePutSchedule))
	mux.HandleFunc("PUT /api/v1/schedules/{id}", authed(store.PermSendMessage, s.handlePutSchedule))
	mux.HandleFunc("DELETE /api/v1/schedules/{id}", authed(store.PermSendMessage, s.handleDeleteSchedule))
	mux.HandleFunc("POST /api/v1/schedules/{id}/run", authed(store.PermSendMessage, s.handleRunScheduleNow))
	mux.HandleFunc("GET /api/v1/inbox/triage/rules", authed(store.PermReadSession, s.handleTriageRules))
	mux.HandleFunc("POST /api/v1/inbox/triage/rules", authed(store.PermSendMessage, s.handleAddTriageRule))
	mux.HandleFunc("DELETE /api/v1/inbox/triage/rules/{id}", authed(store.PermSendMessage, s.handleDeleteTriageRule))
	mux.HandleFunc("PUT /api/v1/inbox/triage/settings", authed(store.PermSendMessage, s.handleTriageSettings))
	mux.HandleFunc("POST /api/v1/inbox/triage", authed(store.PermSendMessage, s.handleInboxTriage))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/triage", authed(store.PermSendMessage, s.handleInboxTriageDecide))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/drafts/{message}", authed(store.PermReadSession, s.handleInboxDraft))
	mux.HandleFunc("PUT /api/v1/inbox/items/{id}/drafts/{message}", authed(store.PermSendMessage, s.handleInboxDraftSave))
	mux.HandleFunc("PUT /api/v1/inbox/items/{id}/triage", authed(store.PermSendMessage, s.handleInboxTriageCorrect))
	mux.HandleFunc("DELETE /api/v1/inbox/items/{id}/drafts/{message}", authed(store.PermSendMessage, s.handleInboxDraftDiscard))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/drafts/{message}/send", authed(store.PermSendMessage, s.handleInboxDraftSend))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/learn", authed(store.PermSendMessage, s.handleInboxLearn))
	mux.HandleFunc("GET /api/v1/inbox/style", authed(store.PermReadSession, s.handleInboxStyleGet))
	mux.HandleFunc("GET /api/v1/contacts", authed(store.PermReadSession, s.handleContacts))
	mux.HandleFunc("POST /api/v1/inbox/style", authed(store.PermSendMessage, s.handleInboxStyleAdd))
	mux.HandleFunc("PUT /api/v1/inbox/style", authed(store.PermSendMessage, s.handleInboxStylePut))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/compose", authed(store.PermSendMessage, s.handleInboxCompose))
	mux.HandleFunc("POST /api/v1/inbox/compose-draft", authed(store.PermSendMessage, s.handleInboxComposeDraft))
	mux.HandleFunc("POST /api/v1/compose/prompt", authed(store.PermSendMessage, s.handlePromptCompose))
	mux.HandleFunc("POST /api/v1/inbox/compose-save", authed(store.PermSendMessage, s.handleInboxComposeSave))
	mux.HandleFunc("GET /api/v1/dayplan", authed(store.PermReadSession, s.handleDayPlan))
	mux.HandleFunc("PUT /api/v1/dayplan/{taskId}", authed(store.PermSendMessage, s.handleDayPlanSet))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/reply-save", authed(store.PermSendMessage, s.handleInboxReplySave))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/summary", authed(store.PermReadSession, s.handleInboxSummaryGet))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/summary", authed(store.PermSendMessage, s.handleInboxSummaryMake))
	mux.HandleFunc("PUT /api/v1/inbox/items/{id}/summary", authed(store.PermSendMessage, s.handleInboxSummaryEdit))
	mux.HandleFunc("POST /api/v1/inbox/activity", authed(store.PermSendMessage, s.handleInboxActivity))
	mux.HandleFunc("POST /api/v1/inbox/why", authed(store.PermSendMessage, s.handleInboxWhy))
	mux.HandleFunc("POST /api/v1/inbox/slack/message", authed(store.PermSendMessage, s.handleSlackMessage))
	mux.HandleFunc("GET /api/v1/inbox/slack/people", authed(store.PermReadSession, s.handleSlackDirectory))
	mux.HandleFunc("GET /api/v1/inbox/activity", authed(store.PermReadSession, s.handleInboxActivityList))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/trail", authed(store.PermReadSession, s.handleInboxTrail))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/full", authed(store.PermReadSession, s.handleInboxFull))
	mux.HandleFunc("GET /api/v1/inbox/slack-file", authed(store.PermReadSession, s.handleInboxSlackFile))
	mux.HandleFunc("POST /api/v1/inbox/teams/message", authed(store.PermSendMessage, s.handleTeamsMessage))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/presence", authed(store.PermReadSession, s.handleInboxPresence))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/members", authed(store.PermReadSession, s.handleInboxTeamsMembers))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/always-for-you", authed(store.PermSendMessage, s.handleInboxAlwaysForYou))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/mark-read", authed(store.PermSendMessage, s.handleInboxChatMarkRead))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/invite", authed(store.PermSendMessage, s.handleInboxInviteRespond))
	mux.HandleFunc("PATCH /api/v1/inbox/items/{id}/messages/{msg}", authed(store.PermSendMessage, s.handleInboxChatEdit))
	mux.HandleFunc("DELETE /api/v1/inbox/items/{id}/messages/{msg}", authed(store.PermSendMessage, s.handleInboxChatDelete))
	mux.HandleFunc("GET /api/v1/inbox/sources/{src}/chats", authed(store.PermReadSession, s.handleInboxChats))
	mux.HandleFunc("GET /api/v1/inbox/sources/{src}/threads", authed(store.PermReadSession, s.handleInboxChatThreads))
	mux.HandleFunc("POST /api/v1/inbox/sources/{src}/chats/open", authed(store.PermReadSession, s.handleInboxChatOpen))
	mux.HandleFunc("GET /api/v1/inbox/sources/{src}/folders", authed(store.PermReadSession, s.handleInboxMailboxes))
	mux.HandleFunc("GET /api/v1/inbox/sources/{src}/folders/{box}", authed(store.PermReadSession, s.handleInboxMailbox))
	mux.HandleFunc("GET /api/v1/inbox/items/{id}/attachments.zip", authed(store.PermReadSession, s.handleInboxAttachmentsZip))
	mux.HandleFunc("GET /api/v1/inbox/gmail-attachment", authed(store.PermReadSession, s.handleInboxGmailAttachment))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/react", authed(store.PermSendMessage, s.handleInboxReact))
	mux.HandleFunc("PATCH /api/v1/inbox/items/{id}", authed(store.PermSendMessage, s.handlePatchInboxItem))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/task", authed(store.PermSendMessage, s.handleInboxToTask))
	mux.HandleFunc("POST /api/v1/inbox/items/{id}/session", authed(store.PermSendMessage, s.handleInboxLinkSession))
	mux.HandleFunc("POST /api/v1/tasks", authed(store.PermSendMessage, s.handleCreateTask))
	// Meetings (docs/MEETINGS_PLAN.md): notes and recorded meetings.
	mux.HandleFunc("GET /api/v1/meetings", authed(store.PermReadSession, s.handleMeetings))
	mux.HandleFunc("POST /api/v1/meetings", authed(store.PermSendMessage, s.handleMeetingStart))
	mux.HandleFunc("GET /api/v1/meetings/{id}", authed(store.PermReadSession, s.handleMeeting))
	mux.HandleFunc("PATCH /api/v1/meetings/{id}", authed(store.PermSendMessage, s.handleMeetingPatch))
	mux.HandleFunc("DELETE /api/v1/meetings/{id}", authed(store.PermSendMessage, s.handleMeetingDelete))
	mux.HandleFunc("POST /api/v1/meetings/{id}/lines", authed(store.PermSendMessage, s.handleMeetingLines))
	mux.HandleFunc("POST /api/v1/meetings/{id}/summarise", authed(store.PermSendMessage, s.handleMeetingSummarise))
	mux.HandleFunc("POST /api/v1/meetings/{id}/tasks", authed(store.PermSendMessage, s.handleMeetingTasks))
	mux.HandleFunc("POST /api/v1/meetings/{id}/suggest", authed(store.PermSendMessage, s.handleMeetingSuggest))
	mux.HandleFunc("POST /api/v1/meetings/{id}/context", authed(store.PermReadSession, s.handleMeetingContext))
	mux.HandleFunc("GET /api/v1/agents/location", authed(store.PermReadSession, s.handleAgentLocation))
	mux.HandleFunc("PUT /api/v1/agents/location", authed(store.PermSendMessage, s.handleAgentLocationSet))
	mux.HandleFunc("GET /api/v1/knowledge", authed(store.PermReadSession, s.handleKnowledge))
	mux.HandleFunc("GET /api/v1/voice/config", authed(store.PermReadSession, s.handleVoiceConfig))
	mux.HandleFunc("PUT /api/v1/voice/config", authed(store.PermManageSettings, s.handleVoiceConfigSave))
	mux.HandleFunc("GET /api/v1/voice/metrics", authed(store.PermReadSession, s.handleVoiceMetrics))
	mux.HandleFunc("GET /api/v1/voice/report", authed(store.PermReadSession, s.handleVoiceReport))
	mux.HandleFunc("GET /api/v1/voice/captured", authed(store.PermReadSession, s.handleCaptured))
	mux.HandleFunc("GET /api/v1/voice/people", authed(store.PermReadSession, s.handlePeople))
	mux.HandleFunc("GET /api/v1/voice/briefing", authed(store.PermReadSession, s.handleBriefing))
	mux.HandleFunc("GET /api/v1/voice/graph", authed(store.PermReadSession, s.handleContextGraph))
	mux.HandleFunc("GET /api/v1/voice/eval", authed(store.PermReadSession, s.handleVoiceEval))
	mux.HandleFunc("GET /api/v1/voice/org", authed(store.PermReadSession, s.handleOrgTree))
	mux.HandleFunc("GET /api/v1/voice/comms", authed(store.PermReadSession, s.handleComms))
	mux.HandleFunc("GET /api/v1/voice/docs", authed(store.PermReadSession, s.handleDocs))
	mux.HandleFunc("POST /api/v1/voice/docs", authed(store.PermSendMessage, s.handleDocUpload))
	mux.HandleFunc("DELETE /api/v1/voice/docs/{id}", authed(store.PermSendMessage, s.handleDocDelete))
	mux.HandleFunc("POST /api/v1/voice/messages", authed(store.PermSendMessage, s.handleSendOrgMessage))
	mux.HandleFunc("GET /api/v1/field/state", authed(store.PermReadSession, s.handleFieldState))
	mux.HandleFunc("POST /api/v1/field/actions/{id}/{verb}", authed(store.PermSendMessage, s.handleFieldActionVerb))
	mux.HandleFunc("GET /api/v1/voice/history", authed(store.PermReadSession, s.handleVoiceHistory))
	mux.HandleFunc("GET /api/v1/voice/history/{session}", authed(store.PermReadSession, s.handleVoiceHistorySession))
	mux.HandleFunc("GET /ws/voice", authed(store.PermSendMessage, s.handleVoiceSocket))
	mux.HandleFunc("POST /api/v1/knowledge/open", authed(store.PermSendMessage, s.handleKnowledgeOpen))
	mux.HandleFunc("PATCH /api/v1/tasks/{id}", authed(store.PermSendMessage, s.handleSetTaskState))
	// Sleep: the nightly tidy-up of stale tasks and the pet's one-shot sessions.
	mux.HandleFunc("GET /api/v1/audit", authed(store.PermReadSession, s.handleAuditLog))
	mux.HandleFunc("GET /api/v1/sleep/runs", authed(store.PermReadSession, s.handleSleepRuns))
	mux.HandleFunc("GET /api/v1/sleep/runs/{run}/events", authed(store.PermReadSession, s.handleSleepRunEvents))
	mux.HandleFunc("GET /api/v1/sleep", authed(store.PermReadSession, s.handleSleepStatus))
	mux.HandleFunc("POST /api/v1/sleep/run", authed(store.PermSendMessage, s.handleSleepRun))
	mux.HandleFunc("POST /api/v1/sleep/undo", authed(store.PermSendMessage, s.handleSleepUndo))
	mux.HandleFunc("GET /api/v1/sleep/skills", authed(store.PermReadSession, s.handleSkillDrafts))
	mux.HandleFunc("POST /api/v1/sleep/skills/mine", authed(store.PermSendMessage, s.handleSkillMine))
	mux.HandleFunc("POST /api/v1/sleep/skills/{id}/approve", authed(store.PermSendMessage, s.handleSkillApprove))
	mux.HandleFunc("POST /api/v1/sleep/skills/{id}/reject", authed(store.PermSendMessage, s.handleSkillReject))
	mux.HandleFunc("GET /api/v1/skills/file", authed(store.PermReadSession, s.handleSkillFile))
	// The Library, grouped by folder and paginated per group.
	mux.HandleFunc("GET /api/v1/library/skills", authed(store.PermReadSession, s.handleLibrarySkills))
	mux.HandleFunc("GET /api/v1/library/memories", authed(store.PermReadSession, s.handleLibraryMemories))
	mux.HandleFunc("GET /api/v1/sessions/{id}/instructions", sessionAuthed(store.PermReadSession, s.handleSessionInstructions))
	// Project files, for the composer's `@` mentions. Same arrangement as
	// skills: the protocol does not list them, so the Manager reads the disk.
	mux.HandleFunc("GET /api/v1/sessions/{id}/files", sessionAuthed(store.PermReadSession, s.handleSessionFiles))
	mux.HandleFunc("POST /api/v1/sessions/{id}/model", sessionAuthed(store.PermSendMessage, s.handleSetModel))

	mux.HandleFunc("GET /api/v1/sessions/{id}/metadata", sessionAuthed(store.PermReadSession, s.handleGetMetadata))
	mux.HandleFunc("PATCH /api/v1/sessions/{id}/metadata", sessionAuthed(store.PermManageMetadata, s.handlePatchMetadata))

	mux.HandleFunc("GET /api/v1/groups", authed(store.PermReadServer, s.handleListGroups))
	mux.HandleFunc("POST /api/v1/groups", authed(store.PermManageMetadata, s.handleCreateGroup))
	mux.HandleFunc("PATCH /api/v1/groups/{id}", authed(store.PermManageMetadata, s.handlePatchGroup))
	mux.HandleFunc("POST /api/v1/groups/{id}/move", authed(store.PermManageMetadata, s.handleMoveGroup))
	mux.HandleFunc("DELETE /api/v1/groups/{id}", authed(store.PermManageMetadata, s.handleDeleteGroup))
	mux.HandleFunc("POST /api/v1/groups/reorder", authed(store.PermManageMetadata, s.handleReorderGroups))
	mux.HandleFunc("POST /api/v1/sessions/{id}/group", sessionAuthed(store.PermManageMetadata, s.handleAssignSession))

	mux.HandleFunc("GET /api/v1/projects", authed(store.PermReadServer, s.handleListProjects))

	// Claude Code, the second runtime. Separate from the jcode session routes
	// because it is a different shape of thing: a process per turn rather than
	// a bridge to attach to. See internal/api/claude.go.
	mux.HandleFunc("GET /api/v1/claude/status", authed(store.PermReadServer, s.handleClaudeStatus))
	// Same question for the third runtime; see internal/api/codex.go.
	mux.HandleFunc("GET /api/v1/codex/status", authed(store.PermReadServer, s.handleCodexStatus))
	// The Terminal runtime: an interactive shell confined to the caller's
	// workspace. See terminal.go for the three rules that hold it there.
	mux.HandleFunc("GET /api/v1/terminal/status", authed(store.PermReadServer, s.handleTerminalStatus))
	mux.HandleFunc("POST /api/v1/terminal/sessions", authed(store.PermSendMessage, s.handleCreateTerminal))
	mux.HandleFunc("DELETE /api/v1/terminal/sessions/{id}", sessionAuthed(store.PermSendMessage, s.handleCloseTerminal))
	mux.HandleFunc("GET /ws/terminal/{id}", s.handleTerminalSocket)
	mux.HandleFunc("POST /api/v1/codex/sessions", authed(store.PermSendMessage, s.handleCreateCodexSession))
	mux.HandleFunc("POST /api/v1/codex/sessions/{id}/message", sessionAuthed(store.PermSendMessage, s.handleCodexMessage))
	mux.HandleFunc("POST /api/v1/codex/sessions/{id}/interrupt", sessionAuthed(store.PermInterrupt, s.handleCodexInterrupt))
	// How replies should be written. A Manager-wide setting, not per session.
	mux.HandleFunc("GET /api/v1/reply-style", authed(store.PermReadServer, s.handleGetReplyStyle))
	// Sending permission, not server management: this changes how an agent
	// words a reply, which is a preference of whoever is doing the work rather
	// than an administrative act. Gated on MANAGE_SERVER, an operator saw a
	// toggle in their own preferences that answered 403 every time.
	mux.HandleFunc("PUT /api/v1/reply-style", authed(store.PermSendMessage, s.handleSetReplyStyle))
	mux.HandleFunc("GET /api/v1/claude/sessions", authed(store.PermReadSession, s.handleListClaudeSessions))
	mux.HandleFunc("POST /api/v1/claude/sessions", authed(store.PermSendMessage, s.handleCreateClaudeSession))
	mux.HandleFunc("GET /api/v1/claude/sessions/{id}/history", sessionAuthed(store.PermReadSession, s.handleClaudeHistory))
	mux.HandleFunc("POST /api/v1/claude/sessions/{id}/message", sessionAuthed(store.PermSendMessage, s.handleClaudeMessage))
	mux.HandleFunc("POST /api/v1/claude/sessions/{id}/interrupt", sessionAuthed(store.PermInterrupt, s.handleClaudeInterrupt))
	mux.HandleFunc("POST /api/v1/projects", authed(store.PermManageProject, s.handleCreateProject))
	mux.HandleFunc("DELETE /api/v1/projects/{id}", authed(store.PermManageProject, s.handleDeleteProject))

	mux.HandleFunc("GET /api/v1/users", authed(store.PermManageUsers, s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", authed(store.PermManageUsers, s.handleCreateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", authed(store.PermManageUsers, s.handleDeleteUser))
	// PATCH rather than PUT: this changes one field on an account, and a PUT
	// would imply the body replaces the whole user.
	mux.HandleFunc("PATCH /api/v1/users/{id}/role", authed(store.PermManageUsers, s.handleSetUserRole))

	mux.HandleFunc("GET /ws", s.handleWebSocket)

	/*
	 * An unknown API route is 404 JSON, not the single-page app.
	 *
	 * The "/" pattern below is the SPA fallback, and it matched anything not
	 * routed above -- including /api/v1/... . So a request to an endpoint that
	 * does not exist, or that was renamed, came back 200 with an HTML body. A
	 * client checking the status code reads that as success: DELETE on a
	 * session returned 200 and deleted nothing, which is how 41 sessions
	 * accumulated from a script that believed it was cleaning up after itself.
	 *
	 * Registered before the catch-all because ServeMux prefers the more
	 * specific pattern regardless of registration order; it is written here
	 * for a reader.
	 */
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		// INVALID_INPUT, not SESSION_NOT_FOUND: the request named an endpoint
		// that does not exist, and a client told its session was gone would
		// navigate away from a session that is perfectly fine.
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"No such endpoint: "+r.Method+" "+r.URL.Path, nil)
	})

	if webFS != nil {
		mux.Handle("/", webFS)
	}

	s.routes = s.withMiddleware(mux)
	// What a paired phone reaches, through DeviceHandler's gate.
	s.phoneApp = s.routes
	// Compression is for the network only: the app's own route calls (s.routes) send no Accept-Encoding anyway.
	return withGzip(s.routes)
}

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		s.requestCount.Add(1)

		id, err := store.NewToken()
		if err != nil {
			id = "req"
		}
		id = "req_" + id[:12]
		ctx := context.WithValue(r.Context(), ctxRequestID, id)
		r = r.WithContext(ctx)
		w.Header().Set("X-Request-Id", id)
		// Every change leaves a row in the audit trail (audit.go).
		w, r, auditDone := s.auditStart(w, r, id)
		defer auditDone()

		if origin := r.Header.Get("Origin"); origin != "" {
			// Same-origin first: a page may only talk to the server that served
			// it, whatever address that turned out to be. See sameOrigin.
			if !sameOrigin(origin, r.Host) && !s.originAllowed(origin) {
				// An unknown origin is refused rather than echoed back, which is
				// what keeps a hostile page from driving the local API.
				s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "This origin is not allowed.", errors.New("origin "+origin))
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		/**
		 * A panicking handler answers 500 instead of dropping the connection.
		 *
		 * Go's default is to kill the goroutine and close the socket with no
		 * response, which a browser shows as a network error: no status, no
		 * request id, nothing to search the logs for. Three separate nil-pointer
		 * bugs in these handlers have presented that way, and each was found by
		 * a test that happened to touch the route rather than by anyone using
		 * it.
		 *
		 * This does not make a panic acceptable. It makes it visible, and
		 * logged with the request id, which is what turns "the page broke" into
		 * a line in the journal. The individual nil checks stay: this is the
		 * floor, not the fix.
		 */
		defer func() {
			if recovered := recover(); recovered != nil {
				s.Log.Error("handler panicked",
					"requestId", id,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", recovered,
					"stack", string(debug.Stack()))
				s.fail(w, r, http.StatusInternalServerError, sessions.CodeUnknown,
					"Something went wrong handling that request.", nil)
			}
		}()

		next.ServeHTTP(w, r)

		// Structured logging without prompts, responses, or tool arguments.
		s.Log.Debug("request",
			"requestId", id,
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start))
	})
}

// AppOrigins are the origins the packaged desktop and Android apps load from.
//
// A Tauri v2 webview is not served by the Manager, it is served by the app
// bundle, so its requests are genuinely cross-origin and carry one of these
// fixed origins. They are constants of the platform rather than anything a
// remote page can choose: a website cannot cause a browser to send
// `Origin: tauri://localhost`, because the browser sets that header itself from
// the document's real origin. So allowing them admits our own app without
// widening what a hostile page can do.
//
// They are always allowed rather than gated behind a flag, because the desktop
// app has no way to pass a flag to a Manager the user started themselves, and a
// first run that fails with an opaque 403 is the worst version of this.
var AppOrigins = []string{
	// macOS, Linux, iOS: a custom scheme.
	"tauri://localhost",
	// Windows and Android: a real http origin on a reserved hostname.
	"http://tauri.localhost",
	"https://tauri.localhost",
}

/*
 * sameOrigin reports whether the request came from the page this server served.
 *
 * The allowlist is built from the addresses the machine can see, which on a
 * cloud instance is the private IP: the public one is NAT'd in and appears
 * nowhere in the interface list. So the Manager served its own UI happily and
 * then refused that page's own asset and API requests with 403 "This origin is
 * not allowed", which reads as a bug in the app rather than a configuration
 * gap. Reported from EC2 as a 403 on /assets/index-*.js.
 *
 * Comparing Origin against the Host the browser used closes that without
 * widening anything: a request whose Origin is the address it was sent to is
 * the page talking to the server that served it. A hostile page has a
 * different origin by definition, so it still fails.
 */
func sameOrigin(origin, host string) bool {
	// Belt and braces, and honestly redundant: with an empty Host the
	// comparison below is against the bare string "http://", which no browser
	// sends as an Origin. Kept because the intent should not depend on that
	// staying true, and removing it changes no test either way.
	if host == "" {
		return false
	}
	for _, scheme := range []string{"http://", "https://"} {
		if strings.EqualFold(origin, scheme+host) {
			return true
		}
	}
	return false
}

func (s *Server) originAllowed(origin string) bool {
	for _, allowed := range s.AllowedOrigins {
		if strings.EqualFold(allowed, origin) {
			return true
		}
	}
	for _, allowed := range AppOrigins {
		if strings.EqualFold(allowed, origin) {
			return true
		}
	}
	return false
}

// requireAuth authenticates the bearer token and checks the permission.
func (s *Server) requireAuth(permission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		/**
		 * Local trust: the machine is the credential.
		 *
		 * Checked before the token rather than as a fallback after it, so a
		 * stale or malformed Authorization header left over from a previous
		 * web session cannot turn into a 401 on a desktop app that never asks
		 * for one.
		 *
		 * The permission check is deliberately skipped rather than run against
		 * a synthetic role. There is one person here and they own the machine;
		 * inventing an account to check them against would be theatre, and a
		 * role that could be got wrong.
		 */
		if s.LocalTrust {
			who := localUser()
			// A paired phone is served as the person at the Mac, but it is not the Mac (see workspaceFor).
			who.ViaPhone, _ = r.Context().Value(ctxViaPhone).(bool)
			auditNote(r.Context(), who)
			next(w, r.WithContext(context.WithValue(r.Context(), ctxUser, who)))
			return
		}

		token := bearerToken(r)
		if token == "" {
			s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "Authentication is required.", nil)
			return
		}
		user, err := s.Store.UserByToken(r.Context(), token)
		if err != nil {
			if errors.Is(err, store.ErrUserNotFound) {
				s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "The token is not valid.", nil)
				return
			}
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not verify the token.", err)
			return
		}
		if !store.Can(user.Role, permission) {
			s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Your role does not allow this action.", nil)
			return
		}
		if s.Inbox != nil && s.Inbox.AdminOnly && adminOnlyInboxPath(r.URL.Path) && !store.Can(user.Role, store.PermManageServer) {
			s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Only the instance owner can use this Manager's inbox.", nil)
			return
		}
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = s.Store.TouchUser(ctx, id)
		}(user.ID)

		auditNote(r.Context(), user)
		next(w, r.WithContext(context.WithValue(r.Context(), ctxUser, user)))
	}
}

/**
 * requireSessionAccess is requireAuth plus "and this session is yours".
 *
 * Wrapping rather than checking inside each handler, because there are thirty
 * session routes and a boundary enforced thirty times is a boundary with a
 * hole in it. That is not hypothetical here: force-push was gated on the wrong
 * permission and let a read-only account write, precisely because one route
 * was considered on its own.
 *
 * The session id comes from the path, so every route that takes `{id}` is
 * covered by construction. A route added later without this wrapper is caught
 * by TestEverySessionRouteChecksOwnership, which walks the mux rather than
 * trusting a list.
 */
func (s *Server) requireSessionAccess(permission string, next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(permission, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			next(w, r)
			return
		}

		user := userFrom(r.Context())
		allowed, err := s.Store.CanSeeSession(r.Context(), user, "local", id)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError,
				"Could not check access to that session.", err)
			return
		}
		if !allowed {
			/**
			 * Not found, not forbidden.
			 *
			 * A 403 confirms the session exists, which is a fact about someone
			 * else's work. The cost is that a typo and a real session someone
			 * cannot see look identical — worth paying, because the id is the
			 * only thing protecting it and a "yes, that exists" is a probe
			 * oracle.
			 */
			s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound,
				"No such session.", nil)
			return
		}
		next(w, r)
	})
}

func bearerToken(r *http.Request) string {
	return bearerTokenFrom(r)
}

// withOptionalUser attaches the caller when a valid token is present and
// otherwise carries on unauthenticated.
//
// Registration needs exactly this: the first account has nobody to authorise it,
// while every later one must be created by an administrator. Requiring a token
// would make the first account impossible; not looking for one would let anyone
// reaching the port enrol themselves.
func (s *Server) withOptionalUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerTokenFrom(r)
		if token == "" {
			next(w, r)
			return
		}
		user, err := s.Store.UserByToken(r.Context(), token)
		if err != nil {
			// An invalid token is treated as none. The handler decides whether
			// being anonymous is allowed, which keeps that judgement in one place.
			next(w, r)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxUser, user)))
	}
}

func bearerTokenFrom(r *http.Request) string {
	if header := r.Header.Get("Authorization"); header != "" {
		if after, ok := strings.CutPrefix(header, "Bearer "); ok {
			return strings.TrimSpace(after)
		}
	}
	// The WebSocket API cannot set headers from the browser, so a query token is
	// accepted for that upgrade path only.
	if r.URL.Path == "/ws" || r.URL.Path == "/ws/voice" {
		return strings.TrimSpace(r.URL.Query().Get("token"))
	}
	return ""
}
