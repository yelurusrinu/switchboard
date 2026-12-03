package inbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupFileRoundTrip(t *testing.T) {
	old, oldDomain, oldPath := KnownMicrosoftOrgs, GoogleDomain, connectorConfigPath
	t.Cleanup(func() { KnownMicrosoftOrgs, GoogleDomain, connectorConfigPath = old, oldDomain, oldPath })

	// A Mac that is set up.
	KnownMicrosoftOrgs = []MicrosoftOrg{{Domain: "b.example", Label: "B", Credentials: Credentials{ClientID: "b-id", Tenant: "b-t"}}}
	GoogleDomain = "a.example"
	from := NewMemorySecrets()
	_ = SaveCredentials(from, "google", Credentials{ClientID: "g-id", ClientSecret: "g-s"})
	_ = SaveCredentials(from, "slack", Credentials{ClientID: "s-id", ClientSecret: "s-s"})
	_ = SaveMicrosoftOrg(from, MicrosoftOrg{Domain: "b.example", Credentials: Credentials{ClientID: "b-id", ClientSecret: "b-s", Tenant: "b-t"}})
	b, err := ExportSetup(from)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b)

	// A new install: nothing, no equal-focus.
	KnownMicrosoftOrgs, GoogleDomain = nil, ""
	connectorConfigPath = filepath.Join(t.TempDir(), "connectors.json")
	to := NewMemorySecrets()
	if st := AppStatus(to); st["google"] || st["slack"] || st["microsoft"] {
		t.Fatalf("fresh install has apps: %v", st)
	}
	var got SetupBundle
	_ = json.Unmarshal(raw, &got)
	done, err := ImportSetup(to, got)
	if err != nil {
		t.Fatal(err)
	}
	if st := AppStatus(to); !st["google"] || !st["slack"] || st["microsoft"] {
		t.Fatalf("after import: %v (%v)", st, done)
	}
	if c, ok := CredentialsForOrg(to, "b.example"); !ok || c.ClientSecret != "b-s" || c.Tenant != "b-t" {
		t.Fatalf("org app not usable: %+v %v", c, ok)
	}
	if GoogleDomain != "a.example" {
		t.Fatalf("domain %q", GoogleDomain)
	}
	// The config on disk has no secrets.
	disk, _ := os.ReadFile(connectorConfigPath)
	if len(disk) == 0 || json.Valid(disk) == false {
		t.Fatalf("config not written: %s", disk)
	}
	for _, secret := range []string{"g-s", "s-s", "b-s"} {
		if contains(string(disk), secret) {
			t.Fatalf("secret %s written to the config file", secret)
		}
	}
	if _, err := ImportSetup(to, SetupBundle{Format: "x"}); err == nil {
		t.Fatal("accepted a non-setup file")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
