package oidc

import (
	"fmt"
	"strings"
)

/**
 * Who is allowed in.
 *
 * Cognito's Google provider will authenticate anyone with a Google account,
 * because that is what Google is. Signing in successfully therefore says
 * "this is really that person", not "that person works here". The second
 * question is this file's, and it is the only thing standing between a
 * correctly-signed token and an internal tool.
 *
 * Two conditions, both required:
 *
 *   the address is in an allowed domain
 *   the provider says it verified that address
 *
 * The second matters more than it looks. An unverified `email` claim is a
 * string the account holder chose, so without that check anyone could set
 * their Google profile email to someone@equal.in and be let in by a token
 * that is, in every cryptographic sense, valid.
 */

// EmailAllowed reports whether a verified address belongs to an allowed domain.
//
// Returns the reason on refusal, for the log. The caller tells the user only
// that they are not authorised: which of these failed is information about the
// allowlist, and the person being refused is the one who should not have it.
func EmailAllowed(email string, verified bool, domains []string) (bool, string) {
	address, reason := VerifiedAddress(email, verified)
	if address == "" {
		return false, reason
	}
	if len(domains) == 0 {
		// An empty allowlist means "nobody", never "everybody". A missing
		// setting must not be the thing that opens the door; main.go refuses
		// to start remotely without one, and this is the second line.
		return false, "no email domains are allowed by this Manager"
	}
	if DomainAllowed(address, domains) {
		return true, ""
	}
	return false, fmt.Sprintf("%q is not an allowed domain", address[strings.IndexByte(address, '@')+1:])
}

// VerifiedAddress returns the lowercased address when the provider verified it
// and it is a single well-formed address; otherwise "" and the reason.
func VerifiedAddress(email string, verified bool) (string, string) {
	address := strings.ToLower(strings.TrimSpace(email))
	if address == "" {
		return "", "the identity provider returned no email address"
	}
	if !verified {
		return "", "the identity provider did not verify that address"
	}

	// Exactly one "@", and something on both sides. "a@b@equal.in" splits to a
	// domain of "b@equal.in" on a naive LastIndex, and an allowlist that
	// compares suffixes would then read the tail and admit it.
	at := strings.IndexByte(address, '@')
	if at <= 0 || at != strings.LastIndexByte(address, '@') || at == len(address)-1 {
		return "", "that is not a single well-formed email address"
	}
	return address, ""
}

// DomainAllowed reports whether an address from VerifiedAddress is in one of the domains.
func DomainAllowed(address string, domains []string) bool {
	domain := address[strings.IndexByte(address, '@')+1:]
	for _, allowed := range domains {
		candidate := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(allowed, "@")))
		if candidate == "" {
			continue
		}
		// Whole-label comparison, not a suffix test. `strings.HasSuffix` on
		// "equal.in" also accepts "notequal.in" and "equal.in.attacker.com",
		// which is the classic way an allowlist like this leaks.
		if domain == candidate {
			return true
		}
	}
	return false
}
