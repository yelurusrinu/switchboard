package oidc

import (
	"context"
	"testing"
)

func TestGoogleVerifierAcceptsBothIssuerForms(t *testing.T) {
	h := newHarness(t)
	h.verifier = NewVerifierFor(GoogleIssuers, h.server.URL, testClientID)
	for _, iss := range []string{"https://accounts.google.com", "accounts.google.com"} {
		token := h.token(t, func(p map[string]any) { p["iss"] = iss; delete(p, "token_use") })
		if _, err := h.verifier.Verify(context.Background(), token, "the-nonce"); err != nil {
			t.Fatalf("iss %q refused: %v", iss, err)
		}
	}
	for _, iss := range []string{"https://accounts.google.com.evil", "http://accounts.google.com", testIssuer} {
		token := h.token(t, func(p map[string]any) { p["iss"] = iss })
		if _, err := h.verifier.Verify(context.Background(), token, "the-nonce"); err == nil {
			t.Fatalf("iss %q accepted", iss)
		}
	}
	token := h.token(t, func(p map[string]any) { p["iss"] = GoogleIssuer; p["aud"] = "another-client" })
	if _, err := h.verifier.Verify(context.Background(), token, "the-nonce"); err == nil {
		t.Fatal("a token for another client was accepted")
	}
}

func TestGoogleVerifierConfig(t *testing.T) {
	v := NewGoogleVerifier("cid")
	if v.jwksURL != GoogleJWKSURL || len(v.issuers) != 2 || v.clientID != "cid" {
		t.Fatalf("verifier = %+v", v)
	}
	if got := IssuersFor(GoogleIssuer); len(got) != 2 {
		t.Fatalf("IssuersFor(google) = %v", got)
	}
	if got := IssuersFor("https://other"); len(got) != 1 || got[0] != "https://other" {
		t.Fatalf("IssuersFor(other) = %v", got)
	}
}

func TestVerifiedAddressAndDomainAllowed(t *testing.T) {
	if a, _ := VerifiedAddress(" Person@Gmail.com ", true); a != "person@gmail.com" {
		t.Fatalf("address = %q", a)
	}
	for _, bad := range []struct {
		email    string
		verified bool
	}{{"person@gmail.com", false}, {"", true}, {"a@b@c.com", true}, {"@c.com", true}, {"a@", true}} {
		if a, reason := VerifiedAddress(bad.email, bad.verified); a != "" || reason == "" {
			t.Fatalf("%q verified=%v accepted", bad.email, bad.verified)
		}
	}
	if !DomainAllowed("a@equal.in", []string{"@Equal.in"}) || DomainAllowed("a@notequal.in", []string{"equal.in"}) {
		t.Fatal("domain match is wrong")
	}
}
