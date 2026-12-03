package inbox

import (
	"strings"
	"testing"
)

// Connecting twice in a row (a second click, or Add account right after
// Connect) binds the same callback port; the first listener must let go.
func TestOAuthStartTwiceReusesThePort(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "google", Credentials{ClientID: "c", ClientSecret: "s"})
	o := &OAuth{Secrets: sec, RedirectBase: "http://localhost:38123"}
	for i := 0; i < 3; i++ {
		if _, err := o.Start("gmail"); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	o.mu.Lock()
	o.stopLocked()
	o.mu.Unlock()
}

func TestMicrosoftOrgChoicesAndCredentials(t *testing.T) {
	KnownMicrosoftOrgs = []MicrosoftOrg{
		{Domain: "moneyone.in", Label: "MoneyOne"},
		{Domain: "onemoney.in", Label: "OneMoney", Credentials: Credentials{ClientID: "app-2", Tenant: "tenant-2"}},
	}
	defer func() { KnownMicrosoftOrgs = nil }()
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "microsoft", Credentials{ClientID: "shared", ClientSecret: "s"})
	ch := MicrosoftOrgChoices(sec)
	if len(ch) != 2 || ch[0].Domain != "moneyone.in" || !ch[0].Ready || ch[1].Domain != "onemoney.in" || ch[1].Ready {
		t.Fatalf("choices %+v", ch)
	}
	if c, ok := CredentialsForOrg(sec, "moneyone.in"); !ok || c.ClientID != "shared" {
		t.Fatalf("moneyone %+v %v", c, ok)
	}
	if _, ok := CredentialsForOrg(sec, "onemoney.in"); ok {
		t.Fatal("onemoney without its secret is not ready")
	}
	k, _ := KnownOrgApp("onemoney.in")
	_ = SaveMicrosoftOrg(sec, MicrosoftOrg{Domain: "onemoney.in", Label: "OneMoney", Credentials: Credentials{ClientID: k.ClientID, ClientSecret: "x", Tenant: k.Tenant}})
	c, ok := CredentialsForOrg(sec, "OneMoney.in")
	if !ok || c.ClientID != k.ClientID || c.Tenant != k.Tenant || c.ClientSecret != "x" {
		t.Fatalf("onemoney after secret %+v %v", c, ok)
	}
	if ch = MicrosoftOrgChoices(sec); !ch[1].Ready {
		t.Fatal("onemoney ready after secret")
	}
}

func TestGmailConsentSuggestsTheDomain(t *testing.T) {
	GoogleDomain = "equal.in"
	defer func() { GoogleDomain = "" }()
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "google", Credentials{ClientID: "c", ClientSecret: "s"})
	o := &OAuth{Secrets: sec, RedirectBase: "http://localhost:38124"}
	u, err := o.Start("gmail")
	o.mu.Lock()
	o.stopLocked()
	o.mu.Unlock()
	if err != nil || !strings.Contains(u, "hd=equal.in") {
		t.Fatalf("%v %s", err, u)
	}
}
