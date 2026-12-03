package api

/**
 * The Terminal runtime.
 *
 * A fourth kind of session beside jcode, Claude Code and Codex: an interactive
 * shell, in a folder inside the caller's workspace, streamed to the browser
 * over its own WebSocket.
 *
 * Three rules hold it inside that workspace, in order of strength:
 *
 *   1. Where it may start: the folder goes through resolveWithinWorkspace, the
 *      same resolver browse, clone and session creation use.
 *   2. Where it can reach once running: internal/terminal confines the shell
 *      with bubblewrap (Linux) or sandbox-exec (macOS) to the workspace, and
 *      builds its environment from scratch.
 *   3. Whether it runs at all: on a multi-user server a terminal that cannot
 *      be confined is refused (terminal.Policy). Only the single-user desktop
 *      app may fall back, and it says so on screen.
 *
 * Who may attach: the owner, anyone the session is shared with, and the super
 * administrator, through the same CanSeeSession check as every other session.
 * Writing to a terminal is SEND_MESSAGE, reading it is READ_SESSION.
 */

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/terminal"
	"github.com/coder/websocket"
)

// terminal returns the shell manager, created on first use.
func (s *Server) terminal() *terminal.Manager {
	s.terminalOnce.Do(func() {
		s.terminalManager = terminal.NewManager(terminal.Policy{SingleUser: s.LocalTrust})
		// Forgotten shells (no output, nobody watching for 12 hours) close.
		s.terminalManager.StartIdleReaper(context.Background())
	})
	return s.terminalManager
}

func (s *Server) isTerminalSession(id string) bool {
	if s.terminalManager == nil {
		return false
	}
	_, ok := s.terminal().Get(id)
	return ok
}

// ShutdownTerminals ends every open shell, for a clean exit.
func (s *Server) ShutdownTerminals() {
	if s.terminalManager != nil {
		s.terminalManager.Shutdown()
	}
}

// terminalCapabilities says what the session page may offer for a shell:
// none of the agent controls, since there is no turn to steer or compact.
func terminalCapabilities() map[string]bool {
	return map[string]bool{
		"steer": false, "queue": false, "compact": false, "clear": false,
		"insights": false, "interrupt": false, "resume": false,
	}
}

// handleTerminalStatus reports whether a terminal can be opened here, and how
// it would be confined, so the picker can offer it honestly.
func (s *Server) handleTerminalStatus(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.terminal().Policy.Status())
}

// handleCreateTerminal opens a shell in a folder inside the caller's workspace.
func (s *Server) handleCreateTerminal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkingDir string `json:"workingDir"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	user := userFrom(r.Context())

	workspace, err := workspaceFor(user)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "You have no workspace to open a terminal in.", err)
		return
	}
	want := strings.TrimSpace(body.WorkingDir)
	if want == "" && runtime.GOOS == "windows" {
		// No folder named: your home on this computer, not the "\\" that stands for the whole machine.
		want = startingFolder(user, workspace)
	}
	dir, err := resolveWithinWorkspace(user, want)
	if err != nil {
		// Same wording as session creation, so this cannot probe the disk.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That folder is not available.", err)
		return
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError, "That directory does not exist.", err)
		return
	}

	session, err := s.terminal().Open(workspace, dir, userID(user))
	if err != nil {
		if errors.Is(err, terminal.ErrUnavailable) {
			s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeOperationRejected,
				s.terminal().Policy.Status().Reason, err)
			return
		}
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not start a shell.", err)
		return
	}
	if !session.Confined {
		s.Log.Warn("terminal opened without a sandbox (single-user app)", "session", session.ID, "dir", dir)
	}

	// "Terminal exited" is a notification like "finished" is for an agent
	// (ROADMAP T5), but only when the shell ended on its own: Close removes
	// the session before ending it, so one still registered at exit was not
	// closed from here, and closing it yourself is not news.
	go s.watchTerminalExit(session)

	// Owned like any other session, so visibility and sharing need no new rules.
	if user != nil {
		if err := s.Store.SetSessionOwner(r.Context(), "local", session.ID, user.ID, ""); err != nil {
			s.Log.Warn("could not record terminal ownership", "session", session.ID, "error", err)
		}
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"session": map[string]any{
			"sessionId":   session.ID,
			"runtime":     "terminal",
			"workingDir":  session.WorkingDir,
			"confined":    session.Confined,
			"confinement": session.Confinement,
		},
	})
}

func userID(u *store.User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

// terminalSnapshot renders a shell in the shared session Snapshot shape.
func (s *Server) terminalSnapshot(id string) map[string]any {
	if !s.isTerminalSession(id) {
		return nil
	}
	session, _ := s.terminal().Get(id)
	state := "IDLE"
	if session.Busy() {
		state = "RUNNING"
	}
	if !session.Running() {
		state = "COMPLETED"
	}
	return map[string]any{
		"sessionId":       id,
		"state":           state,
		"stateSource":     "OBSERVED",
		"connectionState": "CONNECTED",
		"runtime":         "terminal",
		"workingDir":      session.WorkingDir,
		"title":           filepath.Base(session.WorkingDir),
		"capabilities":    terminalCapabilities(),
		"provider":        "Terminal",
		"confined":        session.Confined,
		"confinement":     session.Confinement,
	}
}

// terminalSummaries lists shells for the sidebar, in the shared Summary shape.
func (s *Server) terminalSummaries() []sessions.Summary {
	if s.terminalManager == nil {
		return nil
	}
	var out []sessions.Summary
	for _, session := range s.terminal().List() {
		created := session.CreatedAt
		state := sessions.State("IDLE")
		if session.Busy() {
			state = "RUNNING"
		}
		if !session.Running() {
			state = "COMPLETED"
		}
		out = append(out, sessions.Summary{
			SessionID:   session.ID,
			ServerID:    "local",
			Runtime:     "terminal",
			Title:       filepath.Base(session.WorkingDir),
			WorkingDir:  session.WorkingDir,
			State:       state,
			RawStatus:   string(state),
			StateSource: sessions.StateSourceObserved,
			Provider:    "Terminal",
			CreatedAt:   &created,
			UpdatedAt:   &created,
			Freshness:   sessions.FreshnessLive,
		})
	}
	return out
}

// handleCloseTerminal ends a shell. Archiving a terminal does the same, since
// there is no transcript to keep.
func (s *Server) watchTerminalExit(session *terminal.Session) {
	<-session.Done()
	if _, still := s.terminal().Get(session.ID); !still || s.Bus == nil {
		return
	}
	s.Bus.Emit(events.TypeTerminalExited, session.ID, map[string]any{"exitCode": session.ExitCode()})
}

func (s *Server) handleCloseTerminal(w http.ResponseWriter, r *http.Request) {
	if !s.terminal().Close(r.PathValue("id")) {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such terminal.", nil)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"closed": true})
}

// terminalControl is a message from the browser that is not keystrokes.
type terminalControl struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

/**
 * handleTerminalSocket attaches a browser to a shell.
 *
 * Authenticated and authorised before the upgrade, like /ws: an unauthorised
 * socket must never see a byte of someone's terminal. Binary frames are raw
 * PTY bytes both ways; text frames from the browser are JSON control messages
 * (resize). Viewers without SEND_MESSAGE are attached read-only.
 */
func (s *Server) handleTerminalSocket(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	user, ok := s.socketUser(w, r)
	if !ok {
		return
	}
	allowed, err := s.Store.CanSeeSession(r.Context(), user, "local", id)
	if err != nil || !allowed {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such terminal.", err)
		return
	}
	session, found := s.terminal().Get(id)
	if !found {
		s.fail(w, r, http.StatusNotFound, sessions.CodeSessionNotFound, "No such terminal.", nil)
		return
	}
	canWrite := store.Can(user.Role, store.PermSendMessage)

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns(s.AllowedOrigins)})
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	replay, live, detach := session.Attach()
	defer detach()

	// Output: scrollback first, then live bytes, until the shell exits.
	go func() {
		defer cancel()
		if len(replay) > 0 {
			if err := conn.Write(ctx, websocket.MessageBinary, replay); err != nil {
				return
			}
		}
		for {
			select {
			case chunk, open := <-live:
				if !open {
					if !session.Running() {
						_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"exit"}`))
						conn.Close(websocket.StatusNormalClosure, "shell exited")
					} else {
						// Dropped for falling behind; the browser reconnects
						// and replays.
						conn.Close(websocket.StatusTryAgainLater, "viewer fell behind")
					}
					return
				}
				writeCtx, done := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(writeCtx, websocket.MessageBinary, chunk)
				done()
				if err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// Input: keystrokes and resizes.
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageText {
			var ctl terminalControl
			if json.Unmarshal(data, &ctl) == nil && ctl.Type == "resize" && canWrite {
				_ = session.Resize(ctl.Cols, ctl.Rows)
			}
			continue
		}
		if !canWrite {
			continue
		}
		if err := session.Write(data); err != nil {
			return
		}
	}
}

/**
 * socketUser authenticates a WebSocket upgrade the way /ws does: local trust,
 * or a token in the query string (browsers cannot set headers on a socket).
 */
func (s *Server) socketUser(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	if s.LocalTrust {
		return localUser(), true
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "Authentication is required.", nil)
		return nil, false
	}
	user, err := s.Store.UserByToken(r.Context(), token)
	if err != nil {
		s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "The token is not valid.", nil)
		return nil, false
	}
	if !store.Can(user.Role, store.PermReadSession) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Your role does not allow this.", nil)
		return nil, false
	}
	return user, true
}
