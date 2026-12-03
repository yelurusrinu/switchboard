package mcp

import (
	"errors"
	"testing"
)

func toolWith(params ...Param) *Tool { return &Tool{Name: "t", Params: params} }

// A model sends a yes/no switch as true or false. "Save action: Ask for details" was refused with
// "generate must be text" because the tool declares generate as text ("true"). A bool or a number where
// text is declared means the same thing, so it is accepted; an object or a list is still not text.
func TestValidateAcceptsABoolOrNumberWhereTextIsDeclared(t *testing.T) {
	tool := toolWith(Param{Name: "generate", Type: "string"}, Param{Name: "count", Type: "string"}, Param{Name: "name", Type: "string"})
	got, err := tool.Validate(map[string]any{"generate": true, "count": float64(3), "name": "  Ask for details "})
	if err != nil {
		t.Fatal(err)
	}
	if got["generate"] != "true" || got["count"] != "3" || got["name"] != "Ask for details" {
		t.Fatalf("%#v", got)
	}
	got, err = tool.Validate(map[string]any{"generate": false, "count": 2.5})
	if err != nil || got["generate"] != "false" || got["count"] != "2.5" {
		t.Fatalf("%v %#v", err, got)
	}
}

func TestValidateStillRefusesAnObjectOrListAsText(t *testing.T) {
	tool := toolWith(Param{Name: "text", Type: "string"})
	for _, bad := range []any{map[string]any{"a": 1}, []any{"x"}, nil} {
		if _, err := tool.Validate(map[string]any{"text": bad}); !errors.Is(err, ErrInvalidArgs) {
			t.Fatalf("%#v was accepted as text (%v)", bad, err)
		}
	}
}
