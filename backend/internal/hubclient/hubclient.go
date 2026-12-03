// Package hubclient is this Mac's side of the hub (api/hub.go on manager.dev.equal.in).
//
// First open: the person is asked for the hub's domain (filled in for them), then to sign in. Signing in opens the browser at the hub,
// which sends them through the company's Google sign-in. A person who is not on the hub's list is added as a request and the app
// waits, asking every few seconds, until an administrator lets them in. Then the hub gives this Mac its own token (kept in the
// keychain, good for the hub only), and the app pulls the sign-in apps' setup file by itself, and again every few hours.
//
// The token is what updates also use, so there is no GitHub token, `gh` login or git involved anywhere.
package hubclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

// DefaultDomain is the hub offered at first open. It is not compiled in: the Mac app's Info.plist names it and the launcher passes
// it as JCM_HUB_DOMAIN (the server binary must carry no company names, see cmd/server/embedded_secrets_test.go). Empty when unset,
// and the person types the domain.
func DefaultDomain() string { return strings.TrimSpace(os.Getenv("JCM_HUB_DOMAIN")) }

const (
	keyToken  = "hub:token"
	keyEmail  = "hub:email"
	keyDomain = "hub:domain"
	keyConfig = "hub:config-version"
)

// Secrets is the keychain.
type Secrets = inbox.Secrets

// Status is what the app shows.
type Status struct {
	// Domain is the hub this Mac uses (the default until the person changes it).
	Domain string `json:"domain"`
	// SignedIn: this Mac has its token.
	SignedIn bool   `json:"signedIn"`
	Email    string `json:"email,omitempty"`
	// Waiting: signed in at the hub, and an administrator has not let this person in yet.
	Waiting bool `json:"waiting,omitempty"`
	// Denied: an administrator said no (or removed them).
	Denied bool `json:"denied,omitempty"`
	// Error: why the last step failed, in plain words.
	Error string `json:"error,omitempty"`
	// ConfigAt and ConfigVersion: the last setup file this Mac pulled.
	// ConfigAt is a pointer so "never pulled" is absent from the JSON (a zero time.Time is a real-looking date, 1/1/1, that omitempty keeps).
	ConfigAt *time.Time `json:"configAt,omitempty"`
	// ConfigNone: the hub answered, and has no setup file yet.
	ConfigNone    bool     `json:"configNone,omitempty"`
	ConfigVersion string   `json:"configVersion,omitempty"`
	ConfigApplied []string `json:"configApplied,omitempty"`
}

// Client is this Mac's connection to the hub.
type Client struct {
	Secrets Secrets
	Version string
	HTTP    *http.Client
	Log     *slog.Logger
	// Scheme is "https" (tests use "http" for a local fake).
	Scheme string
	// Configured is called after a setup file was applied (so the app can reload what it read at start).
	OnConfig func()

	mu       sync.Mutex
	flow     string
	flowAt   time.Time
	waiting  bool
	denied   bool
	lastErr  string
	cfgAt    time.Time
	cfgNone  bool
	cfgApply []string
	polling  bool
}

// callTimeout is an ordinary call: a status, a poll, a setup file. It covers reading the body too.
var callTimeout = 20 * time.Second

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: callTimeout}
}

func (c *Client) scheme() string {
	if c.Scheme != "" {
		return c.Scheme
	}
	return "https"
}

var domainRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// CleanDomain accepts "manager.dev.equal.in" or a pasted https:// address, and refuses anything that is not a host name.
func CleanDomain(in string) (string, error) {
	d := strings.TrimSpace(in)
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	d = strings.TrimSuffix(strings.SplitN(d, "/", 2)[0], ".")
	if d == "" || !domainRe.MatchString(d) || !strings.Contains(d, ".") && !strings.HasPrefix(d, "localhost") && !strings.HasPrefix(d, "127.") {
		return "", errors.New("that does not look like a domain, for example hub.example.com")
	}
	return strings.ToLower(d), nil
}

// Domain is the hub in use.
func (c *Client) Domain() string {
	if v, err := c.Secrets.Get(keyDomain); err == nil && v != "" {
		return v
	}
	return DefaultDomain()
}

// SetDomain changes the hub. Changing it signs this Mac out of the old one (a token is good for one hub).
func (c *Client) SetDomain(in string) error {
	d, err := CleanDomain(in)
	if err != nil {
		return err
	}
	if d != c.Domain() {
		c.clearSignIn()
	}
	return c.Secrets.Set(keyDomain, d)
}

func (c *Client) base() string { return c.scheme() + "://" + c.Domain() + "/api/v1/hub" }

func (c *Client) token() string {
	v, _ := c.Secrets.Get(keyToken)
	return v
}

// Token and BaseURL let the updater use the same credentials. Empty when not signed in.
func (c *Client) Token() string { return c.token() }

// BaseURL is the hub's API root.
func (c *Client) BaseURL() string { return c.base() }

// Status reports where this Mac stands, without contacting anyone.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := Status{Domain: c.Domain(), Waiting: c.waiting, Denied: c.denied, Error: c.lastErr, ConfigApplied: c.cfgApply, ConfigNone: c.cfgNone}
	if !c.cfgAt.IsZero() {
		at := c.cfgAt
		st.ConfigAt = &at
	}
	if c.token() != "" {
		st.SignedIn = true
		st.Email, _ = c.Secrets.Get(keyEmail)
	}
	st.ConfigVersion, _ = c.Secrets.Get(keyConfig)
	return st
}

func (c *Client) setErr(msg string) {
	c.mu.Lock()
	c.lastErr = msg
	c.mu.Unlock()
}

func (c *Client) clearSignIn() {
	_ = c.Secrets.Delete(keyToken)
	_ = c.Secrets.Delete(keyEmail)
	_ = c.Secrets.Delete(keyConfig)
	c.mu.Lock()
	c.flow, c.waiting, c.denied = "", false, false
	c.mu.Unlock()
}

// SignOut forgets this Mac's token (the hub's list of Macs is the administrator's to end).
func (c *Client) SignOut() { c.clearSignIn(); c.setErr("") }

func randomFlow() string {
	b := make([]byte, 33)
	_, _ = rand.Read(b)
	return "f" + base64.RawURLEncoding.EncodeToString(b)
}

// Start begins a sign-in: the address to open in the browser. A background poll then waits for the outcome.
func (c *Client) Start(ctx context.Context) (string, error) {
	host, _ := os.Hostname()
	flow := randomFlow()
	c.mu.Lock()
	c.flow, c.flowAt, c.waiting, c.denied, c.lastErr = flow, time.Now(), false, false, ""
	c.mu.Unlock()
	q := url.Values{"flow": {flow}, "device": {strings.TrimSuffix(host, ".local")}, "v": {c.Version}}
	go c.pollLoop(context.WithoutCancel(ctx), flow)
	return c.base() + "/login?" + q.Encode(), nil
}

type pollResult struct {
	Status   string `json:"status"`
	Email    string `json:"email"`
	Token    string `json:"token"`
	DeviceID string `json:"deviceId"`
}

// pollOnce asks how the sign-in is going. Returns done when there is nothing more to wait for.
func (c *Client) pollOnce(ctx context.Context, flow string) (done bool) {
	body, _ := json.Marshal(map[string]string{"flow": flow})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/poll", bytes.NewReader(body))
	if err != nil {
		return true
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client().Do(req)
	if err != nil {
		c.setErr("could not reach " + c.Domain())
		return false // offline: keep trying until the flow runs out
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode != http.StatusOK {
		c.setErr(fmt.Sprintf("%s answered %d", c.Domain(), res.StatusCode))
		return res.StatusCode == http.StatusNotFound // not a hub: stop
	}
	var out pollResult
	_ = json.Unmarshal(raw, &out)
	c.setErr("")
	switch out.Status {
	case "pending":
		return false
	case "requested":
		c.mu.Lock()
		c.waiting, c.denied = true, false
		c.mu.Unlock()
		if out.Email != "" {
			_ = c.Secrets.Set(keyEmail, out.Email)
		}
		return false
	case "approved":
		if out.Token == "" {
			return true
		}
		_ = c.Secrets.Set(keyToken, out.Token)
		_ = c.Secrets.Set(keyEmail, out.Email)
		c.mu.Lock()
		c.flow, c.waiting, c.denied = "", false, false
		c.mu.Unlock()
		if err := c.PullConfig(ctx); err != nil && c.Log != nil {
			c.Log.Warn("hub: first setup pull failed", "error", err)
		}
		return true
	case "denied", "revoked":
		c.mu.Lock()
		c.waiting, c.denied, c.flow = false, true, ""
		c.mu.Unlock()
		return true
	default: // "expired": the hub does not know this sign-in
		// It does not know it until the browser has opened the link, which is a few seconds after the app starts asking. So an
		// unknown sign-in is "not yet" for as long as a sign-in may take, and only then is it over (the person never came back, or
		// the hub was restarted and forgot it).
		c.mu.Lock()
		young := c.flow == flow && time.Since(c.flowAt) < SignInGrace
		c.mu.Unlock()
		if young {
			return false
		}
		c.mu.Lock()
		c.waiting, c.flow = false, ""
		c.mu.Unlock()
		c.setErr("that sign-in ran out; start it again")
		return true
	}
}

// SignInGrace is how long a sign-in the hub has not heard of yet is waited for: the time to open the link and finish at Google.
var SignInGrace = 15 * time.Minute

// PollEvery is how often a waiting Mac asks. A variable so tests do not wait.
var PollEvery = 3 * time.Second

func (c *Client) pollLoop(ctx context.Context, flow string) {
	c.mu.Lock()
	if c.polling {
		// A newer flow replaces the older one's loop (the old loop sees flow changed and ends).
	}
	c.polling = true
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.polling = false; c.mu.Unlock() }()
	for {
		c.mu.Lock()
		cur, at := c.flow, c.flowAt
		c.mu.Unlock()
		if cur != flow || time.Since(at) > 24*time.Hour {
			return
		}
		if c.pollOnce(ctx, flow) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(PollEvery):
		}
	}
}

// ErrNoAccess means the hub refused this Mac's token: it was ended or the person removed.
var ErrNoAccess = errors.New("this Mac no longer has access to the hub")

// downloadTimeout bounds a whole package download (about 25 MB, and growing). The 20 s of an ordinary call covers reading the
// body too, so on a slow connection or a busy hub the update died part way with "context deadline exceeded (Client.Timeout or
// context cancellation while reading body)". Long enough for a slow line, still finite so a stalled one ends.
var downloadTimeout = 15 * time.Minute

// Get asks the hub for a path with this Mac's token. A 403 signs this Mac out, so it asks to sign in again instead of retrying.
func (c *Client) Get(ctx context.Context, path string) (*http.Response, error) {
	return c.get(ctx, path, c.client())
}

// Download is Get for a large file: the same sign-in and the same refusal handling, with time for the whole body.
func (c *Client) Download(ctx context.Context, path string) (*http.Response, error) {
	cl := c.client()
	if c.HTTP == nil {
		cl = &http.Client{Timeout: downloadTimeout}
	}
	return c.get(ctx, path, cl)
}

func (c *Client) get(ctx context.Context, path string, cl *http.Client) (*http.Response, error) {
	tok := c.token()
	if tok == "" {
		return nil, errors.New("not signed in to " + c.Domain())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Dispatch-Version", c.Version)
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		c.clearSignIn()
		c.setErr("signed out: this account no longer has access. Sign in again to ask for it.")
		return nil, ErrNoAccess
	}
	return res, nil
}

// PullConfig fetches the sign-in apps' setup file and applies it. No file published yet is not an error.
func (c *Client) PullConfig(ctx context.Context) error {
	res, err := c.Get(ctx, "/config")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		c.mu.Lock()
		c.cfgNone = true
		c.mu.Unlock()
		return nil
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the hub answered %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	var b inbox.SetupBundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return errors.New("the hub's setup file could not be read")
	}
	ver := res.Header.Get("X-Config-Version")
	if prev, _ := c.Secrets.Get(keyConfig); ver != "" && prev == ver {
		c.mu.Lock()
		c.cfgAt, c.cfgNone = time.Now(), false
		c.mu.Unlock()
		return nil // nothing new since the last pull
	}
	done, err := inbox.ImportSetup(c.Secrets, b)
	if err != nil {
		c.setErr("the hub's setup file was refused: " + err.Error())
		return err
	}
	if ver != "" {
		_ = c.Secrets.Set(keyConfig, ver)
	}
	c.mu.Lock()
	c.cfgAt, c.cfgApply, c.cfgNone = time.Now(), done, false
	c.mu.Unlock()
	c.setErr("")
	if c.OnConfig != nil {
		c.OnConfig()
	}
	return nil
}

// Run pulls the setup file now and then every few hours, while signed in.
func (c *Client) Run(ctx context.Context, every time.Duration) {
	for {
		if c.token() != "" {
			if err := c.PullConfig(ctx); err != nil && !errors.Is(err, ErrNoAccess) && c.Log != nil {
				c.Log.Info("hub: setup pull failed", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
