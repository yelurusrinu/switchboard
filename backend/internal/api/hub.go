package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The hub: the hosted Manager as the one place Dispatch on a Mac gets three things from.
 *
 *   1. who may use it: a list, kept here. A person who signs in and is not on it becomes a request an administrator decides.
 *   2. updates: the signed app package and its latest.json, not GitHub and not git.
 *   3. the sign-in apps' setup file (the connection credentials JSON), pulled by a signed-in Mac without anyone sending a file.
 *
 * How a Mac signs in (a device flow, so no token is ever in a URL or a log):
 *   the app makes a random flow id and opens /api/v1/hub/login?flow=<id> in the browser; this server sends the person through the
 *   same Cognito and Google sign-in the Manager uses; the callback records who they are against the flow; the app polls
 *   /api/v1/hub/poll with the flow id and, once the person is approved, is handed its own token, once.
 *
 * Every login, request, decision, pull and publish is a row in hub_audit (who, when, which Mac, from which address).
 */

const (
	hubFlowTTL = 15 * time.Minute
	// Once the person has signed in and is waiting for an administrator, the Mac keeps asking for a day.
	hubWaitTTL    = 24 * time.Hour
	hubMaxPackage = 300 << 20
	hubSetupName  = "setup"
)

// hubFlows are sign-ins in progress, in memory (a flow that outlives a restart is simply started again).
type hubFlows struct {
	mu sync.Mutex
	m  map[string]*hubFlow
}

type hubFlow struct {
	device, version string
	created         time.Time
	email, name     string // set by the callback
	ip              string
}

func (f *hubFlows) put(id string, fl *hubFlow) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]*hubFlow{}
	}
	for k, v := range f.m {
		if time.Since(v.created) > hubWaitTTL {
			delete(f.m, k)
		}
	}
	f.m[id] = fl
}

func (f *hubFlows) get(id string) (*hubFlow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fl, ok := f.m[id]
	ttl := hubFlowTTL
	if ok && fl.email != "" {
		ttl = hubWaitTTL
	}
	if !ok || time.Since(fl.created) > ttl {
		delete(f.m, id)
		return nil, false
	}
	return fl, true
}

func (f *hubFlows) drop(id string) {
	f.mu.Lock()
	delete(f.m, id)
	f.mu.Unlock()
}

// hubFlowKey is what is stored for a flow id: the id itself is a secret only the Mac and the browser it opened know.
func hubFlowKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

var hubFlowID = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

// clientIP is the caller's address: the proxy's X-Real-IP when the request came through the local nginx, else the socket's.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			return v
		}
	}
	return host
}

func (s *Server) hubReady(w http.ResponseWriter, r *http.Request) bool {
	if s.LocalTrust || !s.SSO.Enabled() {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "This is not the hub.", nil)
		return false
	}
	return true
}

// GET /api/v1/hub/login?flow=&device=&v= : opens the sign-in. Browser, unauthenticated.
func (s *Server) handleHubLogin(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	id := r.URL.Query().Get("flow")
	if !hubFlowID.MatchString(id) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That sign-in link is not valid. Start it again from Dispatch.", nil)
		return
	}
	key := hubFlowKey(id)
	s.hubFlows.put(key, &hubFlow{device: r.URL.Query().Get("device"), version: r.URL.Query().Get("v"), created: time.Now(), ip: clientIP(r)})
	s.startSSO(w, r, "/", key)
}

// hubFinish is the callback for a flow that started at /hub/login: who this is, and where they stand.
func (s *Server) hubFinish(w http.ResponseWriter, r *http.Request, claims *oidc.Claims, key string) {
	fl, ok := s.hubFlows.get(key)
	if !ok {
		s.hubPage(w, "That sign-in has expired", "Start it again from Dispatch.")
		return
	}
	if !claims.EmailVerified {
		s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: claims.Email, Event: "login.refused", IP: clientIP(r), Detail: "the provider did not verify the address"})
		s.hubPage(w, "Could not sign you in", "Your email address was not verified by the sign-in provider.")
		return
	}
	status, err := s.Store.HubSignIn(r.Context(), claims.Email, claims.Name)
	if err != nil {
		s.hubPage(w, "Could not sign you in", "Please try again.")
		return
	}
	fl.email, fl.name = store.NormalizeEmail(claims.Email), claims.Name
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: fl.email, Event: "login", IP: clientIP(r), Detail: status + " · " + fl.device})
	if status == store.HubRequested {
		s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: fl.email, Event: "access.requested", IP: clientIP(r), Detail: fl.device})
	}
	switch status {
	case store.HubApproved:
		s.hubPage(w, "Signed in", "You can close this tab and go back to Dispatch.")
	case store.HubRequested:
		s.hubPage(w, "Access requested", "An administrator has been asked to let "+fl.email+" in. Dispatch will finish signing in by itself once they do. You can close this tab.")
	default:
		s.hubPage(w, "No access", "This account does not have access. Ask an administrator.")
	}
}

func (s *Server) hubPage(w http.ResponseWriter, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + html.EscapeString(title) +
		`</title><body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;color:#222"><div style="text-align:center;max-width:26rem"><h2>` +
		html.EscapeString(title) + `</h2><p>` + html.EscapeString(body) + `</p></div>`))
}

// POST /api/v1/hub/poll {flow, device?, v?}: the Mac asks how its sign-in went. When approved it gets its token, once.
func (s *Server) handleHubPoll(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	var body struct {
		Flow string `json:"flow"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	if !hubFlowID.MatchString(body.Flow) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Not a sign-in.", nil)
		return
	}
	key := hubFlowKey(body.Flow)
	fl, ok := s.hubFlows.get(key)
	if !ok {
		s.writeJSON(w, http.StatusOK, map[string]any{"status": "expired"})
		return
	}
	if fl.email == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
		return
	}
	// Where they stand now, not when they signed in: an administrator may have approved them since.
	status, err := s.Store.HubSignIn(r.Context(), fl.email, fl.name)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the access list.", err)
		return
	}
	if status != store.HubApproved {
		out := map[string]any{"status": status, "email": fl.email}
		s.writeJSON(w, http.StatusOK, out)
		return
	}
	dev, token, err := s.Store.HubNewDevice(r.Context(), fl.email, fl.device, fl.version)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not sign this Mac in.", err)
		return
	}
	s.hubFlows.drop(key)
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: fl.email, Event: "device.signed-in", DeviceID: dev.ID, IP: clientIP(r), Detail: fl.device + " " + fl.version})
	s.writeJSON(w, http.StatusOK, map[string]any{"status": "approved", "email": fl.email, "token": token, "deviceId": dev.ID})
}

// hubDeviceAuth runs h for a Mac holding a valid hub token. A person who was removed, or a Mac that was ended, gets 403.
func (s *Server) hubDeviceAuth(h func(w http.ResponseWriter, r *http.Request, d store.HubDevice)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.hubReady(w, r) {
			return
		}
		token := bearerToken(r)
		d, err := s.Store.HubDeviceByToken(r.Context(), token)
		if err != nil {
			if errors.Is(err, store.ErrHubNoAccess) {
				s.Store.HubAudit(r.Context(), store.HubAuditEntry{Event: "token.refused", IP: clientIP(r), Detail: r.URL.Path})
				s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "This Mac no longer has access. Sign in again.", nil)
				return
			}
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not check access.", err)
			return
		}
		s.Store.HubTouchDevice(r.Context(), d.ID, r.Header.Get("X-Dispatch-Version"))
		h(w, r, d)
	}
}

// GET /api/v1/hub/config: the connection credentials JSON, for an approved Mac. Audited with the file's fingerprint.
func (s *Server) handleHubConfigPull(w http.ResponseWriter, r *http.Request, d store.HubDevice) {
	body, by, at, ok, err := s.Store.HubConfig(r.Context(), hubSetupName)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the setup file.", err)
		return
	}
	if !ok {
		s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: d.Email, Event: "config.pull", DeviceID: d.ID, IP: clientIP(r), Detail: "none set"})
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "No setup file has been published yet.", nil)
		return
	}
	sum := sha256.Sum256([]byte(body))
	fp := hex.EncodeToString(sum[:])[:12]
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: d.Email, Event: "config.pull", DeviceID: d.ID, IP: clientIP(r), Detail: "version " + fp + " · " + d.DeviceName})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Config-Version", fp)
	w.Header().Set("X-Config-Updated", at+" by "+by)
	_, _ = io.WriteString(w, body)
}

// PUT /api/v1/hub/config (an administrator): replaces the setup file. Checked to be a real setup file before it is kept.
func (s *Server) handleHubConfigSet(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Could not read the file.", err)
		return
	}
	var b inbox.SetupBundle
	if err := json.Unmarshal(raw, &b); err != nil || b.Format != inbox.SetupFormat {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That is not a Dispatch setup file.", nil)
		return
	}
	who := userFrom(r.Context())
	by := "admin"
	if who != nil {
		by = who.Email
		if by == "" {
			by = who.Name
		}
	}
	if err := s.Store.HubSetConfig(r.Context(), hubSetupName, string(raw), by); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not keep the setup file.", err)
		return
	}
	sum := sha256.Sum256(raw)
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: by, Event: "config.updated", IP: clientIP(r), Detail: "version " + hex.EncodeToString(sum[:])[:12]})
	s.writeJSON(w, http.StatusOK, map[string]any{"saved": true, "version": hex.EncodeToString(sum[:])[:12]})
}

var hubFileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)

// GET /api/v1/hub/latest.json and /download/{name}: the update, for an approved Mac.
func (s *Server) handleHubDownload(w http.ResponseWriter, r *http.Request, d store.HubDevice) {
	name := r.PathValue("name")
	if name == "" {
		name = "latest.json"
	}
	if !hubFileName.MatchString(name) || s.HubDir == "" {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "No such file.", nil)
		return
	}
	f, err := os.Open(filepath.Join(s.HubDir, "releases", name))
	if err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeOperationRejected, "Nothing has been published yet.", nil)
		return
	}
	defer f.Close()
	ev := "update.download"
	if name == "latest.json" {
		ev = "update.check"
	}
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: d.Email, Event: ev, DeviceID: d.ID, IP: clientIP(r), Detail: name + " · from " + d.AppVersion})
	w.Header().Set("Cache-Control", "no-store")
	if name == "latest.json" {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	st, _ := f.Stat()
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// PUT /api/v1/hub/publish/{name}: the release script uploads the package, then latest.json last. Authorised by the publish key.
func (s *Server) handleHubPublish(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	token := bearerToken(r)
	if s.HubPublishKey == "" || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.HubPublishKey)) != 1 {
		s.Store.HubAudit(r.Context(), store.HubAuditEntry{Event: "publish.refused", IP: clientIP(r), Detail: r.PathValue("name")})
		s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Not allowed to publish.", nil)
		return
	}
	name := r.PathValue("name")
	if !hubFileName.MatchString(name) || s.HubDir == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Not a valid file name.", nil)
		return
	}
	dir := filepath.Join(s.HubDir, "releases")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not make the releases folder.", err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not write the file.", err)
		return
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r.Body, hubMaxPackage+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || n > hubMaxPackage {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "The upload failed or was too large.", err)
		return
	}
	if name == "latest.json" {
		// The manifest is what Macs trust to say what is newest, so it must at least be one.
		raw, _ := os.ReadFile(tmp.Name())
		var m struct {
			Version   string         `json:"version"`
			Platforms map[string]any `json:"platforms"`
		}
		if json.Unmarshal(raw, &m) != nil || m.Version == "" || len(m.Platforms) == 0 {
			s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That is not a latest.json.", nil)
			return
		}
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError, "Could not put the file in place.", err)
		return
	}
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Event: "publish", IP: clientIP(r), Detail: fmt.Sprintf("%s · %d bytes · sha256 %s", name, n, hex.EncodeToString(h.Sum(nil))[:12])})
	s.writeJSON(w, http.StatusOK, map[string]any{"published": name, "bytes": n})
}

// The administrator's side: the list, decisions, Macs and the audit log. These use the Manager's own sign-in and roles.

// GET /api/v1/hub/admin
func (s *Server) handleHubAdmin(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	members, err := s.Store.HubMembers(r.Context())
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not read the list.", err)
		return
	}
	devices, _ := s.Store.HubDevices(r.Context())
	audit, _ := s.Store.HubAuditLog(r.Context(), r.URL.Query().Get("email"), 200)
	_, by, at, has, _ := s.Store.HubConfig(r.Context(), hubSetupName)
	s.writeJSON(w, http.StatusOK, map[string]any{"members": members, "devices": devices, "audit": audit,
		"config": map[string]any{"set": has, "updatedBy": by, "updatedAt": at}})
}

func adminName(ctx context.Context) string {
	if u := userFrom(ctx); u != nil {
		if u.Email != "" {
			return u.Email
		}
		return u.Name
	}
	return "admin"
}

// POST /api/v1/hub/members {email, decision: approved|denied|revoked | add}
func (s *Server) handleHubDecide(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Decision string `json:"decision"`
	}
	if !s.decode(w, r, &body) {
		return
	}
	by := adminName(r.Context())
	var err error
	event := "member." + body.Decision
	if body.Decision == "add" {
		err, event = s.Store.HubAddMember(r.Context(), body.Email, by), "member.added"
	} else {
		err = s.Store.HubDecide(r.Context(), body.Email, body.Decision, by)
	}
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Could not do that: "+err.Error(), err)
		return
	}
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Email: body.Email, Event: event, IP: clientIP(r), Detail: "by " + by})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// DELETE /api/v1/hub/devices/{id}
func (s *Server) handleHubDeviceEnd(w http.ResponseWriter, r *http.Request) {
	if !s.hubReady(w, r) {
		return
	}
	if err := s.Store.HubRevokeDevice(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such Mac.", err)
		return
	}
	s.Store.HubAudit(r.Context(), store.HubAuditEntry{Event: "device.ended", DeviceID: r.PathValue("id"), IP: clientIP(r), Detail: "by " + adminName(r.Context())})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var _ = url.QueryEscape
var _ = rand.Read
