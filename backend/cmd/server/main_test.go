package main

import (
	"net"
	"strings"
	"testing"
)

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func TestLoopbackBindingAllowsOnlyLocalOrigins(t *testing.T) {
	got := allowedOrigins("127.0.0.1:7777", "")

	for _, want := range []string{
		"http://127.0.0.1:7777",
		"http://localhost:7777",
		"http://127.0.0.1:5173",
	} {
		if !contains(got, want) {
			t.Errorf("origins %v are missing %q", got, want)
		}
	}

	// The default binding is loopback, and nothing else can reach it, so nothing
	// else belongs in the list.
	for _, origin := range got {
		if strings.Contains(origin, "192.168.") || strings.Contains(origin, "10.") {
			t.Errorf("a loopback binding must not allow the LAN origin %q", origin)
		}
	}
}

func TestWildcardBindingAllowsTheAddressesItAnswersOn(t *testing.T) {
	// This is the regression that made the Manager unusable from a phone. The
	// wildcard host was rewritten to loopback, so a page loaded from
	// http://192.168.1.20:7777 was served but every write was refused: a
	// same-origin GET sends no Origin header and looked fine, while a
	// same-origin POST does send one, so signing in failed with a 403 about
	// origins on a page that had loaded perfectly.
	locals := localAddresses()
	if len(locals) == 0 {
		t.Skip("no non-loopback interface on this machine")
	}

	got := allowedOrigins("0.0.0.0:7777", "")

	for _, ip := range locals {
		want := "http://" + net.JoinHostPort(ip, "7777")
		if !contains(got, want) {
			t.Errorf("a wildcard binding answers on %q but the origin list %v omits it", want, got)
		}
	}

	// Asking for a wildcard does not stop the tool being used locally.
	if !contains(got, "http://127.0.0.1:7777") {
		t.Error("a wildcard binding must still allow loopback")
	}
}

func TestExtraOriginsAreAdded(t *testing.T) {
	got := allowedOrigins("127.0.0.1:7777", "https://manager.example.com, http://other.local:8080 ")

	// Whitespace around a comma-separated flag value is the user's, not a typo
	// worth failing over.
	for _, want := range []string{"https://manager.example.com", "http://other.local:8080"} {
		if !contains(got, want) {
			t.Errorf("origins %v are missing the configured %q", got, want)
		}
	}
	for _, origin := range got {
		if origin == "" {
			t.Error("an empty origin must never enter the allowlist")
		}
	}
}

func TestMalformedAddressFallsBackToLoopback(t *testing.T) {
	// A bad -addr should not produce an allowlist with a nonsense entry in it.
	got := allowedOrigins("not-an-address", "")
	if !contains(got, "http://127.0.0.1:7777") {
		t.Errorf("origins %v should fall back to the default loopback address", got)
	}
}

func TestLocalAddressesExcludeLoopback(t *testing.T) {
	// Loopback is added unconditionally elsewhere; duplicating it here would be
	// harmless but means the two sources disagree about what this function is
	// for.
	for _, ip := range localAddresses() {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			t.Errorf("%q is not a valid IP", ip)
			continue
		}
		if parsed.IsLoopback() {
			t.Errorf("%q is loopback and must not be reported as a local interface", ip)
		}
		if parsed.IsLinkLocalUnicast() {
			t.Errorf("%q is link-local and is not reachable as a Manager address", ip)
		}
	}
}
