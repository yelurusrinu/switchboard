package inbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSlackEditAndDelete(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, strings.TrimPrefix(r.URL.Path, "/")+" "+body["channel"].(string)+" "+body["ts"].(string))
		if r.URL.Path == "/chat.update" && body["text"] != "new words" {
			t.Errorf("text %v", body["text"])
		}
		if body["ts"] == "999.1" {
			_, _ = w.Write([]byte(`{"ok":false,"error":"cant_update_message"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	ctx := context.Background()
	if err := s.Edit(ctx, "C1", "123.4", "new words"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "C1", "123.4"); err != nil {
		t.Fatal(err)
	}
	// Someone else's message: Slack refuses, and the reason comes back.
	if err := s.Edit(ctx, "C1", "999.1", "new words"); err == nil || !strings.Contains(err.Error(), "cant_update_message") {
		t.Fatalf("want refusal, got %v", err)
	}
	want := []string{"chat.update C1 123.4", "chat.delete C1 123.4", "chat.update C1 999.1"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls %v", calls)
	}
}

func TestSlackMarkRead(t *testing.T) {
	var marked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/conversations.history":
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"ts":"500.2"}]}`))
		case "/conversations.mark":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			marked = body["channel"].(string) + "@" + body["ts"].(string)
			if body["channel"] == "CNOPE" {
				_, _ = w.Write([]byte(`{"ok":false,"error":"missing_scope","needed":"channels:write"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	if err := s.MarkRead(context.Background(), "D1"); err != nil || marked != "D1@500.2" {
		t.Fatalf("%v %s", err, marked)
	}
	// Not granted yet: a quiet "reconnect", not a failure.
	if err := s.MarkRead(context.Background(), "CNOPE"); err != ErrNeedsReconnect {
		t.Fatalf("want ErrNeedsReconnect, got %v", err)
	}
}
