// Package oidc is the auth provider for any OpenID Connect identity provider: Google, Apple,
// Microsoft, and SSO through Okta, Auth0, Keycloak, Entra ID, Cognito, Firebase Auth and the like
// (they also bridge SAML and LDAP directories to OIDC). The client signs in with the provider's
// SDK or redirect flow, gets an ID token, and posts it to /auth/{name} as {"id_token": …}.
//
// Verify checks the token's signature against the provider's published keys (JWKS, RS256 or
// ES256), its issuer, that its aud is one of the brand's client IDs, and exp/nbf/iat. One Provider
// per identity provider, each with its own Name: a user can link several.
//
// The subject is the token's sub. The email, when there is one, is in Identity.Meta["email"] with
// Meta["email_verified"] "true" or "false": never match accounts on an unverified email.
package oidc

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amir1430/gamify/auth"
	"github.com/amir1430/gamify/auth/internal/jwt"
)

// Leeway absorbs clock skew between the identity provider and us.
const Leeway = 60 * time.Second

type Config struct {
	Name     string   // the route (POST /auth/{Name}) and Identity.Provider, e.g. "google", "okta"
	Issuers  []string // accepted iss values; the first is also where discovery looks
	Audience []string // the brand's client IDs; a token's aud must contain one
	// JWKSURL is where the signing keys are. Empty: read from Issuers[0] +
	// "/.well-known/openid-configuration" on first use.
	JWKSURL string
	// MaxAge refuses a token issued (iat) longer ago than this, whatever its exp. 0: exp only.
	MaxAge time.Duration
	// RefreshEvery is how long keys are kept before they are fetched again (default 1h). A token
	// signed with an unknown key also refetches, at most once a minute.
	RefreshEvery time.Duration
	Client       *http.Client // default: 10s timeout
}

type Provider struct {
	cfg Config

	mu      sync.Mutex
	keys    map[string]crypto.PublicKey // by kid
	fetched time.Time
}

var _ auth.Provider = (*Provider)(nil)

func New(cfg Config) (*Provider, error) {
	switch {
	case cfg.Name == "":
		return nil, errors.New("oidc: a name is required")
	case len(cfg.Issuers) == 0 || slices.Contains(cfg.Issuers, ""):
		return nil, fmt.Errorf("oidc %s: at least one issuer, none empty", cfg.Name)
	case len(cfg.Audience) == 0 || slices.Contains(cfg.Audience, ""):
		return nil, fmt.Errorf("oidc %s: at least one client ID (audience), none empty", cfg.Name)
	case cfg.MaxAge < 0 || cfg.RefreshEvery < 0:
		return nil, fmt.Errorf("oidc %s: negative duration", cfg.Name)
	}
	if cfg.RefreshEvery == 0 {
		cfg.RefreshEvery = time.Hour
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Provider{cfg: cfg}, nil
}

// Google: Sign in with Google (web, Android, iOS). clientIDs are the OAuth client IDs of each app.
func Google(clientIDs ...string) (*Provider, error) {
	return New(Config{Name: "google", Issuers: []string{"https://accounts.google.com", "accounts.google.com"},
		Audience: clientIDs, JWKSURL: "https://www.googleapis.com/oauth2/v3/certs"})
}

// Apple: Sign in with Apple. clientIDs are the app's bundle ID (native) and Services ID (web).
// Apple sends the email and name only on the first sign-in; the name never in the token.
func Apple(clientIDs ...string) (*Provider, error) {
	return New(Config{Name: "apple", Issuers: []string{"https://appleid.apple.com"},
		Audience: clientIDs, JWKSURL: "https://appleid.apple.com/auth/keys"})
}

// Microsoft: Microsoft Entra ID for one tenant (a tenant ID, not "common" or "organizations",
// whose tokens carry each user's own tenant as issuer). Personal Microsoft accounts are the
// consumers tenant, 9188040d-6c67-4c5b-b112-36a304b66dad.
func Microsoft(tenantID string, clientIDs ...string) (*Provider, error) {
	if tenantID == "" || strings.ContainsAny(tenantID, "/?#") || slices.Contains([]string{"common", "organizations", "consumers"}, tenantID) {
		return nil, fmt.Errorf("oidc microsoft: tenant %q: want a tenant ID", tenantID)
	}
	return New(Config{Name: "microsoft", Issuers: []string{"https://login.microsoftonline.com/" + tenantID + "/v2.0"},
		Audience: clientIDs, JWKSURL: "https://login.microsoftonline.com/" + tenantID + "/discovery/v2.0/keys"})
}

func (p *Provider) Name() string { return p.cfg.Name }

func (p *Provider) Verify(ctx context.Context, credential json.RawMessage, now time.Time) (auth.Identity, error) {
	var c struct {
		IDToken string `json:"id_token"`
	}
	if err := jwt.StrictJSON(credential, &c); err != nil || c.IDToken == "" {
		return auth.Identity{}, invalid(`want {"id_token": …}`)
	}
	parts := strings.Split(c.IDToken, ".")
	if len(parts) != 3 || strings.ContainsAny(c.IDToken, "\r\n") {
		return auth.Identity{}, invalid("not a JWT")
	}
	header, err := jwt.Fields(parts[0])
	if err != nil {
		return auth.Identity{}, invalid("bad header")
	}
	alg, kid := jwt.Str(header["alg"]), jwt.Str(header["kid"])
	if alg != "RS256" && alg != "ES256" {
		return auth.Identity{}, invalid("alg must be RS256 or ES256")
	}
	sig, err := jwt.B64.DecodeString(parts[2])
	if err != nil {
		return auth.Identity{}, invalid("bad signature encoding")
	}
	key, err := p.key(ctx, kid, now)
	if err != nil {
		return auth.Identity{}, err
	}
	// The signature first: nothing in the claims is trusted until it matches.
	if !verifySig(alg, key, []byte(parts[0]+"."+parts[1]), sig) {
		return auth.Identity{}, invalid("bad signature")
	}
	claims, err := jwt.Fields(parts[1])
	if err != nil {
		return auth.Identity{}, invalid("bad claims")
	}
	sub := jwt.Str(claims["sub"])
	exp, expOK := jwt.Date(claims["exp"])
	iat, iatOK := jwt.Date(claims["iat"])
	nbf, nbfOK := jwt.Date(claims["nbf"])
	switch {
	case !slices.Contains(p.cfg.Issuers, jwt.Str(claims["iss"])):
		return auth.Identity{}, invalid("wrong issuer")
	case !p.audience(claims):
		return auth.Identity{}, invalid("aud is not one of this app's client IDs")
	case !utf8.Valid(claims["sub"]) || !jwt.Printable(sub):
		return auth.Identity{}, invalid("sub is required: printable UTF-8, at most 255 bytes")
	case !expOK:
		return auth.Identity{}, invalid("exp is required")
	case !now.Before(exp.Add(Leeway)):
		return auth.Identity{}, invalid("expired")
	case !iatOK:
		return auth.Identity{}, invalid("iat is required")
	case now.Add(Leeway).Before(iat):
		return auth.Identity{}, invalid("issued in the future")
	case p.cfg.MaxAge > 0 && now.Sub(iat) > p.cfg.MaxAge+Leeway:
		return auth.Identity{}, invalid("issued too long ago")
	case claims["nbf"] != nil && (!nbfOK || now.Add(Leeway).Before(nbf)):
		return auth.Identity{}, invalid("not valid yet")
	}
	id := auth.Identity{Provider: p.cfg.Name, Subject: sub, Username: jwt.Str(claims["preferred_username"]),
		DisplayName: jwt.Str(claims["name"]), Lang: jwt.Str(claims["locale"])}
	if email := jwt.Str(claims["email"]); email != "" {
		// Apple sends email_verified as "true"; others as true.
		v := jwt.Str(claims["email_verified"]) == "true" || string(claims["email_verified"]) == "true"
		id.Meta = map[string]string{"email": email, "email_verified": strconv.FormatBool(v)}
	}
	return id, nil
}

// audience: aud contains one of the client IDs, and when aud names several parties, azp (the
// party the token was issued to) is one of ours (OpenID Connect Core 3.1.3.7).
func (p *Provider) audience(claims map[string]json.RawMessage) bool {
	var list []string
	if s := jwt.Str(claims["aud"]); s != "" {
		list = []string{s}
	} else if json.Unmarshal(claims["aud"], &list) != nil {
		return false
	}
	if !slices.ContainsFunc(list, func(a string) bool { return slices.Contains(p.cfg.Audience, a) }) {
		return false
	}
	if azp, ok := claims["azp"]; ok && len(list) > 1 {
		return slices.Contains(p.cfg.Audience, jwt.Str(azp))
	}
	return true
}

func invalid(why string) error { return fmt.Errorf("%w: %s", auth.ErrInvalidCredential, why) }

// key returns the signing key kid names, fetching the key set when it's stale or doesn't have it.
// ponytail: one mutex, so a fetch blocks other logins of this provider for its duration (≤ the
// client timeout); fine at login rates, singleflight if it ever shows.
func (p *Provider) key(ctx context.Context, kid string, now time.Time) (crypto.PublicKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k, ok := p.keys[kid]
	stale := now.Sub(p.fetched) >= p.cfg.RefreshEvery
	if ok && !stale {
		return k, nil
	}
	if !stale && now.Sub(p.fetched) < time.Minute {
		return nil, invalid("unknown signing key") // just fetched: a made-up kid can't make us refetch
	}
	keys, err := p.fetch(ctx)
	if err != nil {
		if ok {
			return k, nil // the provider is down: keep the keys we have
		}
		return nil, fmt.Errorf("oidc %s: signing keys: %w", p.cfg.Name, err)
	}
	p.keys, p.fetched = keys, now
	if k, ok = keys[kid]; !ok {
		return nil, invalid("unknown signing key")
	}
	return k, nil
}

func (p *Provider) fetch(ctx context.Context) (map[string]crypto.PublicKey, error) {
	url := p.cfg.JWKSURL
	if url == "" {
		var doc struct {
			Issuer  string `json:"issuer"`
			JWKSURI string `json:"jwks_uri"`
		}
		if err := p.get(ctx, strings.TrimSuffix(p.cfg.Issuers[0], "/")+"/.well-known/openid-configuration", &doc); err != nil {
			return nil, err
		}
		if doc.Issuer != p.cfg.Issuers[0] || !strings.HasPrefix(doc.JWKSURI, "https://") {
			return nil, fmt.Errorf("discovery: issuer %q, jwks_uri %q", doc.Issuer, doc.JWKSURI)
		}
		url = doc.JWKSURI
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := p.get(ctx, url, &set); err != nil {
		return nil, err
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if pub := k.public(); pub != nil && (k.Use == "" || k.Use == "sig") {
			keys[k.Kid] = pub
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("no usable keys in the key set")
	}
	return keys, nil
}

func (p *Provider) get(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := p.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(v)
}

// jwk is one key of a JWKS (RFC 7517). Only RSA and EC P-256 signing keys are used.
type jwk struct {
	Kty, Kid, Use, Alg, Crv, N, E, X, Y string
}

func (k jwk) public() crypto.PublicKey {
	num := func(s string) *big.Int {
		b, err := jwt.B64.DecodeString(s)
		if err != nil || len(b) == 0 {
			return nil
		}
		return new(big.Int).SetBytes(b)
	}
	switch {
	case k.Kty == "RSA" && (k.Alg == "" || k.Alg == "RS256"):
		n, e := num(k.N), num(k.E)
		if n == nil || e == nil || n.BitLen() < 2048 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
			return nil
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}
	case k.Kty == "EC" && k.Crv == "P-256" && (k.Alg == "" || k.Alg == "ES256"):
		x, y := num(k.X), num(k.Y)
		if x == nil || y == nil {
			return nil
		}
		// Round-trip through the uncompressed encoding: ecdsa refuses points off the curve.
		b := make([]byte, 65)
		b[0] = 4
		if x.BitLen() > 256 || y.BitLen() > 256 {
			return nil
		}
		x.FillBytes(b[1:33])
		y.FillBytes(b[33:])
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), b)
		if err != nil {
			return nil
		}
		return pub
	}
	return nil
}

func verifySig(alg string, key crypto.PublicKey, signed, sig []byte) bool {
	h := sha256.Sum256(signed)
	switch k := key.(type) {
	case *rsa.PublicKey:
		return alg == "RS256" && rsa.VerifyPKCS1v15(k, crypto.SHA256, h[:], sig) == nil
	case *ecdsa.PublicKey:
		if alg != "ES256" || len(sig) != 64 {
			return false
		}
		return ecdsa.Verify(k, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
	}
	return false
}
