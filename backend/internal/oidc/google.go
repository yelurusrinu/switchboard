package oidc

const (
	GoogleIssuer       = "https://accounts.google.com"
	GoogleAuthorizeURL = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenURL     = "https://oauth2.googleapis.com/token"
	GoogleJWKSURL      = "https://www.googleapis.com/oauth2/v3/certs"
)

// GoogleIssuers are both iss values Google documents for its ID tokens.
var GoogleIssuers = []string{GoogleIssuer, "accounts.google.com"}

// IssuersFor returns the iss values a token from this issuer may carry.
func IssuersFor(issuer string) []string {
	if issuer == GoogleIssuer {
		return GoogleIssuers
	}
	return []string{issuer}
}

func NewGoogleVerifier(clientID string) *Verifier {
	return NewVerifierFor(GoogleIssuers, GoogleJWKSURL, clientID)
}
