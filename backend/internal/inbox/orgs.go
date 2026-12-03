package inbox

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
)

/**
 * Microsoft organisations this Manager knows: an Azure app per tenant
 * (MoneyOne's, OneMoney's), entered once and kept in the keychain under
 * "org:microsoft:<domain>". Adding a Microsoft account is then a choice of
 * organisation, not a form; the app's details are copied to the new
 * connection. Disconnecting an account leaves its organisation's app.
 */
type MicrosoftOrg struct {
	Domain string `json:"domain"`
	Label  string `json:"label"`
	Credentials
}

const orgIndexKey = "orgs:microsoft"

func orgKey(domain string) string { return "org:microsoft:" + strings.ToLower(domain) }

// MicrosoftOrgs are the organisations kept, by domain.
func MicrosoftOrgs(s Secrets) []MicrosoftOrg {
	raw, err := s.Get(orgIndexKey)
	if err != nil {
		return nil
	}
	var domains []string
	_ = json.Unmarshal([]byte(raw), &domains)
	var out []MicrosoftOrg
	for _, d := range domains {
		v, err := s.Get(orgKey(d))
		if err != nil {
			continue
		}
		var o MicrosoftOrg
		if json.Unmarshal([]byte(v), &o) == nil && o.ClientID != "" {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

// SaveMicrosoftOrg keeps an organisation's app (a new one, or replacing its details).
func SaveMicrosoftOrg(s Secrets, o MicrosoftOrg) error {
	o.Domain = strings.ToLower(strings.TrimSpace(o.Domain))
	raw, _ := json.Marshal(o)
	if err := s.Set(orgKey(o.Domain), string(raw)); err != nil {
		return err
	}
	var domains []string
	if v, err := s.Get(orgIndexKey); err == nil {
		_ = json.Unmarshal([]byte(v), &domains)
	}
	for _, d := range domains {
		if d == o.Domain {
			return nil
		}
	}
	domains = append(domains, o.Domain)
	idx, _ := json.Marshal(domains)
	return s.Set(orgIndexKey, string(idx))
}

// MicrosoftOrg is one kept organisation, by domain.
func MicrosoftOrgFor(s Secrets, domain string) (MicrosoftOrg, bool) {
	for _, o := range MicrosoftOrgs(s) {
		if o.Domain == strings.ToLower(strings.TrimSpace(domain)) {
			return o, true
		}
	}
	return MicrosoftOrg{}, false
}

// KnownMicrosoftOrgs are the organisations this deployment works with, from
// ~/.config/work-manager/connectors.json (never compiled in: the binary ships
// in the app bundle). An org without a clientId uses the shared app. A
// secret is entered once per organisation and kept in the keychain.
var KnownMicrosoftOrgs []MicrosoftOrg

// GoogleDomain is the Workspace domain Gmail sign-in suggests (the picker
// still allows any account); from the same file.
var GoogleDomain string

// LoadConnectorConfig reads ~/.config/work-manager/connectors.json:
//
//	{"googleDomain": "…", "microsoftOrgs": [{"domain": "…", "label": "…", "clientId": "…", "tenant": "…"}]}
//
// A missing file leaves both empty: Add account then lists only the
// organisations whose secrets were already entered.
func LoadConnectorConfig(path string) {
	connectorConfigPath = path
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cfg struct {
		GoogleDomain  string         `json:"googleDomain"`
		MicrosoftOrgs []MicrosoftOrg `json:"microsoftOrgs"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return
	}
	GoogleDomain = strings.TrimSpace(cfg.GoogleDomain)
	KnownMicrosoftOrgs = nil
	for _, o := range cfg.MicrosoftOrgs {
		o.Domain = strings.ToLower(strings.TrimSpace(o.Domain))
		if o.Domain != "" {
			KnownMicrosoftOrgs = append(KnownMicrosoftOrgs, o)
		}
	}
}

// OrgChoice is an organisation as the Add account dialog offers it.
type OrgChoice struct {
	Domain string `json:"domain"`
	Label  string `json:"label"`
	// Ready: its app's details are all here, so signing in asks nothing.
	Ready bool `json:"ready"`
}

// MicrosoftOrgChoices lists the known organisations (and any kept ones)
// with whether each can sign in now.
func MicrosoftOrgChoices(s Secrets) []OrgChoice {
	shared, sharedErr := LoadCredentials(s, "microsoft")
	seen := map[string]bool{}
	var out []OrgChoice
	for _, k := range KnownMicrosoftOrgs {
		seen[k.Domain] = true
		ready := false
		if k.ClientID == "" {
			ready = sharedErr == nil && shared.ClientSecret != ""
		} else if o, ok := MicrosoftOrgFor(s, k.Domain); ok && o.ClientSecret != "" {
			ready = true
		}
		out = append(out, OrgChoice{Domain: k.Domain, Label: k.Label, Ready: ready})
	}
	for _, o := range MicrosoftOrgs(s) {
		if !seen[o.Domain] {
			out = append(out, OrgChoice{Domain: o.Domain, Label: orOr(o.Label, o.Domain), Ready: o.ClientSecret != ""})
		}
	}
	return out
}

func orOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// CredentialsForOrg is the app a sign-in to this organisation uses: the
// shared one for the default tenant, the kept one otherwise.
func CredentialsForOrg(s Secrets, domain string) (Credentials, bool) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	for _, k := range KnownMicrosoftOrgs {
		if k.Domain != domain {
			continue
		}
		if k.ClientID == "" {
			c, err := LoadCredentials(s, "microsoft")
			return c, err == nil && c.ClientSecret != ""
		}
		if o, ok := MicrosoftOrgFor(s, domain); ok && o.ClientSecret != "" {
			o.ClientID, o.Tenant = k.ClientID, k.Tenant
			return o.Credentials, true
		}
		return Credentials{ClientID: k.ClientID, Tenant: k.Tenant}, false
	}
	if o, ok := MicrosoftOrgFor(s, domain); ok && o.ClientSecret != "" {
		return o.Credentials, true
	}
	return Credentials{}, false
}

// KnownOrgApp is a known organisation's app id and tenant (empty for the shared one).
func KnownOrgApp(domain string) (MicrosoftOrg, bool) {
	for _, k := range KnownMicrosoftOrgs {
		if k.Domain == strings.ToLower(strings.TrimSpace(domain)) {
			return k, true
		}
	}
	return MicrosoftOrg{}, false
}
