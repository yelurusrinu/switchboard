package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * Phones paired with this Mac (mobile app).
 *
 * The desktop Manager trusts its own machine (loopback, no sign-in). A phone
 * is not that machine, so it reaches Dispatch through a second listener, on
 * the network, that is only switched on when the person asks ("Pair a
 * phone" in Preferences) and that admits nothing but a paired device's token:
 *
 *   - Pairing is a one-time code shown as a QR on the Mac, valid 5 minutes,
 *     exchanged by the phone for its own long-lived token (only a hash kept).
 *   - Requests from a device run as the person at the Mac, like the desktop
 *     itself, but never reach terminals, the MCP endpoint, connecting or
 *     disconnecting accounts, AI access settings, updates or pairing: what a
 *     lost phone could do is read and act on mail, chats, tasks and sessions.
 *   - Unpairing a device (or switching phone access off) stops it at once.
 *
 * Reaching the Mac from outside the Wi-Fi is left to the network (Tailscale
 * or similar): nothing here is exposed to the internet by itself.
 */

const pairCodeTTL = 5 * time.Minute

type pairing struct {
	mu    sync.Mutex
	codes map[string]time.Time
	// The listener for phones, when on.
	server *http.Server
	addr   string
}

func (s *Server) pairState() *pairing {
	s.pairOnce.Do(func() { s.pair = &pairing{codes: map[string]time.Time{}} })
	return s.pair
}

// devicePathRefused: what a phone may never reach, whoever holds it.
func devicePathRefused(method, path string) bool {
	for _, p := range []string{
		"/mcp", "/ws/terminal", "/api/v1/terminal", "/api/v1/devices", "/api/v1/update",
		"/api/v1/mcp/clients", "/api/v1/dispatch", "/api/v1/runtimes", "/api/v1/providers",
	} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	// Connecting, disconnecting and deleting accounts' data stay on the Mac.
	if strings.HasPrefix(path, "/api/v1/inbox/sources/") && (method == http.MethodDelete || strings.HasSuffix(path, "/connect") || strings.HasSuffix(path, "/credentials")) {
		return true
	}
	if strings.HasPrefix(path, "/api/v1/inbox/connect") || strings.HasPrefix(path, "/api/v1/inbox/oauth") {
		return true
	}
	return false
}

// DeviceHandler is what the phone listener serves: pairing, the web app,
// and the API for a paired device's token.
func (s *Server) DeviceHandler(app http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		// The phone app is served from its own origin (tauri.localhost), so
		// every answer, the ones written right here too (pair, me, refusals),
		// needs CORS headers or the phone sees only "Failed to fetch". Same
		// allow-list as the main router: app origins, configured ones, same-origin.
		if origin := r.Header.Get("Origin"); origin != "" && (sameOrigin(origin, r.Host) || s.originAllowed(origin)) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		}
		// Preflights carry no data and no token: answered here, before the
		// token gate (which refused them, so every POST from the phone failed).
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if path == "/api/v1/devices/pair" && r.Method == http.MethodPost {
			s.handleDevicePair(w, r)
			return
		}
		// Whether this phone is paired (the app shows Pair this phone if not).
		if path == "/api/v1/devices/me" {
			_, err := s.Store.DeviceByToken(r.Context(), bearerTokenFrom(r))
			s.writeJSON(w, http.StatusOK, map[string]bool{"phone": true, "paired": err == nil})
			return
		}
		// The app itself (HTML, scripts, icons) and the version check carry no data.
		if !strings.HasPrefix(path, "/api/") && path != "/ws" && path != "/mcp" && !strings.HasPrefix(path, "/ws/") {
			app.ServeHTTP(w, r)
			return
		}
		if path == "/api/v1/bootstrap" || path == "/api/v1/app-version" || path == "/api/v1/health" {
			// Health too: the phone app checks it before pairing, to tell "this is
			// a Dispatch Mac" from "nothing there". It carries no data; a 401
			// here read as "can't reach the Manager" on the same Wi-Fi.
			app.ServeHTTP(w, r)
			return
		}
		if devicePathRefused(r.Method, path) {
			s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Not available from a phone. Do this on the Mac.", nil)
			return
		}
		token := bearerTokenFrom(r)
		if token == "" && path == "/ws" {
			token = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if _, err := s.Store.DeviceByToken(r.Context(), token); err != nil {
			s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "This phone is not paired, or was unpaired. Pair it again from Preferences → Phone on the Mac.", nil)
			return
		}
		// Past the gate: the same handlers as the desktop, as the person at it, but marked as coming from a phone so
		// that what only the Mac may do (browsing the whole disk) is not handed to it.
		r.Header.Del("Authorization")
		app.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxViaPhone, true)))
	})
}

// POST /api/v1/devices/pair {code, name}: a phone trades the QR's one-time
// code for its own token.
func (s *Server) handleDevicePair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	p := s.pairState()
	p.mu.Lock()
	exp, ok := p.codes[body.Code]
	delete(p.codes, body.Code)
	p.mu.Unlock()
	if !ok || time.Now().After(exp) {
		s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "That pairing code has expired. Show a new one on the Mac.", nil)
		return
	}
	d, token, err := s.Store.AddDevice(r.Context(), body.Name)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not pair.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"token": token, "device": d})
}

// POST /api/v1/devices/code (desktop only): switch phone access on if it is
// off, and make a one-time pairing code with the addresses a phone can use.
func (s *Server) handleDeviceCode(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Pairing a phone is for the desktop app.", nil)
		return
	}
	if err := s.startPhoneListener(); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not open phone access: "+err.Error(), err)
		return
	}
	if s.phoneOffMarker != "" {
		_ = os.Remove(s.phoneOffMarker)
	}
	// Back on: bring the internet tunnel up too, if one is saved.
	s.relay.mu.Lock()
	running := s.relay.client != nil
	s.relay.mu.Unlock()
	if !running {
		s.startRelay(context.Background())
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	code := hex.EncodeToString(b)
	p := s.pairState()
	p.mu.Lock()
	for c, exp := range p.codes {
		if time.Now().After(exp) {
			delete(p.codes, c)
		}
	}
	p.codes[code] = time.Now().Add(pairCodeTTL)
	addr := p.addr
	p.mu.Unlock()
	_, port, _ := net.SplitHostPort(addr)
	var urls []string
	// Over the internet first when the tunnel is up: it keeps working away
	// from home, where the Wi-Fi address does not.
	if ra := s.relayAddress(); ra != "" {
		urls = append(urls, ra)
	}
	for _, ip := range lanAddresses() {
		urls = append(urls, "http://"+net.JoinHostPort(ip, port))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"code": code, "urls": urls, "expiresIn": int(pairCodeTTL.Seconds())})
}

// GET /api/v1/devices: paired phones, and whether phone access is on.
func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.Store.Devices(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read devices.", err)
		return
	}
	p := s.pairState()
	p.mu.Lock()
	on := p.server != nil
	p.mu.Unlock()
	s.writeJSON(w, http.StatusOK, map[string]any{"devices": devices, "on": on})
}

// DELETE /api/v1/devices/{id}: unpair a phone.
func (s *Server) handleDeviceRemove(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.RemoveDevice(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not unpair.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}

// POST /api/v1/devices/off: close the phone listener (paired phones stay
// paired, and work again when it is switched back on).
func (s *Server) handleDevicesOff(w http.ResponseWriter, r *http.Request) {
	s.stopPhoneListener()
	s.stopRelay()
	if s.phoneOffMarker != "" {
		_ = os.WriteFile(s.phoneOffMarker, []byte("off\n"), 0o600)
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"on": false})
}

// PhoneAddr is where the phone listener binds (all interfaces, its own port).
var PhoneAddr = ":7790"

func (s *Server) startPhoneListener() error {
	p := s.pairState()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil {
		return nil
	}
	if s.phoneApp == nil {
		return errors.New("not ready")
	}
	ln, err := net.Listen("tcp", PhoneAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.DeviceHandler(s.phoneApp), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	p.server, p.addr = srv, ln.Addr().String()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (s *Server) stopPhoneListener() {
	p := s.pairState()
	p.mu.Lock()
	srv := p.server
	p.server = nil
	p.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

// lanAddresses: this Mac's private IPv4 addresses (Wi-Fi, Ethernet,
// Tailscale's 100.x), the ones a phone could reach.
func lanAddresses() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil {
				continue
			}
			ip := ipn.IP.To4()
			if ip.IsPrivate() || (ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127) {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

// ResumePhoneAccess reopens phone access at launch when phones are paired
// and it was not switched off (the switch is remembered in a marker file).
func (s *Server) ResumePhoneAccess(ctx context.Context, offMarker string) {
	s.phoneOffMarker = offMarker
	if offMarker != "" {
		if _, err := os.Stat(offMarker); err == nil {
			return
		}
	}
	if devices, err := s.Store.Devices(ctx); err == nil && len(devices) > 0 {
		_ = s.startPhoneListener()
	}
	s.startRelay(ctx)
}
