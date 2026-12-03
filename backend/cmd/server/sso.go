package main

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/api"
	"github.com/bhargava/equal-work-manager/backend/internal/authdb"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/oidc"
)

/**
 * Where the identity provider's settings come from.
 *
 * The environment, never a flag and never a file in the repository. Three
 * reasons, in order of how much they cost when ignored:
 *
 *   The client secret must not be in the repository, in a build script, or in
 *   a process listing. A flag value is visible to every user on the box
 *   through `ps`; an environment variable read at startup is not.
 *
 *   The native app must not carry any of this. The desktop bundle ships this
 *   same server binary, and a bundle is a file anyone who has it can unpack.
 *   Because the settings arrive from the environment of whoever launches the
 *   server, and the app launches it with `-addr` and nothing else, an
 *   unconfigured environment yields an unconfigured provider — the app gets
 *   local trust on loopback, which is what it wanted anyway. There is nothing
 *   to strip from the bundle because nothing was ever put in it.
 *
 *   A deployment can change pools without a rebuild.
 *
 * See scripts/serve.sh, which is where these are actually set on a server.
 */

// ssoFromEnv reads the provider configuration.
//
// Returns a zero config when nothing is set, which disables SSO. That is the
// correct answer for the desktop app and for local development; run below
// refuses to start a *network* listener in that state, which is the case where
// no sign-in means no protection.
func ssoFromEnv() api.SSOConfig {
	if clientID := strings.TrimSpace(os.Getenv("SWITCHBOARD_GOOGLE_CLIENT_ID")); clientID != "" {
		return googleFromEnv(clientID)
	}
	config := api.SSOConfig{
		Issuer:       strings.TrimSpace(os.Getenv("JCM_SSO_ISSUER")),
		Domain:       strings.TrimSpace(os.Getenv("JCM_SSO_DOMAIN")),
		ClientID:     strings.TrimSpace(os.Getenv("JCM_SSO_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(os.Getenv("JCM_SSO_CLIENT_SECRET")),
		RedirectURL:  strings.TrimSpace(os.Getenv("JCM_SSO_REDIRECT_URL")),
		// One provider is configured for this pool, so the hosted UI is told
		// which rather than asking a question with a single answer. Overridable
		// because a pool that later federates more than one would need it.
		IdentityProvider: envOr("JCM_SSO_IDENTITY_PROVIDER", "Google"),
	}
	for _, domain := range strings.Split(os.Getenv("JCM_SSO_ALLOWED_DOMAINS"), ",") {
		if trimmed := strings.TrimSpace(domain); trimmed != "" {
			config.AllowedDomains = append(config.AllowedDomains, trimmed)
		}
	}
	return config
}

// googleFromEnv configures sign-in directly against accounts.google.com.
func googleFromEnv(clientID string) api.SSOConfig {
	publicURL := strings.TrimRight(strings.TrimSpace(os.Getenv("SWITCHBOARD_PUBLIC_URL")), "/")
	config := api.SSOConfig{
		Provider:      api.ProviderGoogle,
		Issuer:        oidc.GoogleIssuer,
		AuthorizeURL:  oidc.GoogleAuthorizeURL,
		TokenURL:      oidc.GoogleTokenURL,
		JWKSURL:       oidc.GoogleJWKSURL,
		ClientID:      clientID,
		ClientSecret:  strings.TrimSpace(os.Getenv("SWITCHBOARD_GOOGLE_CLIENT_SECRET")),
		PublicURL:     publicURL,
		AllowedEmails: authdb.ParseEmailList(os.Getenv("SWITCHBOARD_ALLOWED_EMAILS")),
		AllowlistDB:   strings.TrimSpace(os.Getenv("SWITCHBOARD_DATABASE_URL")) != "",
	}
	if publicURL != "" {
		config.RedirectURL = publicURL + "/api/v1/auth/sso/callback"
	}
	for _, domain := range strings.Split(os.Getenv("SWITCHBOARD_ALLOWED_DOMAINS"), ",") {
		if trimmed := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "@")); trimmed != "" {
			config.AllowedDomains = append(config.AllowedDomains, trimmed)
		}
	}
	return config
}

// configureInboxGoogle points Gmail connect at our Google app and public URL when they are set.
func configureInboxGoogle(o *inbox.OAuth) {
	id := strings.TrimSpace(os.Getenv("SWITCHBOARD_GOOGLE_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("SWITCHBOARD_GOOGLE_CLIENT_SECRET"))
	if id != "" && secret != "" {
		inbox.GoogleApp = inbox.Credentials{ClientID: id, ClientSecret: secret}
	}
	if public := strings.TrimRight(strings.TrimSpace(os.Getenv("SWITCHBOARD_PUBLIC_URL")), "/"); public != "" {
		o.RedirectBase = public
		o.After = public + "/inbox"
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

/**
 * checkSSOConfig refuses the configurations that look safe and are not.
 *
 * Every one of these is a case where the Manager would start, serve, and be
 * open to more people than the operator intended. Failing at startup is the
 * only point at which that is cheap to notice.
 */
func checkSSOConfig(config api.SSOConfig, addr string, localTrust bool) error {
	loopback := api.LoopbackOnly(addr)

	if !config.Enabled() {
		// No provider. Fine on loopback, where the person at the machine is
		// the only one who can reach it. On a network address it would mean an
		// instance nobody can sign in to — or worse, one that decides it does
		// not need a sign-in.
		if !loopback && !localTrust {
			return fmt.Errorf(
				"%s is reachable from the network but no identity provider is configured; "+
					"set JCM_SSO_ISSUER, JCM_SSO_DOMAIN, JCM_SSO_CLIENT_ID, JCM_SSO_CLIENT_SECRET, "+
					"JCM_SSO_REDIRECT_URL and JCM_SSO_ALLOWED_DOMAINS, or bind 127.0.0.1", addr)
		}
		return nil
	}

	if config.Provider == api.ProviderGoogle {
		return checkGoogleConfig(config, localTrust)
	}

	// A provider with no allowlist authenticates the whole of Google. The
	// allowlist is the only thing that makes this an internal tool.
	if len(config.AllowedDomains) == 0 {
		return fmt.Errorf("JCM_SSO_ALLOWED_DOMAINS is empty; " +
			"without it any Google account could sign in, so this Manager will not start")
	}

	if config.RedirectURL == "" {
		return fmt.Errorf("JCM_SSO_REDIRECT_URL is required: it must exactly match the " +
			"callback URL registered with the identity provider")
	}

	/**
	 * The callback must be HTTPS off the local machine.
	 *
	 * The bearer token comes back through this URL. Over plain HTTP on a
	 * network it is readable by anything on the path, which would make the
	 * whole sign-in theatre: a careful OAuth flow ending in a credential sent
	 * in clear text. http://localhost is exempt because it never leaves the
	 * machine, and because that is what makes local development possible.
	 */
	if !strings.HasPrefix(config.RedirectURL, "https://") && !isLocalURL(config.RedirectURL) {
		return fmt.Errorf(
			"JCM_SSO_REDIRECT_URL is %q: sign-in returns a bearer token through this URL, "+
				"so it must be https:// unless it is localhost", config.RedirectURL)
	}

	// Both configured is a contradiction: one says "prove who you are", the
	// other says "no need". Rather than guess which was meant, say so.
	if localTrust {
		return fmt.Errorf("-local-trust and an identity provider are both configured; " +
			"local trust serves without any sign-in, so one of them is not what you meant")
	}

	return nil
}

func checkGoogleConfig(config api.SSOConfig, localTrust bool) error {
	if config.ClientSecret == "" {
		return fmt.Errorf("SWITCHBOARD_GOOGLE_CLIENT_SECRET is required when SWITCHBOARD_GOOGLE_CLIENT_ID is set")
	}
	if config.PublicURL == "" {
		return fmt.Errorf("SWITCHBOARD_PUBLIC_URL is required: the Google callback is <PUBLIC_URL>/api/v1/auth/sso/callback")
	}
	if err := checkPublicURL(config.PublicURL); err != nil {
		return err
	}
	if len(config.AllowedDomains) == 0 && len(config.AllowedEmails) == 0 && !config.AllowlistDB {
		return fmt.Errorf("SWITCHBOARD_ALLOWED_EMAILS, SWITCHBOARD_ALLOWED_DOMAINS and SWITCHBOARD_DATABASE_URL " +
			"are all empty, so nobody could sign in; set at least one")
	}
	if localTrust {
		return fmt.Errorf("-local-trust and an identity provider are both configured; " +
			"local trust serves without any sign-in, so one of them is not what you meant")
	}
	return nil
}

// checkPublicURL requires https unless the host is loopback: the bearer token returns through it.
func checkPublicURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("SWITCHBOARD_PUBLIC_URL is %q: want a bare origin such as https://host", raw)
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(parsed.Hostname()) {
			return nil
		}
	}
	return fmt.Errorf("SWITCHBOARD_PUBLIC_URL is %q: sign-in returns a bearer token through it, "+
		"so it must be https:// unless its host is loopback", raw)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// isLocalURL reports whether a URL points at this machine.
func isLocalURL(raw string) bool {
	lowered := strings.ToLower(raw)
	return strings.HasPrefix(lowered, "http://localhost:") ||
		strings.HasPrefix(lowered, "http://localhost/") ||
		strings.HasPrefix(lowered, "http://127.0.0.1:") ||
		strings.HasPrefix(lowered, "http://127.0.0.1/") ||
		strings.HasPrefix(lowered, "http://[::1]:")
}
