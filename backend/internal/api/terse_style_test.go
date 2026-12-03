package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/claudecode"
	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

func TestApplyReplyStyleJoinsTheChosenInstructions(t *testing.T) {
	t.Cleanup(func() { applyReplyStyle(false, false) })

	applyReplyStyle(false, false)
	if got := claudecode.HouseStyle(); got != "" {
		t.Fatalf("nothing chosen must add nothing, got %q", got)
	}
	if got := sandbox.WithTerse("hello"); got != "hello" {
		t.Fatalf("off must leave the prompt alone, got %q", got)
	}

	applyReplyStyle(false, true)
	if got := claudecode.HouseStyle(); got != claudecode.TerseStyle {
		t.Fatalf("terse only: got %q", got)
	}
	if got := sandbox.WithTerse("hello"); !strings.HasPrefix(got, sandbox.TerseStyle) || !strings.HasSuffix(got, "hello") {
		t.Fatalf("on must put the note ahead of the prompt, got %q", got)
	}

	applyReplyStyle(true, true)
	got := claudecode.HouseStyle()
	if !strings.Contains(got, claudecode.ExpressiveStyle) || !strings.Contains(got, claudecode.TerseStyle) {
		t.Fatalf("both switches must both apply, got %q", got)
	}

	applyReplyStyle(true, false)
	if strings.Contains(claudecode.HouseStyle(), "Terse mode") || sandbox.WithTerse("x") != "x" {
		t.Fatal("turning terse off must remove it everywhere")
	}
}

func TestTerseSettingSurvivesAndDoesNotTouchTheOtherSwitch(t *testing.T) {
	t.Cleanup(func() { applyReplyStyle(false, false) })
	srv, h, _ := localServer(t)

	put := func(body string) map[string]any {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/reply-style", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	out := put(`{"expressive":true}`)
	if out["expressive"] != true || out["terse"] != false {
		t.Fatalf("got %v", out)
	}
	out = put(`{"terse":true}`)
	if out["expressive"] != true || out["terse"] != true {
		t.Fatalf("setting terse must not reset expressive: %v", out)
	}
	if sandbox.WithTerse("x") == "x" {
		t.Fatal("terse must be in effect after the save")
	}
	out = put(`{"terse":false}`)
	if out["expressive"] != true || out["terse"] != false || sandbox.WithTerse("x") != "x" {
		t.Fatalf("got %v", out)
	}

	// A restart re-reads both from the database.
	put(`{"terse":true}`)
	applyReplyStyle(false, false)
	srv.LoadReplyStyle(t.Context())
	if sandbox.WithTerse("x") == "x" {
		t.Fatal("the stored setting must apply again after a restart")
	}
}
