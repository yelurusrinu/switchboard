package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVoiceConfigReportsVertexAsConfigured(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("SWITCHBOARD_VERTEX_PROJECT", "p1")
	t.Setenv("SWITCHBOARD_VERTEX_MODEL", "")
	s, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	s.handleVoiceConfig(rec, httptest.NewRequest(http.MethodGet, "/api/v1/voice/config", nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["hasKey"] != true || got["fromEnv"] != true || got["vertex"] != true || got["model"] != "gemini-live-2.5-flash-native-audio" {
		t.Fatalf("config = %v", got)
	}
}
