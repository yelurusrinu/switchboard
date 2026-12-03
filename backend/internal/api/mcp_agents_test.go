package api

import (
	"context"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/codex"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// Agent sessions get a read-only client, and Claude Code and Codex turns
// get the server through their own flags; turning it off keeps it off.
func TestAgentSessionsGetReadOnlyTools(t *testing.T) {
	srv, _ := mcpTestServer(t)
	ctx := context.Background()
	t.Cleanup(func() { claudecode.ExtraArgs, codex.ExtraArgs = nil, nil })
	sec := inbox.NewMemorySecrets()
	if err := srv.EnableAgentMCP(ctx, sec, "127.0.0.1:7788"); err != nil {
		t.Fatal(err)
	}
	c, err := srv.Store.MCPClientByName(ctx, agentsClientName)
	if err != nil || c.MaxRisk != "read" || !c.Builtin {
		t.Fatalf("client: %+v %v", c, err)
	}
	tok, _ := sec.Get(agentsTokenKey)
	if live, err := srv.Store.MCPClientByToken(ctx, tok); err != nil || live.ID != c.ID {
		t.Fatalf("token does not work: %v", err)
	}
	if claudecode.ExtraArgs == nil || claudecode.ExtraArgs()[0] != "--mcp-config" {
		t.Fatal("claude turns do not get the Dispatch MCP server")
	}
	cx := strings.Join(codex.ExtraArgs(), " ")
	if !strings.Contains(cx, "mcp_servers.dispatch.command=") || !strings.Contains(cx, `args=["mcp"]`) {
		t.Fatalf("codex args: %s", cx)
	}
	// Same token next start.
	_ = srv.EnableAgentMCP(ctx, sec, "127.0.0.1:7788")
	if again, _ := sec.Get(agentsTokenKey); again != tok {
		t.Fatal("token changed on restart")
	}
	// Turned off: stays off, and agents get nothing.
	_ = srv.Store.RevokeMCPClient(ctx, c.ID)
	claudecode.ExtraArgs, codex.ExtraArgs = nil, nil
	_ = srv.EnableAgentMCP(ctx, sec, "127.0.0.1:7788")
	if claudecode.ExtraArgs != nil || codex.ExtraArgs != nil {
		t.Fatal("revoked agent access came back")
	}
}
