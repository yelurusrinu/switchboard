package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Dispatch's MCP server, wired into the app (Phase 0).
 *
 * POST /mcp is the endpoint other clients use, with a Dispatch MCP token.
 * The in-app assistant uses the same tools through /api/v1/tools, as the
 * built-in "Dispatch assistant" client: its approval card is the person's
 * yes, so its sends run when approved there.
 *
 * Loopback only, like the rest of the desktop app: the server binds
 * 127.0.0.1, and /mcp also refuses a request that came from anywhere else.
 */

const assistantClientName = "Dispatch assistant"

// mcpHooks connect the protocol server to the store.
type mcpHooks struct{ s *Server }

func (h mcpHooks) Authenticate(ctx context.Context, token string) (mcp.Client, error) {
	if !strings.HasPrefix(token, "dmcp_") {
		return mcp.Client{}, mcp.ErrUnauthorized
	}
	c, err := h.s.Store.MCPClientByToken(ctx, token)
	if err != nil {
		return mcp.Client{}, mcp.ErrUnauthorized
	}
	go h.s.Store.TouchMCPClient(context.Background(), c.ID)
	return mcp.Client{ID: c.ID, Name: c.Name, MaxRisk: mcp.Risk(c.MaxRisk)}, nil
}

func (h mcpHooks) Hold(ctx context.Context, c mcp.Client, t *mcp.Tool, args map[string]any) (string, error) {
	raw, _ := json.Marshal(args)
	summary := t.Title
	if t.Summary != nil {
		summary = t.Summary(args)
	}
	a, err := h.s.Store.AddMCPApproval(ctx, c.ID, t.Name, string(raw), summary)
	if err != nil {
		return "", err
	}
	// The app shows it at once (an approval needs the person, so it says so).
	if h.s.Bus != nil {
		h.s.Bus.Emit("approval.requested", "", map[string]string{"id": a.ID, "client": c.Name, "tool": t.Name, "summary": summary})
	}
	return a.ID, nil
}

func (h mcpHooks) Decision(ctx context.Context, id string) (string, string, bool) {
	a, err := h.s.Store.MCPApproval(ctx, id)
	if err != nil {
		return "failed", "the approval is gone", true
	}
	switch a.Status {
	case "done", "declined", "failed":
		return a.Status, a.Result, true
	}
	return a.Status, "", false
}

func (h mcpHooks) Record(ctx context.Context, c mcp.Client, tool string, risk mcp.Risk, outcome string, took time.Duration) {
	h.s.Store.AddMCPActivity(context.WithoutCancel(ctx), c.ID, tool, string(risk), outcome, took.Milliseconds())
}

// mcpServer is built once per Routes.
func (s *Server) mcpServer() *mcp.Server {
	return &mcp.Server{Registry: s.tools, Hooks: mcpHooks{s}, Name: "dispatch", Version: s.Version}
}

// loopbackOnly refuses anything that did not come from this machine.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.RemoteAddr
		if i := strings.LastIndex(host, ":"); i >= 0 {
			host = host[:i]
		}
		host = strings.Trim(host, "[]")
		// Behind Caddy every request is from loopback; Caddy always adds X-Forwarded-For.
		proxied := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" || r.Header.Get("Forwarded") != ""
		if proxied || (host != "127.0.0.1" && host != "::1" && host != "localhost") {
			http.Error(w, "Dispatch's MCP server only answers this Mac", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// assistantClient is the built-in client the ⌘J assistant runs as.
func (s *Server) assistantClient(ctx context.Context) (store.MCPClient, error) {
	if c, err := s.Store.MCPClientByName(ctx, assistantClientName); err == nil {
		return c, nil
	}
	c, _, err := s.Store.AddMCPClient(ctx, assistantClientName, string(mcp.Send), true)
	return c, err
}

// runApproved runs a held send now that the person said yes, once.
func (s *Server) runApproved(ctx context.Context, id string) (store.MCPApproval, error) {
	a, err := s.Store.MCPApproval(ctx, id)
	if err != nil {
		return a, err
	}
	if err := s.Store.ClaimMCPApproval(ctx, id, "approved"); err != nil {
		return a, err
	}
	t, ok := s.tools.Get(a.Tool)
	if !ok {
		_ = s.Store.FinishMCPApproval(ctx, id, "failed", "that action no longer exists")
		return a, errors.New("that action no longer exists")
	}
	var args map[string]any
	_ = json.Unmarshal([]byte(a.Args), &args)
	args, err = t.Validate(args)
	started := time.Now()
	var res mcp.Result
	if err == nil {
		res, err = t.Run(ctx, args)
	}
	outcome, text := "done", res.Text
	if err != nil {
		outcome, text = "failed", err.Error()
	}
	_ = s.Store.FinishMCPApproval(ctx, id, outcome, text)
	if err == nil {
		s.announceInboxChange(a.Tool)
	}
	s.Store.AddMCPActivity(ctx, a.ClientID, a.Tool, string(t.Risk), outcome, time.Since(started).Milliseconds())
	a.Status, a.Result = outcome, text
	if s.Bus != nil {
		s.Bus.Emit("approval.decided", "", map[string]string{"id": id, "status": outcome})
	}
	return a, err
}

// ── Routes for the app itself ──

// GET /api/v1/tools: the tools, for the assistant's list.
func (s *Server) handleToolsList(w http.ResponseWriter, r *http.Request) {
	type view struct {
		Name        string         `json:"name"`
		Title       string         `json:"title"`
		Description string         `json:"description"`
		Risk        mcp.Risk       `json:"risk"`
		Quiet       bool           `json:"quiet,omitempty"`
		Input       map[string]any `json:"inputSchema"`
	}
	out := []view{}
	for _, t := range s.tools.List(nil) {
		out = append(out, view{t.Name, t.Title, t.Description, t.Risk, t.Quiet, t.InputSchema()})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// POST /api/v1/tools/{name}: the assistant runs an approved call. The card
// the person pressed is the approval, so a send runs (and is recorded as
// approved) rather than being held a second time.
func (s *Server) handleToolCall(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tools.Get(r.PathValue("name"))
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such action.", nil)
		return
	}
	var body struct {
		Args map[string]any `json:"args"`
	}
	if !s.decodeLimited(w, r, &body, 1<<20) {
		return
	}
	args, err := t.Validate(body.Args)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), nil)
		return
	}
	r = r.WithContext(withCallerAuth(r.Context(), r.Header.Get("Authorization")))
	c, err := s.assistantClient(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not set up the assistant's access.", err)
		return
	}
	if c.RevokedAt != "" || !mcp.Allowed(mcp.Client{MaxRisk: mcp.Risk(c.MaxRisk)}, t) {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "The assistant is not allowed to do that (Preferences → AI access).", nil)
		return
	}
	go s.Store.TouchMCPClient(context.Background(), c.ID)
	started := time.Now()
	if t.Risk == mcp.Send {
		raw, _ := json.Marshal(args)
		summary := t.Title
		if t.Summary != nil {
			summary = t.Summary(args)
		}
		a, err := s.Store.AddMCPApproval(r.Context(), c.ID, t.Name, string(raw), summary)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not record the approval.", err)
			return
		}
		a, err = s.runApproved(r.Context(), a.ID)
		if err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"text": a.Result})
		return
	}
	res, err := t.Run(r.Context(), args)
	outcome := "ok"
	if err != nil {
		outcome = "error"
	}
	s.Store.AddMCPActivity(r.Context(), c.ID, t.Name, string(t.Risk), outcome, time.Since(started).Milliseconds())
	if err == nil {
		s.announceInboxChange(t.Name)
	}
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"text": res.Text, "data": res.Data})
}

// GET /api/v1/mcp/approvals: held sends.
func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.MCPApprovals(r.Context(), 30)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read approvals.", err)
		return
	}
	if items == nil {
		items = []store.MCPApproval{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// POST /api/v1/mcp/approvals/{id} {"decision":"approve"|"decline"}
func (s *Server) handleApprovalDecide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision string `json:"decision"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	r = r.WithContext(withCallerAuth(r.Context(), r.Header.Get("Authorization")))
	switch body.Decision {
	case "decline":
		if err := s.Store.ClaimMCPApproval(r.Context(), id, "declined"); err != nil {
			s.fail(w, r, http.StatusConflict, sessions.CodeInvalidInput, "Already decided.", err)
			return
		}
		_ = s.Store.FinishMCPApproval(r.Context(), id, "declined", "")
		if s.Bus != nil {
			s.Bus.Emit("approval.decided", "", map[string]string{"id": id, "status": "declined"})
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"status": "declined"})
	case "approve":
		a, err := s.runApproved(r.Context(), id)
		if errors.Is(err, store.ErrNotPending) {
			s.fail(w, r, http.StatusConflict, sessions.CodeInvalidInput, "Already decided.", err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"status": a.Status, "result": a.Result})
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Say approve or decline.", nil)
	}
}

// GET /api/v1/mcp/clients
func (s *Server) handleMCPClients(w http.ResponseWriter, r *http.Request) {
	if _, err := s.assistantClient(r.Context()); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read AI access.", err)
		return
	}
	items, err := s.Store.MCPClients(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read AI access.", err)
		return
	}
	activity, _ := s.Store.MCPActivityLog(r.Context(), 25)
	if activity == nil {
		activity = []store.MCPActivity{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "activity": activity, "endpoint": "http://" + r.Host + "/mcp"})
}

func validRisk(r string) bool {
	return r == string(mcp.Read) || r == string(mcp.Change) || r == string(mcp.Send)
}

// POST /api/v1/mcp/clients {"name","maxRisk"}: a new client; its token is
// returned once and never again.
func (s *Server) handleMCPClientAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		MaxRisk string `json:"maxRisk"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len(body.Name) > 60 || body.Name == assistantClientName {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Give it a short name.", nil)
		return
	}
	if !validRisk(body.MaxRisk) {
		body.MaxRisk = string(mcp.Read)
	}
	c, token, err := s.Store.AddMCPClient(r.Context(), body.Name, body.MaxRisk, false)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not add it.", err)
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"client": c, "token": token})
}

// PATCH /api/v1/mcp/clients/{id} {"maxRisk"} or {"revoke":true} or {"rotate":true}
func (s *Server) handleMCPClientPatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MaxRisk string `json:"maxRisk"`
		Revoke  bool   `json:"revoke"`
		Rotate  bool   `json:"rotate"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	switch {
	case body.Revoke:
		_ = s.Store.RevokeMCPClient(r.Context(), id)
		s.writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
	case body.Rotate:
		token, err := s.Store.RotateMCPClientToken(r.Context(), id)
		if err != nil {
			s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such client.", err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"token": token})
	case validRisk(body.MaxRisk):
		_ = s.Store.SetMCPClientRisk(r.Context(), id, body.MaxRisk)
		s.writeJSON(w, http.StatusOK, map[string]string{"maxRisk": body.MaxRisk})
	default:
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, fmt.Sprintf("Nothing to change (maxRisk is %s, %s or %s).", mcp.Read, mcp.Change, mcp.Send), nil)
	}
}

// inboxChangingTools are the tools whose result shows in the Inbox's lists: a draft made or changed, a thread
// answered, filed or finished. A tool call from an agent or the pet runs here, not in the page, so the page
// is told, or its lists (drafts, tags, groups) stay as they were until their next scheduled refresh.
var inboxChangingTools = map[string]bool{
	"inbox_reply_draft": true, "mail_draft": true, "inbox_reply": true, "mail_send": true, "inbox_forward": true,
	"inbox_done": true, "inbox_reopen": true, "inbox_snooze": true, "inbox_make_task": true, "inbox_file": true,
	"inbox_status": true, "inbox_mark_read": true, "inbox_leave_out": true, "inbox_action_run": true, "inbox_spaces_sort": true, "inbox_space_rename": true, "routine_save": true,
}

// announceInboxChange tells every open page that the Inbox changed (sessionless, so it reaches them all).
func (s *Server) announceInboxChange(tool string) {
	if s.Bus != nil && inboxChangingTools[tool] {
		s.Bus.Emit("inbox.changed", "", map[string]string{"tool": tool})
	}
}
