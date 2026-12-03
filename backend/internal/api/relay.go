package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/bhargava/equal-work-manager/backend/internal/relay"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * Phone access over the internet (the relay).
 *
 * Hosted side: a Dispatch server started with JCM_RELAY_KEY accepts Macs at
 * /relay/connect and forwards /r/<id>/... to the one that owns <id>
 * (internal/relay). It keeps nothing.
 *
 * Mac side: with a relay address and its access key saved (Preferences →
 * Phone), the Mac dials out and answers what comes through with the same
 * paired-device gate as the Wi-Fi listener, so a phone still needs its own
 * token. The Mac's secret, which makes its address, and the access key sit in
 * the keychain, never in the database or a log. The address is public once it
 * is in a pairing QR; it opens only the paired-device gate.
 *
 * Switching phone access off also drops the tunnel.
 */

const (
	relaySecretKey = "relay.secret"
	relayKeyKey    = "relay.key"
	relayURLKey    = "relay.url"
)

type relayState struct {
	mu     sync.Mutex
	client *relay.Client
}

func (s *Server) relayConfig() (addr, key, secret string) {
	if s.Inbox == nil {
		return "", "", ""
	}
	sec := s.Inbox.Secrets
	addr, _ = sec.Get(relayURLKey)
	key, _ = sec.Get(relayKeyKey)
	secret, _ = sec.Get(relaySecretKey)
	return
}

// cleanRelayURL keeps the origin of an https address ("http" only for a
// loopback test relay).
func cleanRelayURL(in string) (string, bool) {
	raw := strings.TrimSpace(in)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && LoopbackOnly(u.Host)) {
		return "", false
	}
	return u.Scheme + "://" + u.Host, true
}

// startRelay (re)starts the tunnel from what is saved. A no-op when nothing
// is saved or phone access is off.
//
// JCM_NO_RELAY=1 keeps it from dialing out at all. A copy of the database run for testing carries the relay settings
// (the secret is in the shared keychain), and a second Mac on the same address displaces the real one: a phone loses
// the Mac. Anything started on a copy of real data must set it.
func (s *Server) startRelay(ctx context.Context) {
	s.stopRelay()
	if os.Getenv("JCM_NO_RELAY") != "" {
		return
	}
	addr, key, secret := s.relayConfig()
	if addr == "" || key == "" || secret == "" || s.phoneApp == nil {
		return
	}
	if s.phoneOffMarker != "" {
		if _, err := os.Stat(s.phoneOffMarker); err == nil {
			return
		}
	}
	c := &relay.Client{URL: addr, Key: key, Secret: secret, Handler: s.DeviceHandler(s.phoneApp), Log: s.Log}
	s.relay.mu.Lock()
	s.relay.client = c
	s.relay.mu.Unlock()
	c.Start(ctx)
}

func (s *Server) stopRelay() {
	s.relay.mu.Lock()
	c := s.relay.client
	s.relay.client = nil
	s.relay.mu.Unlock()
	if c != nil {
		c.Stop()
	}
}

// relayAddress is what a phone should use, when the tunnel is up.
func (s *Server) relayAddress() string {
	s.relay.mu.Lock()
	c := s.relay.client
	s.relay.mu.Unlock()
	if c == nil {
		return ""
	}
	if ok, _ := c.Status(); !ok {
		return ""
	}
	return c.Address()
}

// GET /api/v1/devices/relay (desktop only): what is saved and whether the
// tunnel is up. The key is never sent back.
func (s *Server) handleRelayStatus(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Phone access is set up on the Mac.", nil)
		return
	}
	addr, key, _ := s.relayConfig()
	out := map[string]any{"url": addr, "configured": addr != "" && key != "", "connected": false}
	s.relay.mu.Lock()
	c := s.relay.client
	s.relay.mu.Unlock()
	if c != nil {
		ok, why := c.Status()
		out["connected"], out["error"], out["address"] = ok, why, c.Address()
	}
	if s.phoneOffMarker != "" {
		if _, err := os.Stat(s.phoneOffMarker); err == nil {
			out["off"] = true
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// PUT /api/v1/devices/relay {url, key}: save the relay and connect.
func (s *Server) handleRelaySet(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust || s.Inbox == nil {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Phone access is set up on the Mac.", nil)
		return
	}
	var body struct {
		URL string `json:"url"`
		Key string `json:"key"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	addr, ok := cleanRelayURL(body.URL)
	if !ok {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Enter the relay's https address, for example https://manager.example.com.", nil)
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		// Keep the saved key when only the address changes.
		_, key, _ = s.relayConfig()
	}
	if key == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Enter the relay's access key.", nil)
		return
	}
	_, _, secret := s.relayConfig()
	if secret == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	sec := s.Inbox.Secrets
	if err := sec.Set(relayURLKey, addr); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not keep the relay settings: "+err.Error(), err)
		return
	}
	if err := sec.Set(relayKeyKey, key); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not keep the relay settings: "+err.Error(), err)
		return
	}
	if err := sec.Set(relaySecretKey, secret); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeOperationRejected, "Could not keep the relay settings: "+err.Error(), err)
		return
	}
	// Saving is switching phone access on.
	if s.phoneOffMarker != "" {
		_ = os.Remove(s.phoneOffMarker)
	}
	s.startRelay(context.Background())
	s.handleRelayStatus(w, r)
}

// DELETE /api/v1/devices/relay: forget the relay and disconnect.
func (s *Server) handleRelayRemove(w http.ResponseWriter, r *http.Request) {
	if !s.LocalTrust || s.Inbox == nil {
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Phone access is set up on the Mac.", nil)
		return
	}
	s.stopRelay()
	for _, k := range []string{relayURLKey, relayKeyKey, relaySecretKey} {
		_ = s.Inbox.Secrets.Delete(k)
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}
