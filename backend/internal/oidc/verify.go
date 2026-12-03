package oidc

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

/**
 * Verifying an OpenID Connect ID token, without a JWT dependency.
 *
 * The Manager needs exactly one thing from an identity provider: proof that a
 * particular person, at a particular email address, signed in. That is a small
 * enough job to do in the standard library, and doing it here keeps a security
 * boundary as code this project can read rather than as a version constraint.
 *
 * What is checked, and why each one is load-bearing:
 *
 *   signature   the token was minted by the pool and not by the person holding
 *               it. Without this every other claim is a suggestion.
 *   iss         it came from *our* pool. A valid Google token for some other
 *               tenant is still a valid token.
 *   aud         it was issued for *this* client. A token minted for another
 *               app in the same pool must not open this one.
 *   exp / iat   it is current. Skew is tolerated in one direction only.
 *   token_use   Cognito mints access tokens from the same issuer; only an ID
 *               token carries identity claims, and accepting either would let
 *               an access token stand in for a person.
 *   nonce       this token answers *this* sign-in, so one captured earlier
 *               cannot be replayed into a fresh session.
 *
 * Only RS256 is accepted. `alg` is attacker-controlled, so treating it as a
 * choice is how a token signed with "none", or an RSA public key abused as an
 * HMAC secret, gets accepted; the algorithm is fixed here instead of read.
 */

// Claims is the identity this package will vouch for.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Nonce         string
}

// Verifier checks ID tokens against one pool's published keys.
type Verifier struct {
	issuers  []string
	clientID string
	jwksURL  string

	// HTTP client used for key fetches. Set by the caller in tests.
	client *http.Client
	// now is time.Now, overridden in tests. Expiry checks are the one thing a
	// test cannot exercise without controlling the clock.
	now func() time.Time

	mu      sync.RWMutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

// jwksTTL bounds how long a cached key set is trusted.
//
// Keys are cached because fetching one per sign-in would put an outbound
// request on the critical path of every login and make the pool a hard
// dependency of each one. They are re-fetched on an unknown `kid` regardless,
// so a rotation is picked up immediately rather than after this elapses; the
// TTL exists for the opposite case, a key withdrawn rather than added.
const jwksTTL = time.Hour

// clockSkew is how far the future a token's iat may claim to be.
//
// One direction only. Accepting an expired token because a clock disagrees
// defeats expiry, but refusing a freshly minted one because the pool's clock
// runs milliseconds ahead of ours is a login that fails for no reason.
const clockSkew = 2 * time.Minute

// NewVerifier builds a verifier for one Cognito user pool and app client.
func NewVerifier(issuer, clientID string) *Verifier {
	issuer = strings.TrimSuffix(strings.TrimSpace(issuer), "/")
	return NewVerifierFor([]string{issuer}, issuer+"/.well-known/jwks.json", clientID)
}

// NewVerifierFor builds a verifier whose keys are not at the issuer's well-known path, as with Google.
func NewVerifierFor(issuers []string, jwksURL, clientID string) *Verifier {
	return &Verifier{
		issuers:  issuers,
		clientID: clientID,
		jwksURL:  jwksURL,
		client:   &http.Client{Timeout: 10 * time.Second},
		now:      time.Now,
		keys:     map[string]*rsa.PublicKey{},
	}
}

// ErrInvalidToken is returned for every verification failure.
//
// One error for every cause, deliberately. Which check failed is useful to an
// attacker shaping a token and to nobody else; the server logs the detail and
// the caller learns only that the token was refused.
var ErrInvalidToken = errors.New("invalid ID token")

// Verify checks a signed ID token and returns the identity it carries.
//
// `nonce` is the value sent on the authorize request. It must match, which is
// what stops a token captured from an earlier sign-in being replayed into a
// new one.
func (v *Verifier) Verify(ctx context.Context, token, nonce string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: expected three segments, got %d", ErrInvalidToken, len(parts))
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	headerBytes, err := decodeSegment(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: header is not base64url", ErrInvalidToken)
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: header is not JSON", ErrInvalidToken)
	}

	// Fixed, not chosen. See the note at the top of this file.
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("%w: algorithm %q is not accepted", ErrInvalidToken, header.Alg)
	}
	if header.Kid == "" {
		return nil, fmt.Errorf("%w: no key id", ErrInvalidToken)
	}

	key, err := v.keyFor(ctx, header.Kid)
	if err != nil {
		return nil, err
	}

	signature, err := decodeSegment(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: signature is not base64url", ErrInvalidToken)
	}
	signed := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, signed[:], signature); err != nil {
		return nil, fmt.Errorf("%w: signature does not verify", ErrInvalidToken)
	}

	payloadBytes, err := decodeSegment(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: payload is not base64url", ErrInvalidToken)
	}
	var payload struct {
		Iss           string          `json:"iss"`
		Aud           json.RawMessage `json:"aud"`
		Sub           string          `json:"sub"`
		Exp           int64           `json:"exp"`
		Iat           int64           `json:"iat"`
		TokenUse      string          `json:"token_use"`
		Nonce         string          `json:"nonce"`
		Email         string          `json:"email"`
		EmailVerified any             `json:"email_verified"`
		Name          string          `json:"name"`
		GivenName     string          `json:"given_name"`
	}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil, fmt.Errorf("%w: payload is not JSON", ErrInvalidToken)
	}

	if !slices.Contains(v.issuers, payload.Iss) {
		return nil, fmt.Errorf("%w: issued by %q, not %q", ErrInvalidToken, payload.Iss, v.issuers)
	}
	if !audienceContains(payload.Aud, v.clientID) {
		return nil, fmt.Errorf("%w: not issued for this client", ErrInvalidToken)
	}
	// Cognito issues access tokens from the same issuer with the same signing
	// keys. Only an ID token is a statement about a person.
	if payload.TokenUse != "" && payload.TokenUse != "id" {
		return nil, fmt.Errorf("%w: token_use is %q, not \"id\"", ErrInvalidToken, payload.TokenUse)
	}

	now := v.now()
	if payload.Exp == 0 {
		return nil, fmt.Errorf("%w: no expiry", ErrInvalidToken)
	}
	if now.After(time.Unix(payload.Exp, 0)) {
		return nil, fmt.Errorf("%w: expired", ErrInvalidToken)
	}
	if payload.Iat != 0 && time.Unix(payload.Iat, 0).After(now.Add(clockSkew)) {
		return nil, fmt.Errorf("%w: issued in the future", ErrInvalidToken)
	}

	// Compared even when the token carries none, so a provider that drops the
	// claim cannot silently turn replay protection off.
	if payload.Nonce != nonce {
		return nil, fmt.Errorf("%w: nonce does not match this sign-in", ErrInvalidToken)
	}

	if payload.Sub == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}

	name := payload.Name
	if name == "" {
		name = payload.GivenName
	}
	return &Claims{
		Subject:       payload.Sub,
		Email:         strings.TrimSpace(payload.Email),
		EmailVerified: truthy(payload.EmailVerified),
		Name:          name,
		Nonce:         payload.Nonce,
	}, nil
}

/**
 * email_verified arrives as a bool or as the string "true".
 *
 * Cognito reports it as a string when the attribute is mapped from a federated
 * provider and as a bool otherwise. Decoding into a `bool` would fail on the
 * string form, and decoding into a string would fail on the bool; either way
 * the failure is silent and lands on the safe-looking side, which is how a
 * verified-email check quietly becomes a check of nothing.
 */
func truthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(typed, "true")
	default:
		return false
	}
}

// audienceContains reports whether aud names this client.
//
// `aud` is a string or an array of strings per the JWT spec, and both forms
// occur in practice.
func audienceContains(raw json.RawMessage, clientID string) bool {
	if len(raw) == 0 || clientID == "" {
		return false
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single == clientID
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		for _, entry := range many {
			if entry == clientID {
				return true
			}
		}
	}
	return false
}

// keyFor returns the pool's public key with this id, fetching if needed.
func (v *Verifier) keyFor(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	key, ok := v.keys[kid]
	fresh := v.now().Sub(v.fetched) < jwksTTL
	v.mu.RUnlock()
	if ok && fresh {
		return key, nil
	}

	// An unknown key id means either a rotation we have not seen or a forged
	// header. Refetching handles the first; the second fails below, having cost
	// one request.
	if err := v.refresh(ctx); err != nil {
		return nil, err
	}

	v.mu.RLock()
	key, ok = v.keys[kid]
	v.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: signed by an unknown key", ErrInvalidToken)
	}
	return key, nil
}

// refresh fetches the pool's published key set.
func (v *Verifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetching signing keys: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetching signing keys: %s", resp.Status)
	}

	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return fmt.Errorf("reading signing keys: %w", err)
	}

	keys := map[string]*rsa.PublicKey{}
	for _, entry := range set.Keys {
		if entry.Kty != "RSA" || entry.Kid == "" {
			continue
		}
		// A key published for another algorithm is not usable here, and taking
		// it would mean verifying RS256 with material chosen for something else.
		if entry.Alg != "" && entry.Alg != "RS256" {
			continue
		}
		modulus, err := decodeSegment(entry.N)
		if err != nil {
			continue
		}
		exponent, err := decodeSegment(entry.E)
		if err != nil {
			continue
		}
		keys[entry.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(modulus),
			E: int(bigEndianUint(exponent)),
		}
	}
	if len(keys) == 0 {
		return errors.New("the identity provider published no usable signing keys")
	}

	v.mu.Lock()
	v.keys = keys
	v.fetched = v.now()
	v.mu.Unlock()
	return nil
}

// bigEndianUint reads a JWK exponent, which is a big-endian integer of any
// length rather than a fixed-width one.
func bigEndianUint(b []byte) uint64 {
	if len(b) > 8 {
		b = b[len(b)-8:]
	}
	padded := make([]byte, 8)
	copy(padded[8-len(b):], b)
	return binary.BigEndian.Uint64(padded)
}

// decodeSegment reads unpadded base64url, which is what JWT and JWK use.
func decodeSegment(segment string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(segment, "="))
}
