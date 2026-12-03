package mcp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A bridge started before the app replaced its token keeps asking with the old
// one. It must look the token up again and retry once, not fail every call
// until the client is restarted.
func TestBridgeRetriesOnceWithAFreshToken(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Header.Get("Authorization") != "Bearer new-token" {
			http.Error(w, "a Dispatch MCP token is required (Preferences → AI access)", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	}))
	defer srv.Close()

	var out bytes.Buffer
	refreshed := 0
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}` + "\n" + `{"jsonrpc":"2.0","id":2,"method":"tools/call"}` + "\n")
	err := BridgeWith(context.Background(), srv.URL, "old-token", func() string { refreshed++; return "new-token" }, in, &out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "token is required") {
		t.Fatalf("the stale token was passed on to the client:\n%s", out.String())
	}
	// The first call refreshed once; the second already holds the new token.
	if refreshed != 1 || atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("refreshed %d times, %d requests (want 1 and 3)", refreshed, calls)
	}
}

func TestBridgeWithoutARefreshStillReportsARefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "a Dispatch MCP token is required (Preferences → AI access)", http.StatusUnauthorized)
	}))
	defer srv.Close()
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}` + "\n")
	if err := Bridge(context.Background(), srv.URL, "explicit-token", in, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "token is required") {
		t.Fatalf("a refused token must still say so:\n%s", out.String())
	}
}

func TestBridgeDoesNotLoopWhenTheFreshTokenIsAlsoRefused(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		http.Error(w, "a Dispatch MCP token is required", http.StatusUnauthorized)
	}))
	defer srv.Close()
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}` + "\n")
	_ = BridgeWith(context.Background(), srv.URL, "a", func() string { return "b" }, in, &out)
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected one retry, got %d requests", calls)
	}
	if !strings.Contains(out.String(), "token is required") {
		t.Fatalf("the refusal was swallowed:\n%s", out.String())
	}
}

// The desktop app on Windows listens on 7777 while the bridge used to assume
// 7788, so every Inbox tool failed with "Dispatch is not running" while the app
// was open. With several addresses the bridge uses the one that answers.
func TestBridgeFindsTheAddressThatAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	}))
	defer srv.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}` + "\n")
	if err := Bridge(context.Background(), deadURL+","+srv.URL, "t", in, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"ok":true`) {
		t.Fatalf("the second address was not tried:\n%s", out.String())
	}
}
