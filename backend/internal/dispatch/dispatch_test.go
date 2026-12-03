package dispatch

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Get(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	if !ok {
		return "", errNo
	}
	return v, nil
}
func (s *memSecrets) Set(k, v string) error { s.mu.Lock(); s.m[k] = v; s.mu.Unlock(); return nil }
func (s *memSecrets) Delete(k string) error { s.mu.Lock(); delete(s.m, k); s.mu.Unlock(); return nil }

var errNo = &struct{ error }{}

func init() { errNo.error = http.ErrNoCookie }

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func sign(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1"})
	p, _ := json.Marshal(claims)
	in := b64(h) + "." + b64(p)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + b64(sig)
}

// A fake Cognito: JWKS on the issuer, token and revoke on the domain.
func TestSignInRefreshAndRemoval(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer issuer.Close()

	var mu sync.Mutex
	var challenge, nonce string
	disabled, revoked := false, false
	domain := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		defer mu.Unlock()
		claims := func(n string) map[string]any {
			c := map[string]any{"iss": issuer.URL, "aud": "client1", "sub": "u-1", "token_use": "id",
				"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
				"email": "a@ws.example", "email_verified": true, "name": "A",
				"custom:workspace_id": "ws-1", "custom:role": "member"}
			if n != "" {
				c["nonce"] = n
			}
			return c
		}
		switch r.URL.Path {
		case "/oauth2/token":
			if r.Form.Get("client_id") != "client1" || r.Form.Get("client_secret") != "" {
				http.Error(w, `{"error":"invalid_client"}`, 400)
				return
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if r.Form.Get("code") != "good" || b64(sum[:]) != challenge {
					http.Error(w, `{"error":"invalid_grant"}`, 400)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"id_token": sign(t, key, claims(nonce)), "refresh_token": "R1"})
			case "refresh_token":
				if disabled || r.Form.Get("refresh_token") != "R1" {
					http.Error(w, `{"error":"invalid_grant"}`, 400)
					return
				}
				c := claims("")
				c["custom:role"] = "admin"
				_ = json.NewEncoder(w).Encode(map[string]string{"id_token": sign(t, key, c)})
			}
		case "/oauth2/revoke":
			revoked = r.Form.Get("token") == "R1"
		}
	}))
	defer domain.Close()

	sec := &memSecrets{m: map[string]string{}}
	s := &Service{Config: Config{Issuer: issuer.URL, Domain: strings.TrimPrefix(domain.URL, "https://"), ClientID: "client1", RedirectURL: "http://127.0.0.1:7788/auth/callback"},
		Secrets: sec, HTTP: domain.Client()}
	ctx := context.Background()

	if s.Status().SignedIn {
		t.Fatal("signed in before signing in")
	}
	link, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "client1" || q.Get("redirect_uri") != s.Config.RedirectURL {
		t.Fatalf("authorize url: %s", link)
	}
	mu.Lock()
	challenge, nonce = q.Get("code_challenge"), q.Get("nonce")
	mu.Unlock()

	// A forged or replayed state is refused.
	if _, err := s.Finish(ctx, "not-the-state", "good"); err == nil {
		t.Fatal("unknown state accepted")
	}
	id, err := s.Finish(ctx, q.Get("state"), "good")
	if err != nil {
		t.Fatal(err)
	}
	if id.Email != "a@ws.example" || id.WorkspaceID != "ws-1" || id.Role != "member" {
		t.Fatalf("identity: %+v", id)
	}
	if _, err := s.Finish(ctx, q.Get("state"), "good"); err == nil {
		t.Fatal("state used twice")
	}
	if st := s.Status(); !st.SignedIn || st.Identity.Email != "a@ws.example" {
		t.Fatalf("status: %+v", st)
	}

	// Refresh re-reads the identity (the owner changed the role).
	if err := s.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Identity.Role != "admin" {
		t.Fatalf("role not refreshed: %+v", st.Identity)
	}

	// The owner removes the member: the next check signs this app out.
	mu.Lock()
	disabled = true
	mu.Unlock()
	if err := s.Check(ctx); err == nil {
		t.Fatal("removed member still signed in")
	}
	if st := s.Status(); st.SignedIn || !strings.Contains(st.Error, "no longer has access") {
		t.Fatalf("after removal: %+v", st)
	}

	// Sign out revokes the refresh token.
	_ = sec.Set(refreshKey, "R1")
	_ = sec.Set(identityKey, `{"sub":"u-1","email":"a@ws.example"}`)
	s.SignOut(ctx)
	mu.Lock()
	gotRevoked := revoked
	mu.Unlock()
	if !gotRevoked || s.Status().SignedIn {
		t.Fatalf("sign out: revoked=%v status=%+v", gotRevoked, s.Status())
	}
}

func TestOffWithoutConfig(t *testing.T) {
	s := &Service{Secrets: &memSecrets{m: map[string]string{}}}
	if _, err := s.Start(); err == nil {
		t.Fatal("started without config")
	}
	if err := s.Check(context.Background()); err != nil || s.Status().Configured {
		t.Fatal("unconfigured service should do nothing")
	}
}
