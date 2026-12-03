package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is who is calling, and how far they may go.
type Client struct {
	ID      string
	Name    string
	MaxRisk Risk
}

// Hooks are what the server needs from the app: who a token is, how a send
// is held for approval, and where calls are recorded.
type Hooks interface {
	Authenticate(ctx context.Context, token string) (Client, error)
	// Hold stores a send for the person's yes and returns its id.
	Hold(ctx context.Context, c Client, t *Tool, args map[string]any) (string, error)
	// Decision reports a held send's outcome once decided.
	Decision(ctx context.Context, id string) (status, result string, decided bool)
	// Record notes one call. Never given the arguments.
	Record(ctx context.Context, c Client, tool string, risk Risk, outcome string, took time.Duration)
}

// Server speaks MCP (JSON-RPC 2.0) over Streamable HTTP: one POST per
// message or batch, a JSON answer. No server-initiated stream: the tools
// list does not change while the app runs.
type Server struct {
	Registry *Registry
	Hooks    Hooks
	Name     string
	Version  string
	// HoldWait is how long a held send waits for the person before the
	// call returns "waiting for approval". Default 25 s.
	HoldWait time.Duration
}

// Protocol versions this server speaks, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func rank(r Risk) int {
	switch r {
	case Read:
		return 0
	case Change:
		return 1
	case Send:
		return 2
	}
	return -1
}

// Allowed reports whether a client may use a tool at all.
func Allowed(c Client, t *Tool) bool {
	ceiling := rank(c.MaxRisk)
	// An unknown ceiling ranks -1, which is below every tool, OwnWork included.
	if ceiling < 0 {
		return false
	}
	// A read-only client may write the person's own notes, never anything that reaches out.
	if t.OwnWork && t.Risk == Change {
		return true
	}
	return rank(t.Risk) <= ceiling
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// ServeHTTP handles POST /mcp.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST JSON-RPC messages here", http.StatusMethodNotAllowed)
		return
	}
	c, err := s.Hooks.Authenticate(r.Context(), bearer(r))
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="dispatch"`)
		http.Error(w, "a Dispatch MCP token is required (Preferences → AI access)", http.StatusUnauthorized)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, "could not read the request", http.StatusBadRequest)
		return
	}
	out, status := s.Handle(r.Context(), c, raw)
	if out == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

// Handle answers one JSON-RPC message or batch. A nil body means nothing to
// send back (only notifications); the status is then 202.
func (s *Server) Handle(ctx context.Context, c Client, raw []byte) ([]byte, int) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var batch []rpcRequest
		if err := json.Unmarshal(raw, &batch); err != nil {
			b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			return b, http.StatusOK
		}
		var answers []rpcResponse
		for _, req := range batch {
			if resp := s.one(ctx, c, req); resp != nil {
				answers = append(answers, *resp)
			}
		}
		if len(answers) == 0 {
			return nil, http.StatusAccepted
		}
		b, _ := json.Marshal(answers)
		return b, http.StatusOK
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
		return b, http.StatusOK
	}
	resp := s.one(ctx, c, req)
	if resp == nil {
		return nil, http.StatusAccepted
	}
	b, _ := json.Marshal(resp)
	return b, http.StatusOK
}

func (s *Server) one(ctx context.Context, c Client, req rpcRequest) *rpcResponse {
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "2.0" || req.Method == "" {
		if notification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{-32600, "invalid request"}}
	}
	if notification {
		return nil // notifications/initialized, cancelled, …: nothing to answer
	}
	result, rerr := s.dispatch(ctx, c, req)
	if rerr != nil {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: rerr}
	}
	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func (s *Server) dispatch(ctx context.Context, c Client, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := protocolVersions[0]
		for _, v := range protocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": s.Name, "version": s.Version},
			"instructions": "Dispatch's own tools: the person's Inbox (Gmail, Outlook, Slack, Teams), tasks and agent sessions, on their Mac. " +
				"Read tools run at once. Tools that change something can be undone in Dispatch. Tools that send or reach other people are held until the person approves them in Dispatch; " +
				"when a call says it is waiting for approval, tell the person and check later with approval_status. " +
				"When you produce something the person will keep, re-read or share (a plan, a report, a runbook, a summary, a page of HTML), save it with doc_save: it shows in Dispatch under Docs. " +
				"Save the whole document, and call doc_save again with the same doc_id to revise it. Ordinary answers stay in the chat. " +
				"If you do not know your Dispatch session id, leave session_id out: the person can file the doc under a session in one click.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		var tools []map[string]any
		for _, t := range s.Registry.List(func(t *Tool) bool { return Allowed(c, t) }) {
			desc := t.Description
			if t.Risk == Send {
				desc += " Held until the person approves it in Dispatch."
			}
			tools = append(tools, map[string]any{
				"name":        t.Name,
				"title":       t.Title,
				"description": desc,
				"inputSchema": t.InputSchema(),
				"annotations": map[string]any{
					"title":           t.Title,
					"readOnlyHint":    t.Risk == Read,
					"destructiveHint": t.Risk == Send,
					"openWorldHint":   t.Risk == Send,
				},
			})
		}
		if tools == nil {
			tools = []map[string]any{}
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		t, ok := s.Registry.Get(p.Name)
		if !ok {
			return nil, &rpcError{-32602, "unknown tool: " + p.Name}
		}
		return s.call(ctx, c, t, p.Arguments), nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

func toolResult(text string, data any, isError bool) map[string]any {
	content := []map[string]any{{"type": "text", "text": text}}
	if data != nil {
		// The data as text too: structuredContent is newer in MCP and many
		// clients (jcode, older Claude Desktop) give the model only the
		// text content, which then said "3 match(es)" with nothing to read.
		if raw, err := json.Marshal(data); err == nil && string(raw) != "null" {
			body := string(raw)
			if len(body) > maxDataText {
				body = body[:maxDataText] + "… (truncated; narrow the query)"
			}
			content = append(content, map[string]any{"type": "text", "text": body})
		}
	}
	out := map[string]any{"content": content, "isError": isError}
	if data != nil {
		out["structuredContent"] = map[string]any{"result": data}
	}
	return out
}

// maxDataText caps the data repeated as text (about 15k tokens).
const maxDataText = 60_000

func (s *Server) call(ctx context.Context, c Client, t *Tool, rawArgs map[string]any) map[string]any {
	started := time.Now()
	record := func(outcome string) { s.Hooks.Record(ctx, c, t.Name, t.Risk, outcome, time.Since(started)) }
	if !Allowed(c, t) {
		record("denied")
		return toolResult("This client may not use "+t.Name+" (it is allowed up to "+string(c.MaxRisk)+"). The person can change that in Dispatch → Preferences → AI access.", nil, true)
	}
	args, err := t.Validate(rawArgs)
	if err != nil {
		record("invalid")
		return toolResult(err.Error(), nil, true)
	}
	if t.Risk == Send {
		id, err := s.Hooks.Hold(ctx, c, t, args)
		if err != nil {
			record("error")
			return toolResult("Could not ask for approval: "+err.Error(), nil, true)
		}
		wait := s.HoldWait
		if wait <= 0 {
			wait = 25 * time.Second
		}
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			if status, result, done := s.Hooks.Decision(ctx, id); done {
				record(status)
				switch status {
				case "done":
					return toolResult(result, map[string]any{"approval": id, "status": status}, false)
				case "declined":
					return toolResult("The person declined this in Dispatch. Do not send it again unless they ask.", map[string]any{"approval": id, "status": status}, true)
				default:
					return toolResult("Approved, but it failed: "+result, map[string]any{"approval": id, "status": status}, true)
				}
			}
			select {
			case <-ctx.Done():
				record("held")
				return toolResult("Waiting for the person to approve it in Dispatch (approval "+id+").", map[string]any{"approval": id, "status": "pending"}, false)
			case <-time.After(400 * time.Millisecond):
			}
		}
		record("held")
		return toolResult("Waiting for the person to approve it in Dispatch (approval "+id+"). Check later with approval_status.", map[string]any{"approval": id, "status": "pending"}, false)
	}
	res, err := t.Run(ctx, args)
	if err != nil {
		record("error")
		return toolResult(err.Error(), nil, true)
	}
	record("ok")
	return toolResult(res.Text, res.Data, false)
}

// ErrUnauthorized is a missing or unknown token.
var ErrUnauthorized = errors.New("unauthorized")
