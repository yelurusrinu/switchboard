package oidc

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

/**
 * ID token verification, exercised against a real signature.
 *
 * These tests mint tokens with a throwaway RSA key and serve the matching JWKS
 * from a local server, so the signature path is genuinely executed rather than
 * stubbed. A test that faked the crypto would pass just as happily against a
 * verifier that skipped it, which is the failure mode worth designing out
 * here: this function is the only thing standing between "anyone" and "signed
 * in".
 *
 * Most cases below are forgeries. That is the point.
 */

type harness struct {
	key      *rsa.PrivateKey
	verifier *Verifier
	server   *httptest.Server
	requests int
}

const (
	testIssuer   = "https://cognito-idp.ap-south-1.amazonaws.com/ap-south-1_test"
	testClientID = "test-client-id"
	testKid      = "key-1"
)

func newHarness(t *testing.T) *harness {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating key: %v", err)
	}
	h := &harness{key: key}

	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.requests++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kid": testKid,
				"kty": "RSA",
				"alg": "RS256",
				"use": "sig",
				"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(bigEndianBytes(uint64(key.E))),
			}},
		})
	}))
	t.Cleanup(h.server.Close)

	h.verifier = NewVerifier(testIssuer, testClientID)
	h.verifier.jwksURL = h.server.URL
	return h
}

func bigEndianBytes(v uint64) []byte {
	full := make([]byte, 8)
	binary.BigEndian.PutUint64(full, v)
	for i, b := range full {
		if b != 0 {
			return full[i:]
		}
	}
	return []byte{0}
}

// claimSet is the payload of a valid token, which each test then spoils in one
// specific way. Starting from a good token and breaking one thing is what makes
// a failure attributable to that thing.
func claimSet() map[string]any {
	now := time.Now()
	return map[string]any{
		"iss":            testIssuer,
		"aud":            testClientID,
		"sub":            "google_1234",
		"token_use":      "id",
		"exp":            now.Add(time.Hour).Unix(),
		"iat":            now.Unix(),
		"nonce":          "the-nonce",
		"email":          "person@equal.in",
		"email_verified": true,
		"name":           "A Person",
	}
}

func (h *harness) sign(t *testing.T, header, payload map[string]any) string {
	t.Helper()
	encode := func(v map[string]any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshalling: %v", err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signing := encode(header) + "." + encode(payload)
	digest := sha256.Sum256([]byte(signing))
	signature, err := rsa.SignPKCS1v15(rand.Reader, h.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("signing: %v", err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (h *harness) token(t *testing.T, mutate func(map[string]any)) string {
	t.Helper()
	payload := claimSet()
	if mutate != nil {
		mutate(payload)
	}
	return h.sign(t, map[string]any{"alg": "RS256", "kid": testKid, "typ": "JWT"}, payload)
}

func TestVerifyAcceptsAGenuineToken(t *testing.T) {
	h := newHarness(t)

	claims, err := h.verifier.Verify(context.Background(), h.token(t, nil), "the-nonce")
	if err != nil {
		t.Fatalf("a correctly signed token was refused: %v", err)
	}
	if claims.Email != "person@equal.in" {
		t.Fatalf("email = %q", claims.Email)
	}
	if !claims.EmailVerified {
		t.Fatal("email_verified should be true")
	}
	if claims.Subject != "google_1234" {
		t.Fatalf("subject = %q", claims.Subject)
	}
	if claims.Name != "A Person" {
		t.Fatalf("name = %q", claims.Name)
	}
}

/**
 * Cognito reports email_verified as a string when the attribute is mapped from
 * a federated provider.
 *
 * Decoding straight into a bool fails on "true" and leaves the field false,
 * which turns the verified-email check into a check of nothing — and does it
 * silently, on the side that looks safe.
 */
func TestVerifyAcceptsStringEmailVerified(t *testing.T) {
	h := newHarness(t)

	claims, err := h.verifier.Verify(context.Background(),
		h.token(t, func(p map[string]any) { p["email_verified"] = "true" }), "the-nonce")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !claims.EmailVerified {
		t.Fatal(`email_verified "true" as a string should count as verified`)
	}
}

func TestVerifyRejects(t *testing.T) {
	cases := []struct {
		name   string
		nonce  string
		mutate func(map[string]any)
		// header replaces the whole header when set.
		header map[string]any
		// resign signs with a different key: a forgery, not a mutation.
		foreign bool
		// raw replaces the token string entirely.
		raw string
	}{
		{
			// The one that matters most: a token whose claims are perfect and
			// whose signature is not ours.
			name:    "signed by someone else's key",
			nonce:   "the-nonce",
			foreign: true,
		},
		{
			// alg is attacker-controlled. Treating it as a choice is how a
			// token signed with "none" gets accepted.
			name:   "algorithm none",
			nonce:  "the-nonce",
			header: map[string]any{"alg": "none", "kid": testKid},
		},
		{
			name:   "algorithm downgraded to HMAC",
			nonce:  "the-nonce",
			header: map[string]any{"alg": "HS256", "kid": testKid},
		},
		{
			name:   "no key id",
			nonce:  "the-nonce",
			header: map[string]any{"alg": "RS256"},
		},
		{
			name:   "unknown key id",
			nonce:  "the-nonce",
			header: map[string]any{"alg": "RS256", "kid": "some-other-key"},
		},
		{
			// A valid Google token for a different Cognito tenant.
			name:   "issued by another pool",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { p["iss"] = "https://cognito-idp.ap-south-1.amazonaws.com/other" },
		},
		{
			// A valid token minted for a different app in the same pool.
			name:   "issued for another client",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { p["aud"] = "some-other-client" },
		},
		{
			name:   "expired",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { p["exp"] = time.Now().Add(-time.Minute).Unix() },
		},
		{
			name:   "no expiry at all",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { delete(p, "exp") },
		},
		{
			name:   "issued well into the future",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { p["iat"] = time.Now().Add(time.Hour).Unix() },
		},
		{
			// Cognito mints access tokens from the same issuer with the same
			// keys. Only an ID token is a statement about a person.
			name:   "an access token, not an ID token",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { p["token_use"] = "access" },
		},
		{
			// Replay: a token captured from an earlier sign-in.
			name:   "nonce from a different sign-in",
			nonce:  "a-different-nonce",
			mutate: nil,
		},
		{
			name:   "no nonce when one was demanded",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { delete(p, "nonce") },
		},
		{
			name:   "no subject",
			nonce:  "the-nonce",
			mutate: func(p map[string]any) { delete(p, "sub") },
		},
		{name: "not a JWT", nonce: "the-nonce", raw: "not-a-token"},
		{name: "two segments", nonce: "the-nonce", raw: "aaa.bbb"},
		{name: "empty", nonce: "the-nonce", raw: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)

			token := tc.raw
			if tc.raw == "" && tc.name != "empty" {
				payload := claimSet()
				if tc.mutate != nil {
					tc.mutate(payload)
				}
				header := tc.header
				if header == nil {
					header = map[string]any{"alg": "RS256", "kid": testKid, "typ": "JWT"}
				}
				if tc.foreign {
					other, err := rsa.GenerateKey(rand.Reader, 2048)
					if err != nil {
						t.Fatalf("generating: %v", err)
					}
					signer := &harness{key: other}
					token = signer.sign(t, header, payload)
				} else {
					token = h.sign(t, header, payload)
				}
			}

			_, err := h.verifier.Verify(context.Background(), token, tc.nonce)
			if err == nil {
				t.Fatal("this token should have been refused, and was accepted")
			}
			// Every refusal is the same error to the caller. Which check
			// failed is useful to an attacker shaping a token and to nobody
			// else.
			if !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("refusal should be ErrInvalidToken, got %v", err)
			}
		})
	}
}

/**
 * Keys are cached, so a busy Manager does not fetch on every sign-in and the
 * pool is not a hard dependency of each one.
 */
func TestVerifyCachesSigningKeys(t *testing.T) {
	h := newHarness(t)

	for range 3 {
		if _, err := h.verifier.Verify(context.Background(), h.token(t, nil), "the-nonce"); err != nil {
			t.Fatalf("refused: %v", err)
		}
	}
	if h.requests != 1 {
		t.Fatalf("fetched the key set %d times, expected 1", h.requests)
	}
}

/**
 * An unknown key id refetches once, so a rotated key works immediately rather
 * than after the cache expires.
 */
func TestVerifyRefetchesOnUnknownKey(t *testing.T) {
	h := newHarness(t)

	if _, err := h.verifier.Verify(context.Background(), h.token(t, nil), "the-nonce"); err != nil {
		t.Fatalf("refused: %v", err)
	}
	before := h.requests

	unknown := h.sign(t, map[string]any{"alg": "RS256", "kid": "rotated"}, claimSet())
	if _, err := h.verifier.Verify(context.Background(), unknown, "the-nonce"); err == nil {
		t.Fatal("a token with an unknown key should be refused")
	}
	if h.requests <= before {
		t.Fatal("an unknown key id should trigger one refetch, in case the pool rotated")
	}
}

/**
 * A pool that publishes nothing usable is an error, not an empty allowlist of
 * keys that then refuses everything with a misleading reason.
 */
func TestRefreshRejectsAnEmptyKeySet(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"keys":[]}`))
	}))
	defer server.Close()

	v := NewVerifier(testIssuer, testClientID)
	v.jwksURL = server.URL
	err := v.refresh(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no usable signing keys") {
		t.Fatalf("expected a no-usable-keys error, got %v", err)
	}
}
