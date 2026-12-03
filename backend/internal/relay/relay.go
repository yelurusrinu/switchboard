// Package relay lets a phone reach a Mac over the internet.
//
// The Mac cannot be dialled from outside its network, so it dials out: it
// opens a WebSocket to the hosted Dispatch server and runs a multiplexed
// session (yamux) over it, with the hosted side opening one stream per phone
// request. The hosted server only forwards. It keeps nothing: no messages, no
// tokens, no accounts. Every request still arrives at the Mac's own paired
// device gate, so a phone needs the token it got when it paired, exactly as on
// the Wi-Fi.
//
//	phone --https--> hosted /r/<id>/... --stream--> Mac (DeviceHandler)
//	Mac   --wss----> hosted /relay/connect (the tunnel the streams ride on)
//
// What the relay can see: it terminates TLS, so whoever runs the hosted server
// can see phone traffic while it passes through. It is not end-to-end
// encrypted. The Mac's id is a hash of a secret only the Mac knows, so nobody
// else can take over its address.
package relay

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

// ID is a Mac's public address on the relay: derived from its secret, so only
// the holder of the secret can occupy it.
func ID(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:16])
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func muxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	c.KeepAliveInterval = 20 * time.Second
	c.ConnectionWriteTimeout = 15 * time.Second
	return c
}

// ---------------------------------------------------------------- hosted side

// Hub is the hosted side: it accepts Macs and forwards phone requests to them.
type Hub struct {
	// Key is the enrolment key a Mac must present to use this relay. Required:
	// an open relay would let anyone park a tunnel on the server.
	Key string
	// Max Macs at once (default 500).
	Max int
	Log *slog.Logger

	mu   sync.Mutex
	macs map[string]*yamux.Session
}

func (h *Hub) log() *slog.Logger {
	if h.Log != nil {
		return h.Log
	}
	return slog.Default()
}

// Online says whether a Mac is connected under this id.
func (h *Hub) Online(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.macs[id]
	return s != nil && !s.IsClosed()
}

func bearer(r *http.Request) string {
	return strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
}

// Connect is GET /relay/connect: a Mac asks to be reachable.
func (h *Hub) Connect(w http.ResponseWriter, r *http.Request) {
	if h.Key == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Relay-Key")), []byte(h.Key)) != 1 {
		http.Error(w, "wrong relay key", http.StatusUnauthorized)
		return
	}
	secret := bearer(r)
	if len(secret) < 32 {
		http.Error(w, "missing Mac secret", http.StatusBadRequest)
		return
	}
	id := ID(secret)
	max := h.Max
	if max <= 0 {
		max = 500
	}
	h.mu.Lock()
	if _, replacing := h.macs[id]; !replacing && len(h.macs) >= max {
		h.mu.Unlock()
		http.Error(w, "relay is full", http.StatusServiceUnavailable)
		return
	}
	h.mu.Unlock()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nc := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	// The hosted side opens streams, so it is the yamux client.
	sess, err := yamux.Client(nc, muxConfig())
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "mux")
		return
	}
	h.mu.Lock()
	if h.macs == nil {
		h.macs = map[string]*yamux.Session{}
	}
	if old := h.macs[id]; old != nil {
		_ = old.Close()
	}
	h.macs[id] = sess
	h.mu.Unlock()
	h.log().Info("relay: a Mac connected", "id", id[:8])

	<-sess.CloseChan()
	h.mu.Lock()
	if h.macs[id] == sess {
		delete(h.macs, id)
	}
	h.mu.Unlock()
	_ = sess.Close()
	_ = conn.Close(websocket.StatusNormalClosure, "")
	h.log().Info("relay: a Mac left", "id", id[:8])
}

// Serve is /r/<id>/...: a phone's request, forwarded to that Mac.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/r/")
	id, path, _ := strings.Cut(rest, "/")
	if !idPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	h.mu.Lock()
	sess := h.macs[id]
	h.mu.Unlock()
	if sess == nil || sess.IsClosed() {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"code":"RELAY_OFFLINE","message":"Your Mac is not connected. Open Dispatch on the Mac and check Preferences, Phone."}}`))
		return
	}
	// The hosted server's own middleware may already have set CORS headers
	// for an allowed origin; the Mac sets them too. Two copies make a browser
	// refuse the answer, so the Mac's are the only ones.
	for _, k := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Allow-Headers", "Access-Control-Allow-Methods", "Vary"} {
		w.Header().Del(k)
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: "mac", Path: "/" + path, RawQuery: pr.In.URL.RawQuery}
			// The Mac sees the address the phone used, so same-origin checks
			// there compare like with like.
			pr.Out.Host = pr.In.Host
		},
		Transport: &http.Transport{
			DialContext:       func(context.Context, string, string) (net.Conn, error) { return sess.Open() },
			DisableKeepAlives: true,
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprintf(w, `{"error":{"code":"RELAY_FAILED","message":"Could not reach your Mac."}}`)
		},
	}
	proxy.ServeHTTP(w, r)
}

// ---------------------------------------------------------------- Mac side

// Client keeps one Mac connected to a relay.
type Client struct {
	// URL is the hosted server's address ("https://manager.example.com").
	URL string
	// Key is the relay's enrolment key; Secret is this Mac's own secret.
	Key, Secret string
	// Handler answers what arrives: the paired-device gate.
	Handler http.Handler
	Log     *slog.Logger

	mu        sync.Mutex
	connected bool
	lastErr   string
	cancel    context.CancelFunc
	done      chan struct{}
}

// Address is the path a phone uses under the relay's origin.
func (c *Client) Address() string {
	return strings.TrimRight(c.URL, "/") + "/r/" + ID(c.Secret)
}

// Status reports whether the tunnel is up, and why not when it is not.
func (c *Client) Status() (connected bool, lastErr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected, c.lastErr
}

func (c *Client) set(connected bool, err string) {
	c.mu.Lock()
	c.connected, c.lastErr = connected, err
	c.mu.Unlock()
}

// Start connects in the background and reconnects until Stop.
func (c *Client) Start(parent context.Context) {
	c.mu.Lock()
	if c.cancel != nil {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	c.cancel, c.done = cancel, make(chan struct{})
	done := c.done
	c.mu.Unlock()
	go func() {
		defer close(done)
		wait := 2 * time.Second
		for ctx.Err() == nil {
			started := time.Now()
			err := c.once(ctx)
			c.set(false, errText(err))
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > 30*time.Second {
				wait = 2 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait < time.Minute {
				wait *= 2
			}
		}
	}()
}

// Stop disconnects and waits for the loop to end.
func (c *Client) Stop() {
	c.mu.Lock()
	cancel, done := c.cancel, c.done
	c.cancel, c.done = nil, nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	c.set(false, "")
}

func errText(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	return err.Error()
}

func (c *Client) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func (c *Client) once(ctx context.Context) error {
	u, err := url.Parse(strings.TrimRight(c.URL, "/") + "/relay/connect")
	if err != nil {
		return fmt.Errorf("the relay address is not valid")
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return fmt.Errorf("the relay address must start with https://")
	}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	conn, resp, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Secret}, "X-Relay-Key": {c.Key}},
	})
	cancel()
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("the relay did not accept the access key")
		}
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("that server has no relay switched on")
		}
		return fmt.Errorf("could not reach the relay: %v", err)
	}
	nc := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	// This side answers streams, so it is the yamux server.
	sess, err := yamux.Server(nc, muxConfig())
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "mux")
		return err
	}
	c.set(true, "")
	c.log().Info("relay: connected", "address", c.Address())
	srv := &http.Server{Handler: c.Handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = sess.Close()
	}()
	err = srv.Serve(sess)
	_ = sess.Close()
	_ = conn.Close(websocket.StatusNormalClosure, "")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("the connection to the relay dropped")
}
