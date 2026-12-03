package inbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

/**
 * App setup for new installs: which sign-in apps (Google, Slack,
 * Microsoft) this Mac has, and a way to bring them in without equal-focus
 * on disk.
 *
 * A Dispatch that is already set up exports a setup file (the apps' ids
 * and secrets, plus the Workspace domain and Microsoft organisations it
 * offers). A teammate opens it in Preferences → Connectors and every
 * Connect button works. The file holds secrets: share it privately (not in
 * a channel), the same way the apps' secrets were shared before.
 *
 * Nothing is compiled in: the file is the only way identities and secrets
 * reach a new install, besides pasting them by hand.
 */

// SetupFormat marks a Dispatch setup file.
const SetupFormat = "dispatch-setup/1"

// SetupBundle is a setup file.
type SetupBundle struct {
	Format        string                 `json:"format"`
	Apps          map[string]Credentials `json:"apps"`
	GoogleDomain  string                 `json:"googleDomain,omitempty"`
	MicrosoftOrgs []MicrosoftOrg         `json:"microsoftOrgs,omitempty"`
}

// SetupProviders are the apps a setup file can carry.
var SetupProviders = []string{"google", "slack", "microsoft"}

// connectorConfigPath is where LoadConnectorConfig read from, so an import
// can add to it.
var connectorConfigPath string

// AppStatus reports which providers have a sign-in app on this Mac.
func AppStatus(s Secrets) map[string]bool {
	out := map[string]bool{}
	for _, p := range SetupProviders {
		c, err := LoadCredentials(s, p)
		out[p] = err == nil && c.ClientID != "" && c.ClientSecret != ""
	}
	return out
}

// FocusAvailable reports whether an equal-focus checkout with an API .env
// is at dir (the old way to set up; most installs do not have one).
func FocusAvailable(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "apps", "api", ".env"))
	return err == nil && !st.IsDir()
}

// ExportSetup builds the setup file from this Mac's apps and organisations.
func ExportSetup(s Secrets) (SetupBundle, error) {
	b := SetupBundle{Format: SetupFormat, Apps: map[string]Credentials{}, GoogleDomain: GoogleDomain}
	for _, p := range SetupProviders {
		if c, err := LoadCredentials(s, p); err == nil && c.ClientID != "" && c.ClientSecret != "" {
			b.Apps[p] = c
		}
	}
	seen := map[string]bool{}
	for _, o := range MicrosoftOrgs(s) {
		if k, ok := KnownOrgApp(o.Domain); ok && o.Label == "" {
			o.Label = k.Label
		}
		seen[o.Domain] = true
		b.MicrosoftOrgs = append(b.MicrosoftOrgs, o)
	}
	// Known organisations without a kept secret still travel (id and
	// tenant), so the teammate is asked only for the secret.
	for _, k := range KnownMicrosoftOrgs {
		if !seen[k.Domain] {
			b.MicrosoftOrgs = append(b.MicrosoftOrgs, MicrosoftOrg{Domain: k.Domain, Label: k.Label, Credentials: Credentials{ClientID: k.ClientID, Tenant: k.Tenant}})
		}
	}
	if len(b.Apps) == 0 && len(b.MicrosoftOrgs) == 0 {
		return b, errors.New("this Mac has no sign-in apps to share yet")
	}
	return b, nil
}

// ImportSetup saves a setup file's apps to the keychain and its domain and
// organisations to the connectors config. Returns which providers it set.
func ImportSetup(s Secrets, b SetupBundle) ([]string, error) {
	if b.Format != SetupFormat {
		return nil, errors.New("this is not a Dispatch setup file")
	}
	var done []string
	for _, p := range SetupProviders {
		c, ok := b.Apps[p]
		c.ClientID, c.ClientSecret, c.Tenant = strings.TrimSpace(c.ClientID), strings.TrimSpace(c.ClientSecret), strings.TrimSpace(c.Tenant)
		if !ok || c.ClientID == "" || c.ClientSecret == "" {
			continue
		}
		if err := SaveCredentials(s, p, c); err != nil {
			return done, err
		}
		done = append(done, p)
	}
	var known []MicrosoftOrg
	for _, o := range b.MicrosoftOrgs {
		o.Domain = strings.ToLower(strings.TrimSpace(o.Domain))
		if o.Domain == "" {
			continue
		}
		known = append(known, MicrosoftOrg{Domain: o.Domain, Label: o.Label, Credentials: Credentials{ClientID: o.ClientID, Tenant: o.Tenant}})
		if o.ClientSecret != "" && o.ClientID != "" {
			if err := SaveMicrosoftOrg(s, o); err != nil {
				return done, err
			}
		}
	}
	if len(known) > 0 || b.GoogleDomain != "" {
		mergeConnectorConfig(strings.TrimSpace(b.GoogleDomain), known)
		if len(known) > 0 {
			done = append(done, "organisations")
		}
	}
	if len(done) == 0 {
		return nil, errors.New("the setup file has no apps in it")
	}
	return done, nil
}

// mergeConnectorConfig adds organisations (and the domain, when none is
// set) to the connectors config, in memory and on disk when its path is known.
func mergeConnectorConfig(domain string, orgs []MicrosoftOrg) {
	if GoogleDomain == "" {
		GoogleDomain = domain
	}
	for _, o := range orgs {
		if _, ok := KnownOrgApp(o.Domain); !ok {
			KnownMicrosoftOrgs = append(KnownMicrosoftOrgs, o)
		}
	}
	if connectorConfigPath == "" {
		return
	}
	cfg := struct {
		GoogleDomain  string         `json:"googleDomain,omitempty"`
		MicrosoftOrgs []MicrosoftOrg `json:"microsoftOrgs,omitempty"`
	}{GoogleDomain: GoogleDomain}
	for _, k := range KnownMicrosoftOrgs {
		// The config keeps ids and tenants only; secrets stay in the keychain.
		cfg.MicrosoftOrgs = append(cfg.MicrosoftOrgs, MicrosoftOrg{Domain: k.Domain, Label: k.Label, Credentials: Credentials{ClientID: k.ClientID, Tenant: k.Tenant}})
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(connectorConfigPath), 0o700)
	_ = os.WriteFile(connectorConfigPath, raw, 0o600)
}
