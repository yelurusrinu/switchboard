package relay

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testKey = "enrol-key"

var testSecret = strings.Repeat("s", 40)

// A hosted hub on a test server, and a Mac client whose handler is app.
func setup(t *testing.T, app http.Handler) (*httptest.Server, *Client, *Hub) {
	t.Helper()
	hub := &Hub{Key: testKey}
	mux := http.NewServeMux()
	mux.HandleFunc("/relay/connect", hub.Connect)
	mux.HandleFunc("/r/", hub.Serve)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := &Client{URL: srv.URL, Key: testKey, Secret: testSecret, Handler: app}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); c.Stop() })
	c.Start(ctx)
	waitFor(t, func() bool { ok, _ := c.Status(); return ok && hub.Online(ID(testSecret)) })
	return srv, c, hub
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

func TestForwardsRequestsToTheMac(t *testing.T) {
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen-Path", r.URL.Path+"?"+r.URL.RawQuery)
		w.Header().Set("X-Seen-Auth", r.Header.Get("Authorization"))
		w.WriteHeader(201)
		_, _ = w.Write([]byte("mac:" + string(body)))
	})
	srv, c, _ := setup(t, app)
	req, _ := http.NewRequest("POST", c.Address()+"/api/v1/inbox?x=1", strings.NewReader("hello"))
	req.Header.Set("Authorization", "Bearer phone-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 || string(b) != "mac:hello" {
		t.Fatalf("got %d %q", resp.StatusCode, b)
	}
	// The /r/<id> prefix is stripped, the query and the phone's token arrive.
	if got := resp.Header.Get("X-Seen-Path"); got != "/api/v1/inbox?x=1" {
		t.Fatalf("path %q", got)
	}
	if resp.Header.Get("X-Seen-Auth") != "Bearer phone-token" {
		t.Fatal("the phone's token did not reach the Mac")
	}
	if !strings.HasPrefix(c.Address(), srv.URL+"/r/") {
		t.Fatalf("address %q", c.Address())
	}
}

func TestRefusesAWrongKeyAndAShortSecret(t *testing.T) {
	hub := &Hub{Key: testKey}
	srv := httptest.NewServer(http.HandlerFunc(hub.Connect))
	defer srv.Close()
	for name, hdr := range map[string]http.Header{
		"wrong key":    {"X-Relay-Key": {"nope"}, "Authorization": {"Bearer " + testSecret}},
		"no key":       {"Authorization": {"Bearer " + testSecret}},
		"short secret": {"X-Relay-Key": {testKey}, "Authorization": {"Bearer short"}},
	} {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header = hdr
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 && resp.StatusCode != 400 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	// A hub with no key configured admits nobody.
	open := &Hub{}
	s2 := httptest.NewServer(http.HandlerFunc(open.Connect))
	defer s2.Close()
	req, _ := http.NewRequest("GET", s2.URL, nil)
	req.Header.Set("Authorization", "Bearer "+testSecret)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("keyless hub: %d", resp.StatusCode)
	}
}

func TestOfflineAndUnknownIDs(t *testing.T) {
	srv, c, _ := setup(t, http.NotFoundHandler())
	resp, _ := http.Get(srv.URL + "/r/" + strings.Repeat("0", 32) + "/api/v1/health")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 502 || !strings.Contains(string(b), "RELAY_OFFLINE") {
		t.Fatalf("offline: %d %s", resp.StatusCode, b)
	}
	resp, _ = http.Get(srv.URL + "/r/not-an-id/x")
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("bad id: %d", resp.StatusCode)
	}
	// Stopping the Mac makes its address go offline.
	c.Stop()
	if ok, _ := c.Status(); ok {
		t.Fatal("still connected after Stop")
	}
}

func TestReconnectsAfterTheTunnelDrops(t *testing.T) {
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("up")) })
	_, c, hub := setup(t, app)
	id := ID(testSecret)
	hub.mu.Lock()
	_ = hub.macs[id].Close()
	hub.mu.Unlock()
	waitFor(t, func() bool { return !hub.Online(id) || func() bool { ok, _ := c.Status(); return !ok }() })
	waitFor(t, func() bool { ok, _ := c.Status(); return ok && hub.Online(id) })
	resp, err := http.Get(c.Address() + "/x")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "up" {
		t.Fatalf("after reconnect: %q", b)
	}
}

func TestWebSocketsPassThrough(t *testing.T) {
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			_ = conn.Write(ctx, typ, append([]byte("echo:"), data...))
		}
	})
	srv, c, _ := setup(t, app)
	_ = srv
	ws := "ws" + strings.TrimPrefix(c.Address(), "http") + "/ws?token=t"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil || string(data) != "echo:hi" {
		t.Fatalf("got %q %v", data, err)
	}
}

func TestAWrongKeyShowsAPlainReason(t *testing.T) {
	hub := &Hub{Key: testKey}
	srv := httptest.NewServer(http.HandlerFunc(hub.Connect))
	defer srv.Close()
	c := &Client{URL: srv.URL, Key: "wrong", Secret: testSecret, Handler: http.NotFoundHandler()}
	err := c.once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "access key") {
		t.Fatalf("got %v", err)
	}
}

// A phone reaches the Mac through the relay. The Mac now sends the big Inbox answers gzip-compressed to a client
// that accepts it; the relay must pass the compressed body and its Content-Encoding through untouched (a phone's
// browser inflates it), and a plain request must still get a plain answer.
func TestCompressedAnswersPassThroughTheRelay(t *testing.T) {
	big := strings.Repeat(`{"title":"Re: Onboarding Kit","body":"please find attached the consolidated status"},`, 4000)
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = zw.Write([]byte(`{"items":[` + big + `{}]}`))
			_ = zw.Close()
			return
		}
		_, _ = w.Write([]byte(`{"items":[` + big + `{}]}`))
	})
	_, c, _ := setup(t, app)

	// Asked with gzip, exactly as a browser does (a client that sets the header itself does not inflate for you).
	req, _ := http.NewRequest("GET", c.Address()+"/api/v1/inbox", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("the relay dropped Content-Encoding: %v", resp.Header)
	}
	if len(raw) > len(big)/5 {
		t.Fatalf("arrived barely smaller (%d of %d): the relay may have inflated it", len(raw), len(big))
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("what arrived is not gzip: %v", err)
	}
	plain, _ := io.ReadAll(zr)
	if !strings.HasPrefix(string(plain), `{"items":[`) || len(plain) < len(big) {
		t.Fatalf("the answer did not survive the round trip: %d bytes", len(plain))
	}

	// No Accept-Encoding: plain, not compressed.
	req2, _ := http.NewRequest("GET", c.Address()+"/api/v1/inbox", nil)
	resp2, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)
	if resp2.Header.Get("Content-Encoding") != "" || !strings.HasPrefix(string(body2), `{"items":[`) {
		t.Fatalf("a plain request got a compressed answer: %v", resp2.Header)
	}
}
