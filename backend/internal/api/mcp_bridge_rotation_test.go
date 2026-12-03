package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
)

// The bug: a bridge that jcode started days ago still offered the agent token
// the app issued then, and the app had since replaced it, so every call failed
// with "a Dispatch MCP token is required". This runs the real bridge against
// the app's real MCP endpoint and token store, replaces the token the way a
// restart does, and checks the bridge recovers without being restarted.
func TestAgentBridgeRecoversWhenTheAppRotatesItsToken(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	srv.Inbox = &inbox.Service{Secrets: inbox.NewMemorySecrets()}
	ts := httptest.NewServer(srv.Routes(nil))
	defer ts.Close()
	secrets := srv.Inbox.Secrets

	ctx := context.Background()
	first, err := srv.agentsToken(ctx, secrets)
	if err != nil || first == "" {
		t.Fatalf("first token: %q %v", first, err)
	}
	call := func(token string, refresh func() string) string {
		in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tasks_list","arguments":{}}}` + "\n")
		var out bytes.Buffer
		if err := mcp.BridgeWith(ctx, ts.URL+"/mcp", token, refresh, in, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	fromKeychain := func() string { v, _ := secrets.Get(agentsTokenKey); return v }

	if got := call(first, fromKeychain); strings.Contains(got, "token is required") || !strings.Contains(got, `"result"`) {
		t.Fatalf("a current token was refused:\n%s", got)
	}

	// The app restarts and issues the agent client a new token (the old one stops working).
	c, err := srv.Store.MCPClientByName(ctx, agentsClientName)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := srv.Store.RotateMCPClientToken(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.Set(agentsTokenKey, renewed); err != nil {
		t.Fatal(err)
	}

	// A bridge started before that still holds `first`.
	stale := call(first, nil)
	if !strings.Contains(stale, "token is required") {
		t.Fatalf("the old token should be refused once it was replaced:\n%s", stale)
	}
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct{ Message string }
	}
	recovered := call(first, fromKeychain)
	if err := json.Unmarshal([]byte(strings.TrimSpace(recovered)), &env); err != nil || env.Error != nil || len(env.Result) == 0 {
		t.Fatalf("the bridge did not pick up the new token:\n%s", recovered)
	}
}
