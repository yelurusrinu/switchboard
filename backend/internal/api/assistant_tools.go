package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
)

/**
 * The pet knows everything (not only the page open): its questions run with
 * Dispatch's own READ tools (inbox, sessions, tasks, calendar, people,
 * meetings) through the app's MCP server, so "anything from Priya today?"
 * works from the Sessions page. Read only, as its own client ("Dispatch
 * pet", Preferences → AI access): it can look things up itself, never
 * change or send anything.
 *
 * Doing things stays a proposal: every change and send tool is also offered
 * as an action ("tool.<name>"), shown as a card, and runs only when the
 * person approves it, through /api/v1/tools (the same path as every other
 * card). So "send Priya a Slack message" works from any page, with your yes.
 */

const petClientName = "Dispatch pet"
const petTokenKey = "mcp:pet-token"

// assistantMCP: whether the pet's MCP server is wired (its .mcp.json is
// written), and the read tools' names, filled from the registry.
// assistantMCPAllowed, set on the server, keeps the read tools to a super_admin's requests.
var assistantMCPAllowed func(ctx context.Context) bool

var assistantMCP struct {
	on    bool
	allow []string
}

// EnableAssistantMCP gives the assistant (the pet) the read tools. Called
// once at start, after the server's routes exist.
func (s *Server) EnableAssistantMCP(ctx context.Context, secrets tokenStore, addr string) error {
	token, err := s.mcpClientToken(ctx, secrets, petClientName, petTokenKey, mcp.Read)
	if err != nil || token == "" {
		assistantMCP.on, assistantMCP.allow = false, nil
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	dir := AssistantDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// jcode reads .mcp.json from the folder it runs in. The token is in it,
	// so 0600 in the assistant's own folder, rewritten at each start.
	cfg := map[string]any{"mcpServers": map[string]any{"dispatch": map[string]any{
		"command": exe, "args": []string{"mcp"},
		"env": map[string]string{"DISPATCH_MCP_TOKEN": token, "DISPATCH_MCP_URL": "http://" + addr + "/mcp"},
	}}}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), raw, 0o600); err != nil {
		return err
	}
	// The registry: built with the routes, which may come after this.
	reg := s.tools
	if reg == nil {
		reg = s.appTools()
	}
	var allow []string
	for _, t := range reg.List(func(t *mcp.Tool) bool { return t.Risk == mcp.Read }) {
		allow = append(allow, "mcp__dispatch__"+t.Name)
	}
	sort.Strings(allow)
	assistantMCP.on, assistantMCP.allow = true, allow
	return nil
}

// assistantToolArgs: jcode flags for the assistant's run. Memory always;
// the read tools when the pet has them.
func assistantToolArgs(ctx context.Context) []string {
	tools := "memory"
	if assistantHasReadTools() && (assistantMCPAllowed == nil || assistantMCPAllowed(ctx)) {
		tools += "," + strings.Join(assistantMCP.allow, ",")
		return []string{"--tool-profile", "none", "--tools", tools, "--mcp-tools", "eager"}
	}
	return []string{"--tool-profile", "none", "--tools", tools}
}

// assistantHasReadTools: the prompt says so only when they are wired.
func assistantHasReadTools() bool { return assistantMCP.on && len(assistantMCP.allow) > 0 }

// mcpClientToken is the token for a built-in client: made the first time
// (at maxRisk), kept in the keychain, rotated if lost; "" when the person
// turned the client off.
func (s *Server) mcpClientToken(ctx context.Context, secrets tokenStore, name, key string, maxRisk mcp.Risk) (string, error) {
	c, err := s.Store.MCPClientByName(ctx, name)
	if err != nil {
		var token string
		_, token, err = s.Store.AddMCPClient(ctx, name, string(maxRisk), true)
		if err != nil {
			return "", err
		}
		_ = secrets.Set(key, token)
		return token, nil
	}
	if c.RevokedAt != "" {
		return "", nil
	}
	if token, err := secrets.Get(key); err == nil && strings.HasPrefix(token, "dmcp_") {
		if live, err := s.Store.MCPClientByToken(ctx, token); err == nil && live.ID == c.ID {
			return token, nil
		}
	}
	token, err := s.Store.RotateMCPClientToken(ctx, c.ID)
	if err != nil {
		return "", err
	}
	_ = secrets.Set(key, token)
	return token, nil
}

// toolActions: every change and send tool as an action the pet can
// propose from any page ("tool.slack_message"). Run on approval through
// /api/v1/tools by the app.
func (s *Server) toolActions() []assistantAction {
	var out []assistantAction
	for _, t := range s.tools.List(func(t *mcp.Tool) bool { return t.Risk != mcp.Read }) {
		params := map[string]string{}
		for _, p := range t.Params {
			d := p.Description
			if p.Type == "array" {
				d += " (a list)"
			}
			if p.Required {
				d += " (required)"
			}
			params[p.Name] = d
		}
		out = append(out, assistantAction{Type: "tool." + t.Name, Description: t.Description, Params: params})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// withToolActions adds the tool actions the page did not already offer.
func (s *Server) withToolActions(page []assistantAction) []assistantAction {
	if s.tools == nil {
		return page
	}
	have := map[string]bool{}
	for _, a := range page {
		have[a.Type] = true
	}
	out := append([]assistantAction(nil), page...)
	for _, a := range s.toolActions() {
		if !have[a.Type] {
			out = append(out, a)
		}
	}
	return out
}
