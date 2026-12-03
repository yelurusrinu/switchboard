package main

import (
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/api"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
)

/**
 * The configurations that look fine and are not.
 *
 * Each case below is a way to end up with a Manager that starts, serves, and
 * is reachable by more people than whoever launched it intended. Startup is
 * the only moment when noticing that is cheap, which is what these guards are
 * for and why they are tested as hard as the token verification is.
 */

func validConfig() api.SSOConfig {
	return api.SSOConfig{
		Issuer:         "https://cognito-idp.ap-south-1.amazonaws.com/ap-south-1_test",
		Domain:         "example.auth.ap-south-1.amazoncognito.com",
		ClientID:       "client",
		ClientSecret:   "secret",
		RedirectURL:    "https://manager.example.com/api/v1/auth/sso/callback",
		AllowedDomains: []string{"equal.in"},
	}
}

func TestCheckSSOConfig(t *testing.T) {
	cases := []struct {
		name       string
		config     func(*api.SSOConfig)
		addr       string
		localTrust bool
		wantErr    string
	}{
		{
			name: "a properly configured public deployment",
			addr: "0.0.0.0:7777",
		},
		{
			// The desktop app: no provider, loopback, local trust. This must
			// keep working, because it is what makes the app open without a
			// sign-in wall in front of a local tool.
			name:       "the desktop app",
			config:     func(c *api.SSOConfig) { *c = api.SSOConfig{} },
			addr:       "127.0.0.1:58094",
			localTrust: true,
		},
		{
			// Local development without local trust: also fine. There is
			// nothing to protect from on loopback.
			name:   "a local dev server with no provider",
			config: func(c *api.SSOConfig) { *c = api.SSOConfig{} },
			addr:   "127.0.0.1:7777",
		},
		{
			// The one that matters: bound to the world with no way to sign in.
			name:    "public with no provider at all",
			config:  func(c *api.SSOConfig) { *c = api.SSOConfig{} },
			addr:    "0.0.0.0:7777",
			wantErr: "no identity provider is configured",
		},
		{
			// A provider with no allowlist authenticates the whole of Google.
			// Anyone with a Gmail account would be let in.
			name:    "no allowed domains",
			config:  func(c *api.SSOConfig) { c.AllowedDomains = nil },
			addr:    "0.0.0.0:7777",
			wantErr: "JCM_SSO_ALLOWED_DOMAINS is empty",
		},
		{
			name:    "no redirect URL",
			config:  func(c *api.SSOConfig) { c.RedirectURL = "" },
			addr:    "0.0.0.0:7777",
			wantErr: "JCM_SSO_REDIRECT_URL is required",
		},
		{
			// The bearer token comes back through this URL. Plain HTTP on a
			// network makes the whole flow theatre.
			name:    "a plain-HTTP callback on a real host",
			config:  func(c *api.SSOConfig) { c.RedirectURL = "http://manager.example.com/api/v1/auth/sso/callback" },
			addr:    "0.0.0.0:7777",
			wantErr: "must be https://",
		},
		{
			// Exempt, because it never leaves the machine, and because local
			// development would otherwise need a certificate.
			name:   "a plain-HTTP callback on localhost",
			config: func(c *api.SSOConfig) { c.RedirectURL = "http://localhost:7777/api/v1/auth/sso/callback" },
			addr:   "127.0.0.1:7777",
		},
		{
			// A contradiction: one setting says prove who you are, the other
			// says nobody needs to.
			name:       "local trust with a provider configured",
			addr:       "127.0.0.1:7777",
			localTrust: true,
			wantErr:    "both configured",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validConfig()
			if tc.config != nil {
				tc.config(&config)
			}
			err := checkSSOConfig(config, tc.addr, tc.localTrust)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected this to be accepted, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected this configuration to be refused")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

/**
 * The provider settings come from the environment and nowhere else.
 *
 * This is what keeps them out of the native app. The desktop bundle ships this
 * same server binary and launches it with `-addr` alone, so an unconfigured
 * environment must yield an unconfigured provider rather than some compiled-in
 * default. There is nothing to strip from the bundle because nothing is
 * embedded in the first place.
 */
func TestSSOFromEnvIsEmptyWhenUnset(t *testing.T) {
	for _, key := range []string{
		"JCM_SSO_ISSUER", "JCM_SSO_DOMAIN", "JCM_SSO_CLIENT_ID",
		"JCM_SSO_CLIENT_SECRET", "JCM_SSO_REDIRECT_URL", "JCM_SSO_ALLOWED_DOMAINS",
		"JCM_SSO_IDENTITY_PROVIDER",
	} {
		t.Setenv(key, "")
	}

	config := ssoFromEnv()
	if config.Enabled() {
		t.Fatal("an unset environment must not produce a configured provider")
	}
	if config.ClientSecret != "" || config.ClientID != "" || config.Issuer != "" {
		t.Fatalf("no credential may be compiled in, got %+v", config)
	}
	if len(config.AllowedDomains) != 0 {
		t.Fatalf("allowed domains = %v, want none", config.AllowedDomains)
	}
}

func TestSSOFromEnvReadsSettings(t *testing.T) {
	t.Setenv("JCM_SSO_ISSUER", "https://issuer.example")
	t.Setenv("JCM_SSO_DOMAIN", "pool.auth.example")
	t.Setenv("JCM_SSO_CLIENT_ID", "client")
	t.Setenv("JCM_SSO_CLIENT_SECRET", "secret")
	t.Setenv("JCM_SSO_REDIRECT_URL", "https://manager.example.com/api/v1/auth/sso/callback")
	// Spacing and an empty entry, because this is hand-written in a shell file
	// and both are what people actually type.
	t.Setenv("JCM_SSO_ALLOWED_DOMAINS", " equal.in , ,equal.co ")

	config := ssoFromEnv()
	if !config.Enabled() {
		t.Fatal("a complete environment should enable SSO")
	}
	if len(config.AllowedDomains) != 2 ||
		config.AllowedDomains[0] != "equal.in" || config.AllowedDomains[1] != "equal.co" {
		t.Fatalf("allowed domains = %#v, want the two trimmed entries", config.AllowedDomains)
	}
	// Defaulted rather than required: this pool federates one provider, so
	// asking which would be a question with a single answer.
	if config.IdentityProvider != "Google" {
		t.Fatalf("identity provider = %q, want Google by default", config.IdentityProvider)
	}
}

func clearGoogleEnv(t *testing.T) {
	for _, key := range []string{"SWITCHBOARD_GOOGLE_CLIENT_ID", "SWITCHBOARD_GOOGLE_CLIENT_SECRET", "SWITCHBOARD_PUBLIC_URL",
		"SWITCHBOARD_ALLOWED_EMAILS", "SWITCHBOARD_ALLOWED_DOMAINS", "SWITCHBOARD_DATABASE_URL"} {
		t.Setenv(key, "")
	}
}

func TestSSOFromEnvGoogle(t *testing.T) {
	clearGoogleEnv(t)
	t.Setenv("JCM_SSO_DOMAIN", "pool.auth.example")
	t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_ID", "cid.apps.googleusercontent.com")
	t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_SECRET", "placeholder")
	t.Setenv("SWITCHBOARD_PUBLIC_URL", "https://34-1-2-3.sslip.io/")
	t.Setenv("SWITCHBOARD_ALLOWED_EMAILS", "A@Example.com, b@example.com")
	t.Setenv("SWITCHBOARD_ALLOWED_DOMAINS", " @Equal.in ")

	config := ssoFromEnv()
	if config.ProviderName() != "google" || config.Domain != "" || config.IdentityProvider != "" {
		t.Fatalf("config = %+v", config)
	}
	if config.RedirectURL != "https://34-1-2-3.sslip.io/api/v1/auth/sso/callback" {
		t.Fatalf("redirect = %q", config.RedirectURL)
	}
	if strings.Join(config.AllowedEmails, ",") != "a@example.com,b@example.com" ||
		strings.Join(config.AllowedDomains, ",") != "equal.in" || config.AllowlistDB {
		t.Fatalf("allowlist = %v %v %v", config.AllowedEmails, config.AllowedDomains, config.AllowlistDB)
	}
	if err := checkSSOConfig(config, "127.0.0.1:7777", false); err != nil {
		t.Fatalf("valid google config refused: %v", err)
	}
}

func TestCheckSSOConfigGoogle(t *testing.T) {
	base := func() api.SSOConfig {
		clearGoogleEnv(t)
		t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_ID", "cid")
		t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_SECRET", "placeholder")
		t.Setenv("SWITCHBOARD_PUBLIC_URL", "https://example.com")
		t.Setenv("SWITCHBOARD_DATABASE_URL", "postgres://placeholder")
		return ssoFromEnv()
	}
	cases := []struct {
		name    string
		mutate  func(*api.SSOConfig)
		wantErr string
	}{
		{name: "valid with only a database allowlist"},
		{name: "loopback http", mutate: func(c *api.SSOConfig) { c.PublicURL = "http://127.0.0.1:7777" }},
		{name: "localhost http", mutate: func(c *api.SSOConfig) { c.PublicURL = "http://localhost:7777" }},
		{name: "ipv6 loopback http", mutate: func(c *api.SSOConfig) { c.PublicURL = "http://[::1]:7777" }},
		{name: "public http", mutate: func(c *api.SSOConfig) { c.PublicURL = "http://34-1-2-3.sslip.io" }, wantErr: "must be https://"},
		{name: "loopback lookalike", mutate: func(c *api.SSOConfig) { c.PublicURL = "http://127.0.0.1.evil.com" }, wantErr: "must be https://"},
		{name: "no scheme", mutate: func(c *api.SSOConfig) { c.PublicURL = "example.com" }, wantErr: "SWITCHBOARD_PUBLIC_URL"},
		{name: "userinfo", mutate: func(c *api.SSOConfig) { c.PublicURL = "https://a@example.com" }, wantErr: "bare origin"},
		{name: "no public url", mutate: func(c *api.SSOConfig) { c.PublicURL = "" }, wantErr: "SWITCHBOARD_PUBLIC_URL is required"},
		{name: "no secret", mutate: func(c *api.SSOConfig) { c.ClientSecret = "" }, wantErr: "SWITCHBOARD_GOOGLE_CLIENT_SECRET"},
		{name: "no allowlist at all", mutate: func(c *api.SSOConfig) { c.AllowlistDB = false }, wantErr: "nobody could sign in"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := base()
			if tc.mutate != nil {
				tc.mutate(&config)
			}
			err := checkSSOConfig(config, "0.0.0.0:7777", false)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
	if err := checkSSOConfig(base(), "127.0.0.1:7777", true); err == nil {
		t.Fatal("local trust with google was accepted")
	}
}

func TestConfigureInboxGoogle(t *testing.T) {
	clearGoogleEnv(t)
	defer func() { inbox.GoogleApp = inbox.Credentials{} }()
	o := &inbox.OAuth{After: "http://127.0.0.1:7777/inbox"}
	configureInboxGoogle(o)
	if inbox.GoogleApp.ClientID != "" || o.RedirectBase != "" || o.After != "http://127.0.0.1:7777/inbox" {
		t.Fatalf("unset env changed config: %+v %+v", inbox.GoogleApp, o)
	}
	t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_ID", "cid")
	t.Setenv("SWITCHBOARD_GOOGLE_CLIENT_SECRET", "placeholder")
	t.Setenv("SWITCHBOARD_PUBLIC_URL", "https://35-244-49-171.sslip.io/")
	configureInboxGoogle(o)
	if inbox.GoogleApp.ClientID != "cid" || o.RedirectBase != "https://35-244-49-171.sslip.io" ||
		o.CallbackURLs()["google"] != "https://35-244-49-171.sslip.io/api/oauth/gmail/callback" {
		t.Fatalf("config = %+v %+v", inbox.GoogleApp, o.CallbackURLs())
	}
}
