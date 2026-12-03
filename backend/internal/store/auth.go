package store

import (
	"errors"
	"net/mail"
	"strings"
)

/**
 * What is left of local credentials: nothing.
 *
 * This file used to hold email-and-password sign-in — registration, bcrypt
 * hashes, lockout counters, a "sign-ups open" preference. All of it is gone.
 * Identity now comes from the company's Cognito pool via Google, and who may
 * enter is decided by the email domain on a verified token rather than by
 * whoever reaches the port first. See internal/api/sso.go and store/sso.go.
 *
 * Two helpers survive because the SSO path genuinely needs them: addresses
 * still have to be normalised before they are compared or stored, or two
 * spellings of one mailbox become two accounts.
 */

// ErrInvalidEmail is returned for an address that is not one.
var ErrInvalidEmail = errors.New("that does not look like an email address")

// NormalizeEmail lower-cases and trims an address so that two spellings of the
// same mailbox cannot become two accounts.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidateEmail checks that an address parses.
//
// Deliberately shallow. Deciding whether an address is deliverable is not
// something a regex can do, and the identity provider has already proved this
// one receives mail: it verified it. What is being caught here is a value that
// is not an address at all.
func ValidateEmail(email string) error {
	address := NormalizeEmail(email)
	if address == "" {
		return ErrInvalidEmail
	}
	if _, err := mail.ParseAddress(address); err != nil {
		return ErrInvalidEmail
	}
	return nil
}
