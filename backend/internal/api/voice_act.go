package api

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/voice"
)

// voiceFullAccess: on the server, a super_admin's voice agent gets the app's tool registry.
func (s *Server) voiceFullAccess(ctx context.Context) bool {
	if s.tools == nil || s.LocalTrust {
		return false
	}
	u := userFrom(ctx)
	return u != nil && store.Can(u.Role, store.PermManageServer)
}

// voiceDirectTools are declared one by one; every other registry tool is reached through switchboard_action.
// inbox_search and inbox_read are left out because the voice inbox tools use those names.
var voiceDirectTools = []string{
	"inbox_list", "inbox_reply", "inbox_reply_draft", "inbox_done", "inbox_snooze", "inbox_make_task",
	"contacts_search", "mail_send", "mail_draft", "slack_message", "teams_message",
	"calendar_today", "calendar_create", "tasks_list", "tasks_add",
	"sessions_list", "session_send", "routines_list", "approval_status",
}

var voiceControlTools = map[string]bool{"switchboard_action": true, "switchboard_confirm": true, "switchboard_cancel": true}

const voiceActPrompt = `

Full access: you can act in Switchboard for this user: reply, draft, send and forward mail and chats, add tasks, plan the day, use the calendar, message agent sessions, run routines and more. Use the named tools, or switchboard_action with any other action name. Reads and small changes run at once. Anything that sends or changes more returns status "needs_confirmation" with a readback: read it to the user, ask "confirm?", then call switchboard_confirm with the approval_id only after a clear yes, or switchboard_cancel on no. Never claim something was sent before switchboard_confirm says done.`

func voiceToolDecl(t *mcp.Tool) voice.FunctionDecl {
	schema, _ := voiceSafeSchema(t.InputSchema()).(map[string]any)
	return voice.FunctionDecl{Name: t.Name, Description: voiceInboxTrim(t.Description, 200), Parameters: schema, Behavior: "NON_BLOCKING"}
}

var voiceSchemaKeys = map[string]bool{"type": true, "description": true, "properties": true, "required": true, "items": true, "enum": true}

var voiceSchemaTypes = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true, "array": true, "object": true}

// voiceSafeSchema keeps only the OpenAPI subset Vertex function declarations accept (it rejects
// keys such as additionalProperties); unknown types become string and arrays always get items.
func voiceSafeSchema(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, val := range m {
		if !voiceSchemaKeys[k] {
			continue
		}
		switch k {
		case "properties":
			props := map[string]any{}
			if pm, ok := val.(map[string]any); ok {
				for name, p := range pm {
					props[name] = voiceSafeSchema(p)
				}
			}
			out[k] = props
		case "items":
			out[k] = voiceSafeSchema(val)
		case "description":
			if d, _ := val.(string); d != "" {
				out[k] = voiceInboxTrim(d, 200)
			}
		default:
			out[k] = val
		}
	}
	if t, _ := out["type"].(string); !voiceSchemaTypes[t] {
		out["type"] = "string"
	}
	if out["type"] == "array" && out["items"] == nil {
		out["items"] = map[string]any{"type": "string"}
	}
	if out["type"] == "object" && out["properties"] == nil {
		out["properties"] = map[string]any{}
	}
	return out
}

func (s *Server) voiceAppFunctions() []voice.FunctionDecl {
	var fns []voice.FunctionDecl
	direct := map[string]bool{}
	for _, name := range voiceDirectTools {
		if t, ok := s.tools.Get(name); ok {
			fns = append(fns, voiceToolDecl(t))
			direct[name] = true
		}
	}
	var others []string
	for _, t := range s.tools.List(nil) {
		if !direct[t.Name] {
			others = append(others, t.Name)
		}
	}
	sort.Strings(others)
	approval := objParam(map[string]any{"approval_id": strParam("The approval_id from the needs_confirmation result.")}, "approval_id")
	fns = append(fns,
		voice.FunctionDecl{Name: "switchboard_action", Description: "Run any other Switchboard action by name (the same actions the assistant has), e.g. mail_move, inbox_search, inbox_read, meeting_start, routine runs, connectors. Pass its arguments as a JSON object string.",
			Parameters: objParam(map[string]any{
				"name":      map[string]any{"type": "string", "enum": others},
				"args_json": strParam(`The action's arguments as a JSON object, e.g. {"id":"..."}. Use {} when there are none.`),
			}, "name"), Behavior: "NON_BLOCKING"},
		voice.FunctionDecl{Name: "switchboard_confirm", Description: "Carry out a held action after the user clearly said yes.", Parameters: approval, Behavior: "NON_BLOCKING"},
		voice.FunctionDecl{Name: "switchboard_cancel", Description: "Drop a held action when the user says no.", Parameters: approval, Behavior: "NON_BLOCKING"},
	)
	return fns
}

// voiceHandlesAppTool reports whether a call is for the registry (and not a pack or voice inbox tool).
func (s *Server) voiceHandlesAppTool(ctx context.Context, name string) bool {
	if !s.voiceFullAccess(ctx) || voiceInboxToolNames[name] {
		return false
	}
	if voiceControlTools[name] {
		return true
	}
	_, ok := s.tools.Get(name)
	return ok
}

func (s *Server) voiceAppTool(ctx context.Context, name string, args map[string]any) map[string]any {
	if !s.voiceFullAccess(ctx) {
		return map[string]any{"error": "Switchboard actions are not available to this user."}
	}
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	switch name {
	case "switchboard_action":
		inner := map[string]any{}
		if raw := str("args_json"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &inner); err != nil {
				return map[string]any{"error": "args_json is not a JSON object: " + err.Error()}
			}
		}
		if voiceControlTools[str("name")] {
			return map[string]any{"error": "call " + str("name") + " directly"}
		}
		return s.voiceRunAppTool(ctx, str("name"), inner)
	case "switchboard_confirm":
		return s.voiceDecide(ctx, str("approval_id"), true)
	case "switchboard_cancel":
		return s.voiceDecide(ctx, str("approval_id"), false)
	}
	return s.voiceRunAppTool(ctx, name, args)
}

func voiceToolResult(res mcp.Result) map[string]any {
	out := map[string]any{"status": "done", "text": res.Text}
	if res.Data != nil {
		if b, err := json.Marshal(res.Data); err == nil {
			if len(b) <= 8000 {
				out["data"] = json.RawMessage(b)
			} else {
				out["data_truncated"] = string(b[:8000])
			}
		}
	}
	return out
}

// voiceRunAppTool follows handleToolCall: the assistant client's risk ceiling applies, and anything
// that is not a read or a Quiet change is held as an MCP approval until the user confirms by voice.
func (s *Server) voiceRunAppTool(ctx context.Context, name string, args map[string]any) map[string]any {
	t, ok := s.tools.Get(name)
	if !ok {
		return map[string]any{"error": "No such action: " + name}
	}
	args, err := t.Validate(args)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	c, err := s.assistantClient(ctx)
	if err != nil {
		return map[string]any{"error": "Could not set up the assistant's access."}
	}
	if c.RevokedAt != "" || !mcp.Allowed(mcp.Client{MaxRisk: mcp.Risk(c.MaxRisk)}, t) {
		return map[string]any{"error": "The assistant is not allowed to do that (Preferences → AI access)."}
	}
	if t.Risk == mcp.Read || (t.Risk == mcp.Change && t.Quiet) {
		started := time.Now()
		res, err := t.Run(ctx, args)
		outcome := "ok"
		if err != nil {
			outcome = "error"
		}
		s.Store.AddMCPActivity(ctx, c.ID, t.Name, string(t.Risk), outcome, time.Since(started).Milliseconds())
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		s.announceInboxChange(t.Name)
		return voiceToolResult(res)
	}
	raw, _ := json.Marshal(args)
	summary := t.Title
	if t.Summary != nil {
		summary = t.Summary(args)
	}
	a, err := s.Store.AddMCPApproval(ctx, c.ID, t.Name, string(raw), summary)
	if err != nil {
		return map[string]any{"error": "Could not record the approval."}
	}
	if s.Bus != nil {
		s.Bus.Emit("approval.requested", "", map[string]string{"id": a.ID, "client": c.Name, "tool": t.Name, "summary": summary})
	}
	return map[string]any{"status": "needs_confirmation", "approval_id": a.ID, "readback": summary, "args": args,
		"note": "Read this back to the user and ask to confirm. Call switchboard_confirm only after a clear yes."}
}

func (s *Server) voiceDecide(ctx context.Context, id string, approve bool) map[string]any {
	a, err := s.Store.MCPApproval(ctx, id)
	if err != nil {
		return map[string]any{"error": "No held action with that id."}
	}
	if c, err := s.assistantClient(ctx); err != nil || a.ClientID != c.ID {
		return map[string]any{"error": "That approval was not asked for here; decide it in the app."}
	}
	if !approve {
		if err := s.Store.ClaimMCPApproval(ctx, id, "declined"); err != nil {
			return map[string]any{"error": "Already decided."}
		}
		_ = s.Store.FinishMCPApproval(ctx, id, "declined", "")
		if s.Bus != nil {
			s.Bus.Emit("approval.decided", "", map[string]string{"id": id, "status": "declined"})
		}
		return map[string]any{"status": "cancelled"}
	}
	a, err = s.runApproved(ctx, id)
	if err != nil {
		return map[string]any{"status": a.Status, "error": err.Error()}
	}
	return map[string]any{"status": a.Status, "text": a.Result}
}
