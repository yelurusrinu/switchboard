package api

import (
	"context"
	"encoding/json"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/codex"
	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

/**
 * Agent sessions get Dispatch's own tools (MCP Phase 0, step 3).
 *
 * One built-in client, "Agent sessions", read-only to start: an agent you
 * handed an email to can look up the thread, the person and your tasks.
 * Raising it (to change, or to send-with-approval) is the person's choice in
 * Preferences → AI access. Its token lives in the keychain; Claude Code and
 * Codex turns started by Dispatch get the server through their own flags,
 * so no config file of theirs is edited.
 */

const agentsClientName = "Agent sessions"
const agentsTokenKey = "mcp:agents-token"

// Secrets is the part of the keychain this needs.
type tokenStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

type agentMCP struct {
	token    string
	bridge   string // the server binary, which also runs `mcp`
	endpoint string
	cfgPath  string // Claude Code's --mcp-config file
}

// EnableAgentMCP wires agent sessions to the MCP server. Called once at
// start on the desktop, where s.Inbox's keychain is available.
func (s *Server) EnableAgentMCP(ctx context.Context, secrets tokenStore, addr string) error {
	token, err := s.agentsToken(ctx, secrets)
	if err != nil || token == "" {
		return err // turned off in Preferences → AI access: agents get nothing
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	a := &agentMCP{token: token, bridge: exe, endpoint: "http://" + addr + "/mcp"}
	// A private file for Claude Code: it holds the token, so 0600 in the
	// app's own folder, rewritten at each start.
	dir, err := os.UserConfigDir()
	if err == nil {
		dir = brand.DataDir(dir)
		_ = os.MkdirAll(dir, 0o700)
		a.cfgPath = filepath.Join(dir, "agent-mcp.json")
		cfg := map[string]any{"mcpServers": map[string]any{"dispatch": map[string]any{
			"command": a.bridge, "args": []string{"mcp"},
			"env": map[string]string{"DISPATCH_MCP_TOKEN": token, "DISPATCH_MCP_URL": a.endpoint},
		}}}
		raw, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(a.cfgPath, raw, 0o600); err != nil {
			a.cfgPath = ""
		}
	}
	if a.cfgPath != "" {
		claudecode.ExtraArgs = func() []string { return []string{"--mcp-config", a.cfgPath} }
	}
	codex.ExtraArgs = func() []string {
		q := func(v string) string { b, _ := json.Marshal(v); return string(b) }
		return []string{
			"-c", "mcp_servers.dispatch.command=" + q(a.bridge),
			"-c", `mcp_servers.dispatch.args=["mcp"]`,
			"-c", "mcp_servers.dispatch.env.DISPATCH_MCP_TOKEN=" + q(token),
			"-c", "mcp_servers.dispatch.env.DISPATCH_MCP_URL=" + q(a.endpoint),
		}
	}
	sandbox.SetMailHint(true)
	registerWithJcode(exe)
	return nil
}

// registerWithJcode adds Dispatch to jcode's own MCP servers (~/.jcode/mcp.json), so a jcode agent has the Inbox's tools
// on any Mac and not only where someone added the entry by hand. The entry holds no secret: `mcp --agent` reads the
// token from the keychain. Other servers in the file are left exactly as they were, and an entry the person already has
// (even a changed one) is kept.
func registerWithJcode(exe string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	_ = addJcodeMCPServer(filepath.Join(home, ".jcode", "mcp.json"), exe)
}

func addJcodeMCPServer(path, exe string) error {
	cfg := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return err // not ours to repair
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	servers, _ := cfg["servers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if _, have := servers["dispatch"]; have {
		return nil
	}
	servers["dispatch"] = map[string]any{"command": exe, "args": []string{"mcp", "--agent"}, "env": map[string]string{}, "shared": true}
	cfg["servers"] = servers
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}

// agentsToken returns the agent client's token, making the client (read
// only) and the token the first time, and a fresh token if the keychain
// lost it or the client was revoked and re-allowed.
func (s *Server) agentsToken(ctx context.Context, secrets tokenStore) (string, error) {
	c, err := s.Store.MCPClientByName(ctx, agentsClientName)
	if err != nil {
		var token string
		_, token, err = s.Store.AddMCPClient(ctx, agentsClientName, string(mcp.Read), true)
		if err != nil {
			return "", err
		}
		_ = secrets.Set(agentsTokenKey, token)
		return token, nil
	}
	if token, err := secrets.Get(agentsTokenKey); err == nil && strings.HasPrefix(token, "dmcp_") {
		if live, err := s.Store.MCPClientByToken(ctx, token); err == nil && live.ID == c.ID {
			return token, nil
		}
	}
	if c.RevokedAt != "" {
		return "", nil // turned off by the person: keep it off
	}
	token, err := s.Store.RotateMCPClientToken(ctx, c.ID)
	if err != nil {
		return "", err
	}
	_ = secrets.Set(agentsTokenKey, token)
	return token, nil
}
