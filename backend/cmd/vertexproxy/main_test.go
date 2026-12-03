package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyRewritesPathAndInjectsToken(t *testing.T) {
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			t.Errorf("metadata request without flavor header")
		}
		_, _ = io.WriteString(w, `{"access_token":"tok-1","expires_in":3600}`)
	}))
	defer meta.Close()
	var gotPath, gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	defer upstream.Close()

	tokens := &tokenSource{client: meta.Client(), url: meta.URL}
	h := newHandler("p1", "global", []string{"vertex-gemini-3.8-flash"}, tokens, upstream.URL)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer client-dummy")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if gotPath != "/v1/projects/p1/locations/global/endpoints/openapi/chat/completions" {
		t.Fatalf("upstream path %q", gotPath)
	}
	if gotAuth != "Bearer tok-1" {
		t.Fatalf("client auth was not replaced: %q", gotAuth)
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if !strings.Contains(w.Body.String(), "vertex-gemini-3.8-flash") {
		t.Fatalf("models list: %s", w.Body.String())
	}
}
