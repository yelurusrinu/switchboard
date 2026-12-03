// Command vertexproxy serves Vertex AI's OpenAI-compatible endpoint on loopback with the VM's own credentials, so
// OpenAI-style clients (jcode's openai-compatible profile) use Gemini on Vertex without an API key.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const metadataToken = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"

type tokenSource struct {
	mu      sync.Mutex
	token   string
	expires time.Time
	client  *http.Client
	url     string
}

func (t *tokenSource) get() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token != "" && time.Until(t.expires) > time.Minute {
		return t.token, nil
	}
	req, _ := http.NewRequest(http.MethodGet, t.url, nil)
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := t.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("metadata token: %s", resp.Status)
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	t.token, t.expires = body.AccessToken, time.Now().Add(time.Duration(body.ExpiresIn)*time.Second)
	return t.token, nil
}

func newHandler(project, location string, models []string, tokens *tokenSource, upstream string) http.Handler {
	if upstream == "" {
		host := "aiplatform.googleapis.com"
		if location != "global" {
			host = location + "-aiplatform.googleapis.com"
		}
		upstream = "https://" + host
	}
	target, _ := url.Parse(upstream)
	base := "/v1/projects/" + project + "/locations/" + location + "/endpoints/openapi"
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.URL.Path = base + strings.TrimPrefix(r.In.URL.Path, "/v1")
			r.Out.URL.RawPath = ""
			r.Out.Host = target.Host
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		data := make([]map[string]any, 0, len(models))
		for _, m := range models {
			data = append(data, map[string]any{"id": m, "object": "model", "owned_by": "google"})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	})
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		tok, err := tokens.get()
		if err != nil {
			http.Error(w, `{"error":{"message":"vertex token unavailable"}}`, http.StatusBadGateway)
			return
		}
		r.Header.Set("Authorization", "Bearer "+tok)
		if r.Method == http.MethodPost && r.Body != nil {
			if err := qualifyModel(r); err != nil {
				http.Error(w, `{"error":{"message":"bad request body"}}`, http.StatusBadRequest)
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	return mux
}

// jcode sends any "google/..." or "gemini-..." model id to its built-in Gemini API provider (AI Studio prepay, hit
// for real on 2026-12-03), so clients use "vertex-gemini-..." and Vertex gets the "google/" prefix it requires.
const aliasPrefix = "vertex-"

func qualifyModel(r *http.Request) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		return err
	}
	_ = r.Body.Close()
	var body map[string]any
	if json.Unmarshal(raw, &body) == nil {
		if m, ok := body["model"].(string); ok && m != "" && !strings.Contains(m, "/") {
			body["model"] = "google/" + strings.TrimPrefix(m, aliasPrefix)
			if out, err := json.Marshal(body); err == nil {
				raw = out
			}
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	r.Header.Set("Content-Length", strconv.Itoa(len(raw)))
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7790", "listen address (keep it on loopback)")
	project := flag.String("project", os.Getenv("SWITCHBOARD_VERTEX_PROJECT"), "GCP project")
	location := flag.String("location", "global", "Vertex location for text models")
	models := flag.String("models", "vertex-gemini-3.8-flash,vertex-gemini-3.1-pro-preview", "model ids listed at /v1/models")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if *project == "" {
		log.Error("no project: set -project or SWITCHBOARD_VERTEX_PROJECT")
		os.Exit(2)
	}
	tokens := &tokenSource{client: &http.Client{Timeout: 5 * time.Second}, url: metadataToken}
	h := newHandler(*project, *location, strings.Split(*models, ","), tokens, "")
	log.Info("vertex proxy listening", "addr", *addr, "project", *project, "location", *location)
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("vertex proxy stopped", "error", err)
		os.Exit(1)
	}
}
