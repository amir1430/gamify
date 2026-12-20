package oidc

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir1430/gamify/auth"
)

var (
	now    = time.Unix(1_700_000_000, 0)
	enc    = base64.RawURLEncoding
	rsaKey = must(rsa.GenerateKey(rand.Reader, 2048))
	ecKey  = must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	ecPub  = must(ecKey.PublicKey.Bytes()) // 0x04 || x || y
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func b64json(v any) string { return enc.EncodeToString(must(json.Marshal(v))) }

func sign(alg, kid string, claims map[string]any) string {
	in := b64json(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"}) + "." + b64json(claims)
	h := sha256.Sum256([]byte(in))
	var sig []byte
	switch alg {
	case "RS256":
		sig = must(rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, h[:]))
	case "ES256":
		r, s := must2(ecdsa.Sign(rand.Reader, ecKey, h[:]))
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	}
	return in + "." + enc.EncodeToString(sig)
}

func must2[A, B any](a A, b B, err error) (A, B) {
	if err != nil {
		panic(err)
	}
	return a, b
}

// idp serves discovery and a JWKS with the RSA key as "r1" and the EC key as "e1".
func idp(t *testing.T) (*httptest.Server, *atomic.Int32) {
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]string{"issuer": srv.URL, "jwks_uri": srv.URL + "/keys"})
		case "/keys":
			hits.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{
				{"kty": "RSA", "kid": "r1", "use": "sig", "n": enc.EncodeToString(rsaKey.N.Bytes()), "e": "AQAB"},
				{"kty": "EC", "kid": "e1", "crv": "P-256", "x": enc.EncodeToString(ecPub[1:33]), "y": enc.EncodeToString(ecPub[33:])},
				{"kty": "oct", "kid": "h1", "k": "c2VjcmV0"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func cred(token string) json.RawMessage {
	return must(json.Marshal(map[string]string{"id_token": token}))
}

func TestVerify(t *testing.T) {
	srv, hits := idp(t)
	p := must(New(Config{Name: "sso", Issuers: []string{srv.URL}, Audience: []string{"app"}, Client: srv.Client()}))
	good := func() map[string]any {
		return map[string]any{"iss": srv.URL, "aud": "app", "sub": "u-1", "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
			"email": "a@b.c", "email_verified": true, "name": "Ann", "preferred_username": "ann", "locale": "en"}
	}
	for _, alg := range []string{"RS256", "ES256"} {
		kid := map[string]string{"RS256": "r1", "ES256": "e1"}[alg]
		id, err := p.Verify(context.Background(), cred(sign(alg, kid, good())), now)
		if err != nil {
			t.Fatalf("%s: %v", alg, err)
		}
		want := auth.Identity{Provider: "sso", Subject: "u-1", Username: "ann", DisplayName: "Ann", Lang: "en",
			Meta: map[string]string{"email": "a@b.c", "email_verified": "true"}}
		if id.Subject != want.Subject || id.Provider != want.Provider || id.DisplayName != want.DisplayName ||
			id.Username != want.Username || id.Lang != want.Lang || id.Meta["email_verified"] != "true" || id.Meta["email"] != "a@b.c" {
			t.Fatalf("%s: got %+v", alg, id)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("key set fetched %d times, want once", hits.Load())
	}

	bad := map[string]func(map[string]any) string{
		"wrong issuer": func(c map[string]any) string { c["iss"] = "https://evil"; return sign("RS256", "r1", c) },
		"other app":    func(c map[string]any) string { c["aud"] = "other"; return sign("RS256", "r1", c) },
		"azp other app": func(c map[string]any) string {
			c["aud"] = []string{"app", "x"}
			c["azp"] = "x"
			return sign("RS256", "r1", c)
		},
		"no sub":           func(c map[string]any) string { delete(c, "sub"); return sign("RS256", "r1", c) },
		"expired":          func(c map[string]any) string { c["exp"] = now.Add(-2 * Leeway).Unix(); return sign("RS256", "r1", c) },
		"no exp":           func(c map[string]any) string { delete(c, "exp"); return sign("RS256", "r1", c) },
		"no iat":           func(c map[string]any) string { delete(c, "iat"); return sign("RS256", "r1", c) },
		"future iat":       func(c map[string]any) string { c["iat"] = now.Add(time.Hour).Unix(); return sign("RS256", "r1", c) },
		"nbf ahead":        func(c map[string]any) string { c["nbf"] = now.Add(time.Hour).Unix(); return sign("RS256", "r1", c) },
		"alg/key mismatch": func(c map[string]any) string { return sign("ES256", "r1", c) },
		"hs256 key":        func(c map[string]any) string { return sign("RS256", "h1", c) },
		"unknown kid":      func(c map[string]any) string { return sign("RS256", "nope", c) },
		"tampered": func(c map[string]any) string {
			s := strings.Split(sign("RS256", "r1", c), ".")
			c["sub"] = "admin"
			return s[0] + "." + b64json(c) + "." + s[2]
		},
		"alg none": func(c map[string]any) string {
			return b64json(map[string]string{"alg": "none", "kid": "r1"}) + "." + b64json(c) + "."
		},
	}
	for name, f := range bad {
		if _, err := p.Verify(context.Background(), cred(f(good())), now); !errors.Is(err, auth.ErrInvalidCredential) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("an unknown kid right after a fetch refetched (%d fetches)", hits.Load())
	}
	// A minute later an unknown kid refetches once (the provider rotated its keys).
	p.Verify(context.Background(), cred(sign("RS256", "nope", good())), now.Add(2*time.Minute))
	if hits.Load() != 2 {
		t.Fatalf("%d fetches, want 2", hits.Load())
	}

	// MaxAge, aud as a list with azp ours, Apple's string email_verified.
	q := must(New(Config{Name: "sso", Issuers: []string{srv.URL}, Audience: []string{"app"}, Client: srv.Client(), MaxAge: time.Hour}))
	c := good()
	c["aud"], c["azp"], c["email_verified"] = []string{"x", "app"}, "app", "false"
	if id, err := q.Verify(context.Background(), cred(sign("RS256", "r1", c)), now); err != nil || id.Meta["email_verified"] != "false" {
		t.Fatalf("got %+v, %v", id, err)
	}
	if _, err := q.Verify(context.Background(), cred(sign("RS256", "r1", good())), now.Add(30*time.Minute+time.Hour)); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("token older than MaxAge: %v", err)
	}
}

func TestIDPDown(t *testing.T) {
	srv, _ := idp(t)
	p := must(New(Config{Name: "sso", Issuers: []string{srv.URL}, Audience: []string{"app"}, Client: srv.Client()}))
	claims := map[string]any{"iss": srv.URL, "aud": "app", "sub": "u", "exp": now.Add(3 * time.Hour).Unix(), "iat": now.Unix()}
	if _, err := p.Verify(context.Background(), cred(sign("RS256", "r1", claims)), now); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	// Stale keys are kept while the provider can't be reached.
	if _, err := p.Verify(context.Background(), cred(sign("RS256", "r1", claims)), now.Add(2*time.Hour)); err != nil {
		t.Fatalf("stale keys not used: %v", err)
	}
	// With no keys at all it's our failure (500), not the player's credential.
	q := must(New(Config{Name: "sso", Issuers: []string{srv.URL}, Audience: []string{"app"}, Client: srv.Client()}))
	if _, err := q.Verify(context.Background(), cred(sign("RS256", "r1", claims)), now); err == nil || errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("err = %v", err)
	}
}

func TestPresets(t *testing.T) {
	g := must(Google("web", "android"))
	a := must(Apple("com.example.game"))
	m := must(Microsoft("9188040d-6c67-4c5b-b112-36a304b66dad", "client"))
	if g.Name() != "google" || a.Name() != "apple" || m.Name() != "microsoft" {
		t.Fatal("preset names")
	}
	for _, tenant := range []string{"", "common", "organizations", "consumers", "a/b"} {
		if _, err := Microsoft(tenant, "client"); err == nil {
			t.Errorf("tenant %q accepted", tenant)
		}
	}
	if _, err := Google(); err == nil {
		t.Error("no client ID accepted")
	}
}
