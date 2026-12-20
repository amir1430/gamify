// Package custom is the auth provider for a brand with its own accounts: the brand's backend signs
// a short-lived HS256 JWT for its user and the client posts it to /auth/custom as {"token": …}.
//
// Header: exactly {"alg":"HS256"}, optionally with "typ":"JWT". Claims: sub (required, the brand's
// user ID: printable UTF-8, at most 255 bytes), aud (required, must contain Config.Audience, so a
// token the brand made for another service can't log in here), exp (required, at most
// Config.MaxLifetime ahead), nbf (optional), name, preferred_username and locale (optional profile).
// Other claims (iat, iss, jti) are ignored.
package custom

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amir1430/gamify/auth"
	"github.com/amir1430/gamify/auth/internal/jwt"
)

// MinSecret is the shortest HS256 key accepted: the hash's own size (RFC 7518 3.2).
const MinSecret = 32

// Leeway absorbs clock skew between the brand's servers and ours.
const Leeway = 30 * time.Second

type Config struct {
	Secret      []byte        // shared with the brand's backend, at least MinSecret bytes
	Audience    string        // required in every token's aud
	MaxLifetime time.Duration // how far ahead exp may be (default 15m): a token is a short-lived bearer credential
}

type Provider struct{ cfg Config }

var _ auth.Provider = (*Provider)(nil)

func New(cfg Config) (*Provider, error) {
	if len(cfg.Secret) < MinSecret {
		return nil, fmt.Errorf("custom: secret is %d bytes, want at least %d", len(cfg.Secret), MinSecret)
	}
	if cfg.Audience == "" {
		return nil, errors.New("custom: an audience is required")
	}
	if cfg.MaxLifetime == 0 {
		cfg.MaxLifetime = 15 * time.Minute
	}
	cfg.Secret = bytes.Clone(cfg.Secret)
	return &Provider{cfg: cfg}, nil
}

func (*Provider) Name() string { return "custom" }

func (p *Provider) Verify(_ context.Context, credential json.RawMessage, now time.Time) (auth.Identity, error) {
	var c struct {
		Token string `json:"token"`
	}
	if err := jwt.StrictJSON(credential, &c); err != nil || c.Token == "" {
		return auth.Identity{}, invalid("want {\"token\": …}")
	}
	parts := strings.Split(c.Token, ".")
	if len(parts) != 3 || strings.ContainsAny(c.Token, "\r\n") {
		return auth.Identity{}, invalid("not a JWT")
	}
	sig, err := jwt.B64.DecodeString(parts[2])
	if err != nil {
		return auth.Identity{}, invalid("bad signature encoding")
	}
	// The signature first: nothing in the token is trusted, the header included, until it matches.
	m := hmac.New(sha256.New, p.cfg.Secret)
	m.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(m.Sum(nil), sig) {
		return auth.Identity{}, invalid("bad signature")
	}
	header, err := jwt.Fields(parts[0])
	if err != nil || len(header) > 2 || jwt.Str(header["alg"]) != "HS256" || (header["typ"] != nil && jwt.Str(header["typ"]) != "JWT") ||
		(len(header) == 2 && header["typ"] == nil) {
		return auth.Identity{}, invalid(`header must be {"alg":"HS256"} (typ "JWT" allowed)`)
	}
	claims, err := jwt.Fields(parts[1])
	if err != nil {
		return auth.Identity{}, invalid("bad claims")
	}
	sub := jwt.Str(claims["sub"])
	exp, expOK := jwt.Date(claims["exp"])
	nbf, nbfOK := jwt.Date(claims["nbf"])
	switch {
	case !utf8.Valid(claims["sub"]) || !jwt.Printable(sub): // decoding would turn bad bytes into U+FFFD
		return auth.Identity{}, invalid("sub is required: printable UTF-8, at most 255 bytes")
	case !jwt.Audience(claims["aud"], p.cfg.Audience):
		return auth.Identity{}, invalid("aud must contain " + strconv.Quote(p.cfg.Audience))
	case !expOK:
		return auth.Identity{}, invalid("exp is required")
	case !now.Before(exp):
		return auth.Identity{}, invalid("expired")
	case exp.After(now.Add(p.cfg.MaxLifetime + Leeway)):
		return auth.Identity{}, invalid("exp is too far ahead")
	case claims["nbf"] != nil && (!nbfOK || now.Add(Leeway).Before(nbf)):
		return auth.Identity{}, invalid("not valid yet")
	}
	return auth.Identity{Provider: p.Name(), Subject: sub, Username: jwt.Str(claims["preferred_username"]),
		DisplayName: jwt.Str(claims["name"]), Lang: jwt.Str(claims["locale"])}, nil
}

func invalid(why string) error { return fmt.Errorf("%w: %s", auth.ErrInvalidCredential, why) }
