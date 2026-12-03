package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDevicePathRefused(t *testing.T) {
	for _, c := range []struct {
		method, path string
		refused      bool
	}{
		{"GET", "/api/v1/inbox", false},
		{"POST", "/api/v1/inbox/items/x/reply", false},
		{"GET", "/api/v1/tasks", false},
		{"POST", "/mcp", true},
		{"GET", "/ws/terminal/abc", true},
		{"POST", "/api/v1/terminal/sessions", true},
		{"POST", "/api/v1/devices/code", true},
		{"DELETE", "/api/v1/devices/dev_1", true},
		{"POST", "/api/v1/update/install", true},
		{"DELETE", "/api/v1/inbox/sources/gmail", true},
		{"DELETE", "/api/v1/inbox/sources/gmail/data", true},
		{"PUT", "/api/v1/inbox/sources/gmail/settings", false},
	} {
		if got := devicePathRefused(c.method, c.path); got != c.refused {
			t.Errorf("%s %s: refused=%v, want %v", c.method, c.path, got, c.refused)
		}
	}
}

// The phone listener admits only a paired device's token, once.
func TestDeviceHandlerGate(t *testing.T) {
	srv := newTestServerForDevices(t)
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	h := srv.DeviceHandler(app)
	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/api/v1/inbox", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec := do("GET", "/", "", ""); rec.Code != 200 {
		t.Fatalf("app page: %d", rec.Code)
	}
	// The health check the phone makes before pairing answers without a
	// token (it was refused, which the app showed as "can't reach").
	if rec := do("GET", "/api/v1/health", "", ""); rec.Code != 200 {
		t.Fatalf("health before pairing: %d", rec.Code)
	}
	// The phone app runs on its own origin: a preflight is answered (no
	// token yet), and pair/me carry CORS headers, or fetch fails.
	fromApp := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", "http://tauri.localhost")
		if method == http.MethodOptions {
			req.Header.Set("Access-Control-Request-Method", "POST")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := fromApp("OPTIONS", "/api/v1/devices/pair", ""); rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://tauri.localhost" {
		t.Fatalf("preflight from the phone app: %d %v", rec.Code, rec.Header())
	}
	if rec := fromApp("GET", "/api/v1/devices/me", ""); rec.Header().Get("Access-Control-Allow-Origin") != "http://tauri.localhost" {
		t.Fatalf("me without CORS: %v", rec.Header())
	}
	// A page from elsewhere gets no CORS headers (the browser refuses it).
	reqEvil := httptest.NewRequest("GET", "/api/v1/devices/me", nil)
	reqEvil.Header.Set("Origin", "https://evil.example")
	evil := httptest.NewRecorder()
	h.ServeHTTP(evil, reqEvil)
	if evil.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("unknown origin allowed")
	}
	// Pair with a fresh code.
	p := srv.pairState()
	p.codes["c1"] = timeFuture()
	rec := do("POST", "/api/v1/devices/pair", "", `{"code":"c1","name":"Phone"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"token":"dev_`) {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	token := between(rec.Body.String(), `"token":"`, `"`)
	if rec := do("GET", "/api/v1/inbox", token, ""); rec.Code != 200 {
		t.Fatalf("paired token refused: %d", rec.Code)
	}
	if rec := do("POST", "/mcp", token, "{}"); rec.Code != http.StatusForbidden {
		t.Fatalf("mcp from phone: %d", rec.Code)
	}
	// The code works once.
	if rec := do("POST", "/api/v1/devices/pair", "", `{"code":"c1","name":"Again"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code reused: %d", rec.Code)
	}
	// Unpaired: refused at once.
	devs, _ := srv.Store.Devices(context.Background())
	_ = srv.Store.RemoveDevice(context.Background(), devs[0].ID)
	if rec := do("GET", "/api/v1/inbox", token, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired token still works: %d", rec.Code)
	}
}

func newTestServerForDevices(t *testing.T) *Server {
	srv, _ := newTestServer(t)
	return srv
}

func timeFuture() time.Time { return time.Now().Add(time.Minute) }

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 {
		return s[:j]
	}
	return s
}
