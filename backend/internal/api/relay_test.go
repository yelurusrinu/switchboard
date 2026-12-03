package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/relay"
)

func TestCleanRelayURL(t *testing.T) {
	for in, want := range map[string]string{
		"manager.example.com":           "https://manager.example.com",
		"https://manager.example.com/x": "https://manager.example.com",
		"  https://a.b:8443  ":          "https://a.b:8443",
		"http://127.0.0.1:9000":         "http://127.0.0.1:9000",
		"http://manager.example.com":    "",
		"ftp://a.b":                     "",
		"":                              "",
	} {
		got, ok := cleanRelayURL(in)
		if (want == "") == ok || got != want {
			t.Errorf("%q: got %q %v, want %q", in, got, ok, want)
		}
	}
}

// A phone, through a hosted relay, reaches a Mac's paired-device gate: no
// token is refused, the paired token passes, and switching phone access off
// takes the Mac off the relay.
func TestPhoneThroughTheRelayEndToEnd(t *testing.T) {
	// Never the real phone port: the installed app may hold it.
	old := PhoneAddr
	PhoneAddr = "127.0.0.1:0"
	defer func() { PhoneAddr = old }()
	// The hosted server.
	host, _ := newTestServer(t)
	host.Relay = &relay.Hub{Key: "k-123"}
	hostSrv := httptest.NewServer(host.Routes(nil))
	defer hostSrv.Close()

	// The Mac.
	mac, _ := newTestServer(t)
	mac.LocalTrust = true
	mac.Inbox = &inbox.Service{Secrets: inbox.NewMemorySecrets()}
	macH := mac.Routes(nil)
	macSrv := httptest.NewServer(macH)
	defer macSrv.Close()
	defer mac.stopRelay()

	// Save the relay from the Mac's own API (as Preferences does).
	rec := do(macH, "PUT", "/api/v1/devices/relay", "", `{"url":"`+hostSrv.URL+`","key":"k-123"}`)
	if rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	var st struct {
		Connected  bool   `json:"connected"`
		Address    string `json:"address"`
		Configured bool   `json:"configured"`
	}
	waitUntil(t, func() bool {
		_ = json.Unmarshal(do(macH, "GET", "/api/v1/devices/relay", "", "").Body.Bytes(), &st)
		return st.Connected
	})
	if !strings.HasPrefix(st.Address, hostSrv.URL+"/r/") {
		t.Fatalf("address %q", st.Address)
	}
	if strings.Contains(do(macH, "GET", "/api/v1/devices/relay", "", "").Body.String(), "k-123") {
		t.Fatal("the access key was sent back")
	}

	// The pairing code now leads with the internet address.
	mac.phoneApp = macH
	rec = do(macH, "POST", "/api/v1/devices/code", "", "")
	var code struct {
		Code string   `json:"code"`
		URLs []string `json:"urls"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &code)
	defer mac.stopPhoneListener()
	if len(code.URLs) == 0 || code.URLs[0] != st.Address {
		t.Fatalf("code answer %d %s, want %q first", rec.Code, rec.Body, st.Address)
	}

	// The phone: pair through the relay, then use the token.
	call := func(method, path, token, body string) (int, string) {
		req, _ := http.NewRequest(method, st.Address+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if c, _ := call("GET", "/api/v1/health", "", ""); c != 200 {
		t.Fatalf("health via relay: %d", c)
	}
	if c, _ := call("GET", "/api/v1/tasks", "", ""); c != 401 {
		t.Fatalf("no token via relay: %d", c)
	}
	if c, _ := call("POST", "/api/v1/devices/pair", "", `{"code":"wrong","name":"x"}`); c != 401 {
		t.Fatalf("wrong code via relay: %d", c)
	}
	c, body := call("POST", "/api/v1/devices/pair", "", `{"code":"`+code.Code+`","name":"Test phone"}`)
	if c != 200 {
		t.Fatalf("pair via relay: %d %s", c, body)
	}
	var paired struct{ Token string }
	_ = json.Unmarshal([]byte(body), &paired)
	if paired.Token == "" {
		t.Fatal("no token")
	}
	if c, _ := call("GET", "/api/v1/tasks", paired.Token, ""); c != 200 {
		t.Fatalf("paired token via relay: %d", c)
	}
	// What a phone may never reach stays refused through the relay too.
	if c, _ := call("POST", "/api/v1/devices/code", paired.Token, ""); c != 403 {
		t.Fatalf("pairing from a phone: %d", c)
	}
	// The relay itself holds no phone data: asking the hosted server for the
	// same path outside the tunnel does not reach the Mac's tasks.
	resp, err := http.Get(hostSrv.URL + "/r/" + strings.Repeat("a", 32) + "/api/v1/tasks")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 502 {
		t.Fatalf("unknown mac: %d", resp.StatusCode)
	}

	// Switching phone access off drops the Mac from the relay.
	if rec := do(macH, "POST", "/api/v1/devices/off", "", ""); rec.Code != 200 {
		t.Fatalf("off: %d", rec.Code)
	}
	waitUntil(t, func() bool { c, _ := call("GET", "/api/v1/health", "", ""); return c == 502 })
	// And forgetting the relay clears what was saved.
	if rec := do(macH, "DELETE", "/api/v1/devices/relay", "", ""); rec.Code != 200 {
		t.Fatalf("remove: %d", rec.Code)
	}
	if a, _, _ := mac.relayConfig(); a != "" {
		t.Fatal("the relay address was kept")
	}
}

func TestRelaySettingsAreForTheMacOnly(t *testing.T) {
	srv, h := newTestServer(t) // not local trust: a hosted server
	_ = srv
	if rec := do(h, "PUT", "/api/v1/devices/relay", "", `{"url":"https://x.y","key":"k"}`); rec.Code == 200 {
		t.Fatalf("a hosted server accepted relay settings: %d", rec.Code)
	}
	// A bad address is refused with a plain message.
	mac, _ := newTestServer(t)
	mac.LocalTrust = true
	mac.Inbox = &inbox.Service{Secrets: inbox.NewMemorySecrets()}
	rec := do(mac.Routes(nil), "PUT", "/api/v1/devices/relay", "", `{"url":"http://not-local.example","key":"k"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "https") {
		t.Fatalf("bad address: %d %s", rec.Code, rec.Body)
	}
}

func waitUntil(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

// A copy of real data run for testing must not dial the phone relay: with JCM_NO_RELAY set the Mac never connects,
// even with the relay saved; without it, it does. (A second Mac on the same address displaces the real one.)
func TestNoRelaySwitchKeepsACopyOffThePhoneRelay(t *testing.T) {
	old := PhoneAddr
	PhoneAddr = "127.0.0.1:0"
	defer func() { PhoneAddr = old }()
	host, _ := newTestServer(t)
	host.Relay = &relay.Hub{Key: "k-123"}
	hostSrv := httptest.NewServer(host.Routes(nil))
	defer hostSrv.Close()

	mac, _ := newTestServer(t)
	mac.LocalTrust = true
	mac.Inbox = &inbox.Service{Secrets: inbox.NewMemorySecrets()}
	macH := mac.Routes(nil)
	defer mac.stopRelay()

	t.Setenv("JCM_NO_RELAY", "1")
	if rec := do(macH, "PUT", "/api/v1/devices/relay", "", `{"url":"`+hostSrv.URL+`","key":"k-123"}`); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	time.Sleep(1500 * time.Millisecond)
	var st struct {
		Connected  bool `json:"connected"`
		Configured bool `json:"configured"`
	}
	_ = json.Unmarshal(do(macH, "GET", "/api/v1/devices/relay", "", "").Body.Bytes(), &st)
	if !st.Configured || st.Connected {
		t.Fatalf("with JCM_NO_RELAY: configured=%v connected=%v, want saved but never connected", st.Configured, st.Connected)
	}
	// Without the switch the same Mac does connect.
	t.Setenv("JCM_NO_RELAY", "")
	mac.startRelay(context.Background())
	waitUntil(t, func() bool {
		_ = json.Unmarshal(do(macH, "GET", "/api/v1/devices/relay", "", "").Body.Bytes(), &st)
		return st.Connected
	})
}
