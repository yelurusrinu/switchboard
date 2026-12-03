// Package mcp is Dispatch's own MCP server: every app action as a tool.
//
// One registry, three callers: the in-app assistant (⌘J), agent sessions
// (jcode, Claude Code, Codex, through the stdio bridge), and any other MCP
// client the person allows. Each tool calls the same code as the app's own
// buttons, so the AI can do nothing the page cannot.
//
// Tools carry a risk level. Read tools run at once; change tools run and
// can be undone; send tools (send, forward, message, delete) never run on a
// client's say-so alone: they return "needs your approval" and wait for the
// person to approve them in the app (see Approvals).
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Risk is how much a tool can change.
type Risk string

const (
	// Read looks and changes nothing.
	Read Risk = "read"
	// Change edits the person's own state (done, snooze, read, task) and can
	// be undone.
	Change Risk = "change"
	// Send reaches other people or deletes (reply, forward, message, react,
	// send to an agent). Always needs the person's yes.
	Send Risk = "send"
)

// Param is one input of a tool.
type Param struct {
	Name        string
	Type        string // string, array, boolean, number
	Description string
	Required    bool
}

// Tool is one action.
type Tool struct {
	Name        string
	Title       string
	Description string
	Risk        Risk
	Params      []Param
	// Run does it. args are the validated inputs; the result is a short
	// line for the chat plus optional structured data.
	Run func(ctx context.Context, args map[string]any) (Result, error)
	// Quiet: the in-app assistant runs it without a confirm card (small,
	// undoable changes such as marking read). Other clients are unaffected.
	Quiet bool
	// OwnWork marks a change that reaches no one: Dispatch's own notes for the person (a doc an agent writes for
	// them to read) and a DRAFT left in their own mailbox (never sent). A read-only client may use these, because
	// they reach no recipient and no outside system, and the person can see, edit or delete what was written.
	OwnWork bool
	// Summary says, in a few words, what this call would do ("Reply to
	// Priya: Hi Priya…"), for the approval card. Optional.
	Summary func(args map[string]any) string
}

// Result is what a tool returns.
type Result struct {
	Text string `json:"text"`
	Data any    `json:"data,omitempty"`
}

// Registry holds the tools.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]*Tool
}

// NewRegistry makes an empty registry.
func NewRegistry() *Registry { return &Registry{tools: map[string]*Tool{}} }

// Add registers a tool. A duplicate name is a programming error.
func (r *Registry) Add(t *Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.tools[t.Name]; dup {
		panic("mcp: duplicate tool " + t.Name)
	}
	r.tools[t.Name] = t
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (*Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// List returns tools allowed by the filter, sorted by name.
func (r *Registry) List(allow func(*Tool) bool) []*Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Tool, 0, len(r.tools))
	for _, t := range r.tools {
		if allow == nil || allow(t) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// InputSchema is the tool's JSON Schema, as MCP wants it.
func (t *Tool) InputSchema() map[string]any {
	props := map[string]any{}
	var required []string
	for _, p := range t.Params {
		prop := map[string]any{"type": p.Type, "description": p.Description}
		if p.Type == "array" {
			prop["items"] = map[string]any{"type": "string"}
		}
		props[p.Name] = prop
		if p.Required {
			required = append(required, p.Name)
		}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// ErrInvalidArgs wraps a bad input.
var ErrInvalidArgs = errors.New("invalid arguments")

// Validate checks args against the tool's params: required ones present,
// no unknown ones, types right. Strings are trimmed.
func (t *Tool) Validate(args map[string]any) (map[string]any, error) {
	if args == nil {
		args = map[string]any{}
	}
	known := map[string]Param{}
	for _, p := range t.Params {
		known[p.Name] = p
	}
	out := map[string]any{}
	for k, v := range args {
		p, ok := known[k]
		if !ok {
			// Ignored rather than refused: models add harmless extras
			// ("label", "reason"). Only declared inputs ever reach a tool.
			continue
		}
		switch p.Type {
		case "string":
			var s string
			switch x := v.(type) {
			case string:
				s = x
			case bool:
				// A model sends a yes/no switch as true or false, not "true": same thing as text.
				s = strconv.FormatBool(x)
			case float64:
				// And a number where a number-like text was wanted (a count, an id): "3", not "3.0".
				s = strconv.FormatFloat(x, 'f', -1, 64)
			case json.Number:
				s = x.String()
			default:
				return nil, fmt.Errorf("%w: %s must be text", ErrInvalidArgs, k)
			}
			out[k] = strings.TrimSpace(s)
		case "array":
			switch a := v.(type) {
			case []any:
				ss := make([]string, 0, len(a))
				for _, x := range a {
					s, ok := x.(string)
					if !ok {
						return nil, fmt.Errorf("%w: %s must be a list of text", ErrInvalidArgs, k)
					}
					if s = strings.TrimSpace(s); s != "" {
						ss = append(ss, s)
					}
				}
				out[k] = ss
			case []string:
				out[k] = a
			case string: // a lone value, or a comma list, where a list was wanted
				ss := []string{}
				for _, x := range strings.Split(a, ",") {
					if x = strings.TrimSpace(x); x != "" {
						ss = append(ss, x)
					}
				}
				out[k] = ss
			default:
				return nil, fmt.Errorf("%w: %s must be a list", ErrInvalidArgs, k)
			}
		case "boolean":
			b, ok := v.(bool)
			if !ok {
				if s, isStr := v.(string); isStr && (s == "true" || s == "false") {
					b, ok = s == "true", true
				}
			}
			if !ok {
				return nil, fmt.Errorf("%w: %s must be true or false", ErrInvalidArgs, k)
			}
			out[k] = b
		case "number":
			f, ok := v.(float64)
			if !ok {
				return nil, fmt.Errorf("%w: %s must be a number", ErrInvalidArgs, k)
			}
			out[k] = f
		default:
			out[k] = v
		}
	}
	for _, p := range t.Params {
		if !p.Required {
			continue
		}
		v, ok := out[p.Name]
		empty := !ok
		switch x := v.(type) {
		case string:
			empty = empty || x == ""
		case []string:
			empty = empty || len(x) == 0
		}
		if empty {
			return nil, fmt.Errorf("%w: %s is required", ErrInvalidArgs, p.Name)
		}
	}
	return out, nil
}

// Str reads a string argument.
func Str(args map[string]any, k string) string { s, _ := args[k].(string); return s }

// List reads a list argument.
func List(args map[string]any, k string) []string { l, _ := args[k].([]string); return l }

// Bool reads a boolean argument with a default.
func Bool(args map[string]any, k string, def bool) bool {
	if b, ok := args[k].(bool); ok {
		return b
	}
	return def
}

// JSON is a helper for structured data in results.
func JSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
