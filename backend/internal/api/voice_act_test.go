package api

import (
	"context"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestVoiceFullAccessRunsRegistryToolsWithSpokenConfirm(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.LocalTrust = false
	ctx := context.Background()
	super, superToken, _ := srv.Store.UpsertSSOUser(ctx, "sub-super", "boss@equal.in", "Boss", store.RoleSuperAdmin)
	op, _, _ := srv.Store.UpsertSSOUser(ctx, "sub-op", "op@equal.in", "Op", store.RoleOperator)
	superCtx := withCallerAuth(context.WithValue(ctx, ctxUser, super), "Bearer "+superToken)
	opCtx := context.WithValue(ctx, ctxUser, op)

	sent := 0
	srv.tools.Add(&mcp.Tool{Name: "fake_send", Title: "Send a fake", Risk: mcp.Send,
		Params:  []mcp.Param{{Name: "to", Type: "string", Required: true}},
		Summary: func(a map[string]any) string { return "Send to " + mcp.Str(a, "to") },
		Run: func(context.Context, map[string]any) (mcp.Result, error) {
			sent++
			return mcp.Result{Text: "sent"}, nil
		}})
	srv.tools.Add(&mcp.Tool{Name: "fake_read", Risk: mcp.Read,
		Run: func(context.Context, map[string]any) (mcp.Result, error) {
			return mcp.Result{Text: "read ok", Data: map[string]int{"n": 2}}, nil
		}})

	if srv.voiceFullAccess(opCtx) || srv.voiceHandlesAppTool(opCtx, "tasks_add") {
		t.Fatal("operator got full access")
	}
	if got := srv.voiceAppTool(opCtx, "fake_read", nil); got["error"] == nil {
		t.Fatalf("operator ran a tool: %v", got)
	}
	if !srv.voiceFullAccess(superCtx) || !srv.voiceHandlesAppTool(superCtx, "tasks_add") || srv.voiceHandlesAppTool(superCtx, "inbox_read") || srv.voiceHandlesAppTool(superCtx, "search_knowledge") {
		t.Fatal("routing is wrong")
	}

	fns := srv.voiceAppFunctions()
	names := map[string]bool{}
	for _, f := range fns {
		if names[f.Name] {
			t.Fatalf("duplicate declaration %s", f.Name)
		}
		names[f.Name] = true
		if _, bad := f.Parameters["additionalProperties"]; bad || f.Parameters["type"] != "object" {
			t.Fatalf("%s keeps additionalProperties", f.Name)
		}
	}
	safe := voiceSafeSchema(map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"a": map[string]any{"type": "array"}, "b": map[string]any{"type": "", "oneOf": []any{}}}}).(map[string]any)
	props := safe["properties"].(map[string]any)
	if _, bad := safe["additionalProperties"]; bad || props["a"].(map[string]any)["items"] == nil || props["b"].(map[string]any)["type"] != "string" || props["b"].(map[string]any)["oneOf"] != nil {
		t.Fatalf("safe schema = %v", safe)
	}
	if len(fns) > 25 || !names["mail_send"] || !names["switchboard_action"] || names["inbox_read"] || names["fake_send"] {
		t.Fatalf("declared %d: %v", len(fns), names)
	}

	if got := srv.voiceAppTool(superCtx, "switchboard_action", map[string]any{"name": "fake_read"}); got["text"] != "read ok" || got["data"] == nil {
		t.Fatalf("read = %v", got)
	}
	if got := srv.voiceAppTool(superCtx, "tasks_add", map[string]any{"title": "Call Ravi"}); got["status"] != "done" {
		t.Fatalf("quiet change = %v", got)
	}

	held := srv.voiceAppTool(superCtx, "switchboard_action", map[string]any{"name": "fake_send", "args_json": `{"to":"Priya"}`})
	id, _ := held["approval_id"].(string)
	if held["status"] != "needs_confirmation" || held["readback"] != "Send to Priya" || id == "" || sent != 0 {
		t.Fatalf("held = %v sent=%d", held, sent)
	}
	if got := srv.voiceAppTool(superCtx, "switchboard_confirm", map[string]any{"approval_id": id}); got["status"] != "done" || sent != 1 {
		t.Fatalf("confirm = %v sent=%d", got, sent)
	}
	if got := srv.voiceAppTool(superCtx, "switchboard_confirm", map[string]any{"approval_id": id}); got["error"] == nil || sent != 1 {
		t.Fatalf("second confirm = %v sent=%d", got, sent)
	}

	held = srv.voiceAppTool(superCtx, "fake_send", map[string]any{"to": "Ravi"})
	if got := srv.voiceAppTool(superCtx, "switchboard_cancel", map[string]any{"approval_id": held["approval_id"]}); got["status"] != "cancelled" || sent != 1 {
		t.Fatalf("cancel = %v sent=%d", got, sent)
	}
	if got := srv.voiceAppTool(superCtx, "switchboard_action", map[string]any{"name": "fake_send", "args_json": "nope"}); got["error"] == nil {
		t.Fatalf("bad args_json = %v", got)
	}
}
