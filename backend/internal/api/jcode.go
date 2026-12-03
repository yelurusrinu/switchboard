package api

import (
	"errors"
	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"net/http"
	"runtime"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/insights"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

// The jcode installation itself, as opposed to the sessions inside it.
//
// These endpoints are the only ones that must keep working when jcode is
// missing, because they are what the onboarding screen is built from: the
// Manager no longer exits when the bridge cannot be reached, so there is a
// server up to answer "what is wrong and has it been fixed yet".

// jcodeStatus is what onboarding needs to know about the installation.
type jcodeStatus struct {
	Installed       bool   `json:"installed"`
	Version         string `json:"version,omitempty"`
	ConnectionState string `json:"connectionState"`
	BridgeOwned     bool   `json:"bridgeOwned"`
	// Platform is the OS the server runs on, and InstallCommands what the install buttons run there.
	Platform        string            `json:"platform"`
	InstallCommands map[string]string `json:"installCommands"`
}

// jcodeStatusNow reads the current installation state.
//
// Installed is derived from the start error rather than from the connection,
// because the two failures need different screens: a missing binary asks the
// user to install jcode, while a binary that is present but unreachable asks
// them to try again. Anything other than ErrJcodeNotInstalled means jcode is
// there and something else went wrong.
func (s *Server) jcodeStatusNow() jcodeStatus {
	if s.Sessions == nil {
		return jcodeStatus{ConnectionState: "DISCONNECTED", Platform: runtime.GOOS, InstallCommands: InstallCommands()}
	}
	info := s.Sessions.ServerInfo()
	return jcodeStatus{
		Platform:        runtime.GOOS,
		InstallCommands: InstallCommands(),
		Installed:       !errors.Is(s.Sessions.StartError(), harness.ErrJcodeNotInstalled),
		Version:         info.JcodeVersion,
		ConnectionState: info.ConnectionState,
		BridgeOwned:     info.BridgeOwned,
	}
}

func (s *Server) handleJcodeStatus(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.jcodeStatusNow())
}

// handleJcodeRecheck retries the connection the Manager makes at startup, which
// is what the onboarding screen's "Recheck" needs once jcode has been installed.
//
// A failed reconnect is not a failed request. "jcode is still not installed" is
// the answer the caller asked for, and it is in the body as installed and
// connectionState; reporting it as a 5xx would leave the UI unable to say what
// it found. Only the caller's own request giving up is an HTTP failure.
func (s *Server) handleJcodeRecheck(w http.ResponseWriter, r *http.Request) {
	if s.Sessions == nil {
		s.writeJSON(w, http.StatusOK, s.jcodeStatusNow())
		return
	}
	if s.needsJcode(w, r) {
		return
	}
	if err := s.Sessions.Reconnect(r.Context()); err != nil {
		s.Log.Debug("jcode recheck did not connect", "error", err)
		if ctxErr := r.Context().Err(); ctxErr != nil {
			s.fail(w, r, http.StatusGatewayTimeout, sessions.CodeTimeout, "The recheck did not finish in time.", ctxErr)
			return
		}
	}
	s.writeJSON(w, http.StatusOK, s.jcodeStatusNow())
}

// handleJcodeAuth reports per-provider credential status.
//
// Read through the CLI, not the harness: protocol v1 has no auth-status or
// list-providers request at all. See internal/insights/auth.go.
func (s *Server) handleJcodeAuth(w http.ResponseWriter, r *http.Request) {
	report, err := s.authStatusFetcher().Get(r.Context())
	if err != nil {
		// Usually jcode is simply not installed, which is exactly the state this
		// endpoint exists to help resolve. An explicitly empty list plus a reason
		// lets the UI say so rather than implying no provider is configured.
		s.Log.Debug("jcode auth status failed", "error", err)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"providers":    []insights.ProviderAuth{},
			"anyAvailable": false,
			"error":        "Provider sign-in status is not available right now.",
		})
		return
	}
	s.writeJSON(w, http.StatusOK, report)
}

/**
 * needsJcode reports the absence of a bridge, and answers the request if so.
 *
 * "jcode is not installed" is a supported state, not a broken one: the Manager
 * serves its UI, lists Claude Code and Codex sessions, and says so on the
 * setup screen. These handlers dereferenced s.Sessions regardless and panicked
 * with a nil pointer, turning that state into a 500 and a stack trace. The
 * same bug was fixed in handleInterrupt last week; this is the rest of the
 * family.
 */
func (s *Server) needsJcode(w http.ResponseWriter, r *http.Request) bool {
	if s.Sessions != nil {
		return false
	}
	s.fail(w, r, http.StatusConflict, sessions.CodeJcodeNotInstalled,
		"jcode is not available on this machine.", nil)
	return true
}

func (s *Server) handleSetProviderKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey string `json:"apiKey"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	key := strings.TrimSpace(body.APIKey)
	if key == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "An API key is required.", nil)
		return
	}
	// After validation, not before: a blank key is wrong whether or not jcode
	// is installed, and answering "jcode is not available" to a malformed
	// request sends the caller to fix something that is not broken.
	if s.needsJcode(w, r) {
		return
	}
	if err := s.Sessions.SetAPIKey(r.Context(), r.PathValue("id"), key); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"configured": true})
}

func (s *Server) handleClearProviderKey(w http.ResponseWriter, r *http.Request) {
	if s.needsJcode(w, r) {
		return
	}
	if err := s.Sessions.ClearAPIKey(r.Context(), r.PathValue("id")); err != nil {
		s.failFromHarness(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"configured": false})
}

func (s *Server) authStatusFetcher() *insights.AuthStatusFetcher {
	if s.AuthStatus != nil {
		return s.AuthStatus
	}
	return defaultAuthStatusFetcher
}

// defaultAuthStatusFetcher is process-wide so a polling onboarding screen forks
// one jcode per cache period rather than one per request.
var defaultAuthStatusFetcher = insights.NewAuthStatusFetcher("")

// jcodeCommand is what to run for jcode. On Windows that is the copy the app downloaded into its own folder, so no
// sign-in, update or one-off run depends on PATH (which a freshly started app does not have right). Elsewhere it is
// plain "jcode".
func jcodeCommand() string { return jcodeinstall.Resolve("jcode") }
