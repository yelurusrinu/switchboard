package inbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

/**
 * OAuth for Gmail and Slack, ported from equal-focus's routes/oauth-gmail.ts
 * and routes/oauth-slack.ts.
 *
 * Same OAuth apps: the client id and secret are imported from equal-focus's
 * configuration (or typed in), so no new Google or Slack app is needed. Those
 * apps have `http://localhost:3001/api/oauth/<source>/callback` registered
 * for local development, and a provider only redirects to a registered URL.
 * So during a connect the Manager listens on that address for the one
 * callback, then stops. If equal-focus is running on 3001 at that moment,
 * the connect says so instead of failing strangely.
 *
 * Scopes are the subset the Inbox uses: read, plus Gmail's modify for "mark
 * read"; equal-focus asks for calendar, sheets and contacts too, which the
 * Inbox does not need.
 */

// DefaultRedirectBase is where equal-focus's OAuth apps redirect in local dev.
const DefaultRedirectBase = "http://localhost:3001"

var gmailScopes = []string{
	"https://www.googleapis.com/auth/gmail.readonly",
	"https://www.googleapis.com/auth/gmail.modify",
	// Today's meetings, so meeting notes start with their title and
	// attendees (read only; asked at connect, so older accounts reconnect).
	"https://www.googleapis.com/auth/calendar.readonly",
	// Creating an event with guests (an invite): only ever after the person approves it in Dispatch.
	"https://www.googleapis.com/auth/calendar.events",
	"openid",
	"email",
}

// Same user scopes as equal-focus: search + every conversation type, which
// its DM sync needs (im:read is what makes conversations.list return DMs).
var slackUserScopes = []string{
	"channels:history", "groups:history", "im:history", "mpim:history",
	"channels:read", "groups:read", "im:read", "mpim:read",
	"search:read", "users:read", "reactions:read",
	// Emails on people, so "message asha@x.in" finds her (reconnect to grant).
	"users:read.email",
	// Replying and reacting from the Inbox, as you. The equal-focus Slack
	// app already allows chat:write for users; reactions:write needs adding
	// to the app's user scopes, and until it is, a reaction says so.
	"chat:write", "reactions:write",
	// Images and files people post, shown in the reader.
	"files:read",
	// Sending files and pasted pictures in a reply.
	"files:write",
	// The workspace's own emoji (:cool-doge:), drawn as their images.
	"emoji:read",
	// Reading here marks it read in Slack too (conversations.mark, C9).
	// im:write is already granted; the others are asked at the next connect,
	// and until then only DMs are marked.
	"im:write", "channels:write", "groups:write", "mpim:write",
}

// Provider names for credentials: Gmail uses the Google app.
func providerFor(source string) string {
	if source == "gmail" {
		return "google"
	}
	if isMicrosoft(source) {
		return "microsoft"
	}
	return source
}

// Connected is what a finished connect reports back.
type Connected struct {
	Source string
	// Conn is the connection it fills ("gmail~2"); Source is the kind.
	Conn    string
	Account string
	Config  map[string]string
	Tokens  Tokens
}

// OAuth runs connects. One at a time: they share the loopback port.
type OAuth struct {
	Secrets      Secrets
	RedirectBase string
	HTTP         *http.Client
	// Done is called with each finished connect, from the callback goroutine.
	Done func(Connected)
	// After is where the browser lands when it is over.
	After string
	// AppLink, when set (the Mac app), opens the app itself at the end
	// (dispatch://inbox): the sign-in happened in the browser, the work is in
	// the app, so that is where you are sent back to.
	AppLink string

	mu      sync.Mutex
	pending *pendingConnect
}

type pendingConnect struct {
	source string
	creds  Credentials
	// conn is the connection being connected ("gmail", "gmail~2").
	conn   string
	state  string
	srv    *http.Server
	result chan error
	// scopes asked (Microsoft); fellBack once the basics were asked instead.
	scopes   []string
	fellBack bool
}

func (o *OAuth) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (o *OAuth) base() string {
	if o.RedirectBase != "" {
		return strings.TrimRight(o.RedirectBase, "/")
	}
	return DefaultRedirectBase
}

func (o *OAuth) callbackURL(source string) string {
	return fmt.Sprintf("%s/api/oauth/%s/callback", o.base(), source)
}

// CallbackURLs: the redirect each sign-in app must allow, by provider.
func (o *OAuth) CallbackURLs() map[string]string {
	return map[string]string{"google": o.callbackURL("gmail"), "slack": o.callbackURL("slack"), "microsoft": o.callbackURL("microsoft")}
}

// ErrNoCredentials means the OAuth app is not configured.
var ErrNoCredentials = errors.New("the OAuth app for this source is not set up")

/**
 * Start begins a connect: it opens the callback listener and returns the
 * provider's consent URL for the browser. The listener closes after the
 * callback, or after ten minutes.
 */
func (o *OAuth) Start(source string, conn ...string) (string, error) {
	target := source
	if len(conn) > 0 && conn[0] != "" {
		target = conn[0]
	}
	creds, err := CredentialsFor(o.Secrets, providerFor(source), target)
	if err != nil {
		return "", ErrNoCredentials
	}
	state := randomState()
	var consent string
	switch source {
	case "gmail":
		q := url.Values{
			"client_id":     {creds.ClientID},
			"redirect_uri":  {o.callbackURL(source)},
			"response_type": {"code"},
			"scope":         {strings.Join(gmailScopes, " ")},
			"access_type":   {"offline"},
			// Pick the account every time, so a second one can be added.
			"prompt":                 {"consent select_account"},
			"include_granted_scopes": {"true"},
			"state":                  {state},
		}
		if GoogleDomain != "" {
			// Your Google Workspace domain first in the account picker.
			q.Set("hd", GoogleDomain)
		}
		consent = "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode()
	case "slack":
		q := url.Values{
			"client_id":    {creds.ClientID},
			"user_scope":   {strings.Join(slackUserScopes, ",")},
			"redirect_uri": {o.callbackURL(source)},
			"state":        {state},
		}
		consent = "https://slack.com/oauth/v2/authorize?" + q.Encode()
	case "microsoft":
		consent = o.microsoftConsent(creds, state)
	default:
		return "", fmt.Errorf("unknown source %q", source)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.pending != nil {
		o.stopLocked()
	}
	if !o.listens() {
		p := &pendingConnect{source: source, creds: creds, conn: target, state: state, result: make(chan error, 1)}
		o.pending = p
		o.expire(p)
		return consent, nil
	}
	u, _ := url.Parse(o.base())
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	// localhost may resolve to ::1 first; the browser follows the redirect
	// to whichever it resolves, so listen on both loopbacks when possible.
	port := host[strings.LastIndex(host, ":")+1:]
	// The previous connect's listener is closed above, but the socket can
	// take a moment to let go: try for up to two seconds before blaming
	// something else for holding the port. (A second Connect click, or Add
	// account right after Connect, used to fail here with our own listener.)
	var ln net.Listener
	for i := 0; i < 20; i++ {
		if ln, err = net.Listen("tcp", "127.0.0.1:"+port); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return "", fmt.Errorf("port %s is in use by another app. Quit it for a moment and connect again: the sign-in apps only return to %s", port, o.base())
	}
	ln6, _ := net.Listen("tcp", "[::1]:"+port)

	p := &pendingConnect{source: source, conn: target, state: state, result: make(chan error, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/oauth/"+source+"/callback", func(w http.ResponseWriter, r *http.Request) {
		o.handleCallback(w, r, p, creds)
	})
	p.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	if ln6 != nil {
		go func() { _ = p.srv.Serve(ln6) }()
	}
	o.pending = p
	o.expire(p)
	return consent, nil
}

func (o *OAuth) expire(p *pendingConnect) {
	go func() {
		select {
		case <-p.result:
		case <-time.After(10 * time.Minute):
		}
		o.mu.Lock()
		if o.pending == p {
			o.stopLocked()
		}
		o.mu.Unlock()
	}()
}

// listens reports whether connects open their own loopback listener; a public
// RedirectBase (SWITCHBOARD_PUBLIC_URL) is served by the main server's HandleCallback.
func (o *OAuth) listens() bool {
	u, err := url.Parse(o.base())
	if err != nil {
		return true
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// HandleCallback is GET /api/oauth/{source}/callback on the main server, used when !listens().
func (o *OAuth) HandleCallback(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	p := o.pending
	o.mu.Unlock()
	if o.listens() || p == nil || p.source != r.PathValue("source") {
		o.respondDone(w, "", errors.New("no sign-in is in progress; start again from Switchboard"))
		return
	}
	o.handleCallback(w, r, p, p.creds)
}

// stopLocked ends the pending connect's listener. Closed at once, not in the
// background: the next connect binds the same port straight after.
func (o *OAuth) stopLocked() {
	if o.pending == nil {
		return
	}
	srv := o.pending.srv
	o.pending = nil
	if srv != nil {
		_ = srv.Close()
	}
}

// respondDone is the page the browser shows when a connect is over. In the
// Mac app a success goes straight back to the app and the tab closes itself.
var sourceLabels = map[string]string{
	"gmail": "Gmail", "slack": "Slack", "freshdesk": "Freshdesk", "whatsapp": "WhatsApp",
	"microsoft": "Outlook", "outlook": "Outlook", "teams": "Teams",
}

func sourceLabel(source string) string {
	if l, ok := sourceLabels[strings.SplitN(source, "~", 2)[0]]; ok {
		return l
	}
	return "Your account"
}

const donePage = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>%s · Switchboard</title>
<style>
*{box-sizing:border-box;margin:0}
:root{--bg:#f0f7f6;--card:#fff;--fg:#0f172a;--muted:#475569;--line:#e2e8f0;--brand:#0d9488;--brand2:#0f766e;--ok:#d1fae5;--okfg:#047857;--bad:#fee2e2;--badfg:#b91c1c}
@media (prefers-color-scheme:dark){:root{--bg:#0b1414;--card:#121c1c;--fg:#e2e8f0;--muted:#94a3b8;--line:#1f2d2d;--ok:#064e3b;--okfg:#6ee7b7;--bad:#4c1d1d;--badfg:#fca5a5}}
body{min-height:100vh;display:grid;place-items:center;padding:16px;background:radial-gradient(1200px 600px at 10%% -10%%,rgba(13,148,136,.14),transparent),var(--bg);font:15px/1.5 -apple-system,system-ui,"Segoe UI",sans-serif;color:var(--fg)}
.card{width:100%%;max-width:420px;background:var(--card);border:1px solid var(--line);border-radius:20px;padding:32px 28px;text-align:center;box-shadow:0 20px 50px -20px rgba(15,23,42,.25)}
.brand{font-size:12px;letter-spacing:.14em;text-transform:uppercase;color:var(--muted);margin-bottom:20px;font-weight:600}
.icon{width:64px;height:64px;border-radius:50%%;display:grid;place-items:center;margin:0 auto 18px;background:var(--%s);color:var(--%sfg)}
h1{font-size:22px;font-weight:700;margin-bottom:8px}
p{color:var(--muted)}
.btn{display:inline-block;margin-top:24px;padding:11px 22px;border-radius:12px;background:linear-gradient(135deg,var(--brand),var(--brand2));color:#fff;text-decoration:none;font-weight:600}
.btn:focus-visible{outline:3px solid var(--brand);outline-offset:3px}
.hint{margin-top:14px;font-size:13px}
</style></head><body><main class="card">
<div class="brand">Switchboard</div>
<div class="icon" aria-hidden="true">%s</div>
<h1>%s</h1><p role="%s">%s</p>%s%s
</main>%s</body></html>`

const iconOK = `<svg width="30" height="30" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`
const iconBad = `<svg width="30" height="30" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"><path d="M12 8v5M12 16.5v.5"/><circle cx="12" cy="12" r="10"/></svg>`

func (o *OAuth) respondDone(w http.ResponseWriter, source string, err error) {
	label := sourceLabel(source)
	title, body := label+" connected", "Switchboard can now read and triage it. Taking you back to your Inbox…"
	tone, icon, role := "ok", iconOK, "status"
	if err != nil {
		title, body = "Could not connect "+label, err.Error()
		tone, icon, role = "bad", iconBad, "alert"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	target := o.After
	if o.AppLink != "" {
		target = o.AppLink
	}
	back, hint, open := "", "", ""
	if target != "" {
		back = fmt.Sprintf(`<a class="btn" href="%s">Back to Switchboard</a>`, html.EscapeString(target))
		if err == nil {
			delay := 2000
			if o.AppLink != "" {
				delay = 0
			}
			hint = `<p class="hint">You can also close this tab.</p>`
			open = fmt.Sprintf(`<script>setTimeout(function(){location.href=%q;setTimeout(function(){window.close()},1500)},%d)</script>`, target, delay)
		}
	} else if err == nil {
		body = "You can close this tab and go back to Switchboard."
	}
	fmt.Fprintf(w, donePage, html.EscapeString(title), tone, tone, icon, html.EscapeString(title), role, html.EscapeString(body), back, hint, open)
}

func (o *OAuth) handleCallback(w http.ResponseWriter, r *http.Request, p *pendingConnect, creds Credentials) {
	q := r.URL.Query()
	respond := func(err error) { o.respondDone(w, p.source, err) }
	// A request without this connect's state is not the provider's answer
	// (a stale tab, a stray request): refuse it, and keep waiting for the
	// real one rather than cancelling the sign-in in progress.
	if q.Get("state") != p.state {
		respond(errors.New("the sign-in link expired or was used twice; start again from Switchboard"))
		return
	}
	finish := func(err error) {
		select {
		case p.result <- err:
		default:
		}
		respond(err)
	}
	if e := q.Get("error"); e != "" {
		// Microsoft: the organisation needs an admin to approve something
		// asked for, and the user went back. Ask again for the basics only
		// (same tab, same sign-in), instead of failing.
		if p.source == "microsoft" && !p.fellBack && microsoftRefused(e, q.Get("error_description")) {
			p.fellBack = true
			p.scopes = microsoftFallbackScopes
			http.Redirect(w, r, o.microsoftConsent(creds, p.state, p.scopes...), http.StatusFound)
			return
		}
		if d := q.Get("error_description"); d != "" {
			finish(fmt.Errorf("the provider said: %s", microsoftHint(firstLine(d))))
			return
		}
		finish(fmt.Errorf("the provider said: %s", e))
		return
	}
	code := q.Get("code")
	if code == "" {
		finish(errors.New("no authorisation code came back"))
		return
	}
	var (
		connected Connected
		err       error
	)
	switch p.source {
	case "gmail":
		connected, err = o.exchangeGoogle(r.Context(), creds, code)
	case "slack":
		connected, err = o.exchangeSlack(r.Context(), creds, code)
	case "microsoft":
		connected, err = o.exchangeMicrosoft(r.Context(), creds, code, p.scopes)
	}
	if err == nil {
		connected.Conn = p.conn
		err = SaveTokens(o.Secrets, p.conn, connected.Tokens)
	}
	if err == nil && o.Done != nil {
		o.Done(connected)
	}
	finish(err)
}

func (o *OAuth) exchangeGoogle(ctx context.Context, creds Credentials, code string) (Connected, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"redirect_uri":  {o.callbackURL("gmail")},
		"grant_type":    {"authorization_code"},
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error_description"`
	}
	if err := o.postForm(ctx, "https://oauth2.googleapis.com/token", form, &tok); err != nil {
		return Connected{}, err
	}
	if tok.AccessToken == "" {
		return Connected{}, fmt.Errorf("token exchange failed: %s", tok.Error)
	}
	var profile struct {
		Email string `json:"email"`
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v3/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	if res, err := o.client().Do(req); err == nil {
		_ = json.NewDecoder(res.Body).Decode(&profile)
		res.Body.Close()
	}
	return Connected{
		Source:  "gmail",
		Account: profile.Email,
		Config:  map[string]string{"email": profile.Email},
		Tokens: Tokens{
			AccessToken:  tok.AccessToken,
			RefreshToken: tok.RefreshToken,
			ExpiresAt:    time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC().Format(time.RFC3339),
		},
	}, nil
}

func (o *OAuth) exchangeSlack(ctx context.Context, creds Credentials, code string) (Connected, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"redirect_uri":  {o.callbackURL("slack")},
	}
	var body struct {
		OK          bool   `json:"ok"`
		Error       string `json:"error"`
		AccessToken string `json:"access_token"`
		Team        struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"team"`
		AuthedUser struct {
			ID          string `json:"id"`
			AccessToken string `json:"access_token"`
		} `json:"authed_user"`
	}
	if err := o.postForm(ctx, "https://slack.com/api/oauth.v2.access", form, &body); err != nil {
		return Connected{}, err
	}
	if !body.OK || body.AuthedUser.AccessToken == "" {
		return Connected{}, fmt.Errorf("token exchange failed: %s", body.Error)
	}
	return Connected{
		Source:  "slack",
		Account: body.Team.Name,
		Config:  map[string]string{"teamId": body.Team.ID, "teamName": body.Team.Name, "slackUserId": body.AuthedUser.ID},
		Tokens:  Tokens{AccessToken: body.AuthedUser.AccessToken, BotToken: body.AccessToken},
	}, nil
}

func (o *OAuth) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := o.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(out)
}

/**
 * GoogleAccessToken returns a live Gmail access token, refreshing it when it
 * is within a minute of expiry and saving the new one (equal-focus's
 * getAccessToken rule).
 */
func GoogleAccessToken(ctx context.Context, s Secrets, hc *http.Client, conn ...string) (string, error) {
	key := "gmail"
	if len(conn) > 0 && conn[0] != "" {
		key = conn[0]
	}
	t, err := LoadTokens(s, key)
	if err != nil {
		return "", err
	}
	if exp, err := time.Parse(time.RFC3339, t.ExpiresAt); err == nil && time.Until(exp) > time.Minute {
		return t.AccessToken, nil
	}
	if t.RefreshToken == "" {
		return "", errors.New("Gmail's sign-in expired and there is no refresh token; connect again")
	}
	creds, err := LoadCredentials(s, "google")
	if err != nil {
		return "", ErrNoCredentials
	}
	form := url.Values{
		"client_id":     {creds.ClientID},
		"client_secret": {creds.ClientSecret},
		"refresh_token": {t.RefreshToken},
		"grant_type":    {"refresh_token"},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}
	_ = json.NewDecoder(res.Body).Decode(&tok)
	if tok.AccessToken == "" {
		return "", fmt.Errorf("could not refresh Gmail's sign-in (%s); connect again", tok.Error)
	}
	t.AccessToken = tok.AccessToken
	t.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)
	_ = SaveTokens(s, key, t)
	return t.AccessToken, nil
}

func randomState() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
