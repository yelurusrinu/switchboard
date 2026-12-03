package voice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestVertexFromEnv(t *testing.T) {
	t.Setenv("SWITCHBOARD_VERTEX_PROJECT", "")
	if VertexFromEnv() != nil {
		t.Fatal("vertex mode without project")
	}
	t.Setenv("SWITCHBOARD_VERTEX_PROJECT", "p1")
	v := VertexFromEnv()
	if v == nil || v.Location != "us-central1" {
		t.Fatalf("got %+v", v)
	}
	if got := v.LiveURL(); got != "wss://us-central1-aiplatform.googleapis.com/ws/google.cloud.aiplatform.v1.LlmBidiService/BidiGenerateContent" {
		t.Fatal(got)
	}
	if got := v.GenerateContentURL("m"); got != "https://us-central1-aiplatform.googleapis.com/v1/projects/p1/locations/us-central1/publishers/google/models/m:generateContent" {
		t.Fatal(got)
	}
}

func TestVertexDial(t *testing.T) {
	var fetches atomic.Int32
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			http.Error(w, "no flavor", http.StatusForbidden)
			return
		}
		fetches.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":3599,"token_type":"Bearer"}`))
	}))
	defer meta.Close()
	defer SetMetadataURL(meta.URL)()

	setups := make(chan map[string]any, 2)
	auths := make(chan string, 2)
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auths <- r.Header.Get("Authorization") + "|" + r.URL.RawQuery
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_, b, err := c.Read(r.Context())
		if err != nil {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		setups <- m
	}))
	defer live.Close()
	defer SetEndpoint("ws" + strings.TrimPrefix(live.URL, "http"))()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := Config{
		Vertex:    &Vertex{Project: "p1", Location: "asia-south1"},
		Model:     "gemini-live-2.5-flash-native-audio",
		Functions: []FunctionDecl{{Name: "f", Description: "d", Behavior: "NON_BLOCKING"}},
	}
	for i := 0; i < 2; i++ {
		s, err := Dial(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := <-auths; got != "Bearer tok-1|" {
			t.Fatalf("auth/query = %q", got)
		}
		setup := (<-setups)["setup"].(map[string]any)
		if setup["model"] != "projects/p1/locations/asia-south1/publishers/google/models/gemini-live-2.5-flash-native-audio" {
			t.Fatalf("model = %v", setup["model"])
		}
		fn := setup["tools"].([]any)[0].(map[string]any)["functionDeclarations"].([]any)[0].(map[string]any)
		if _, ok := fn["behavior"]; ok {
			t.Fatal("behavior sent to Vertex")
		}
		s.Close()
	}
	if n := fetches.Load(); n != 1 {
		t.Fatalf("metadata fetched %d times, want 1 (cached)", n)
	}
	if cfg.Functions[0].Behavior != "NON_BLOCKING" {
		t.Fatal("caller's functions mutated")
	}
}

func TestVertexDialTokenError(t *testing.T) {
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer meta.Close()
	defer SetMetadataURL(meta.URL)()
	_, err := Dial(context.Background(), Config{Vertex: &Vertex{Project: "p", Location: "l"}, Model: "m"})
	if err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatalf("err = %v", err)
	}
}
