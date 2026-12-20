// Package password is the auth provider for email and password accounts, which it stores in its
// own tables (goose table goose_auth_password). Passwords are hashed with argon2id; wrong ones lock
// the account for a while. With a Send function it also verifies emails and resets passwords by
// emailing one-time tokens.
//
// Login is POST /auth/password with {"email": …, "password": …}. Routes adds the rest:
//
//	POST /auth/password/signup  {"email", "password"}  201; 409 email taken, 400 weak password
//	POST /auth/password/verify  {"token"}              204; 400 bad or expired token (with Send)
//	POST /auth/password/forgot  {"email"}              204 whether or not the email exists (with Send)
//	POST /auth/password/reset   {"token", "password"}  204; 400 bad token or weak password (with Send)
//
// Signup tells whether an email has an account (409), as most sign-up forms do.
package password

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amir1430/gamify/auth"
	"github.com/amir1430/gamify/auth/password/internal/store"
	"github.com/amir1430/gamify/db"
	"github.com/amir1430/gamify/internal/argon"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrations is the module's tables (goose table goose_auth_password).
//
//go:embed migrations/*.sql
var Migrations embed.FS

// Kind is what an emailed token is for.
type Kind string

const (
	KindVerify Kind = "verify" // confirm the email: POST /auth/password/verify
	KindReset  Kind = "reset"  // choose a new password: POST /auth/password/reset
)

// maxPassword bounds the work one argon2id call does on attacker input.
const maxPassword = 1024

// maxInFlight caps argon2id runs at once in this process (logins, sign-ups, resets), so a flood
// queues instead of taking every CPU and pool connection.
const maxInFlight = 4

var (
	ErrEmailTaken   = errors.New("password: an account with this email exists")
	ErrBadEmail     = errors.New("password: not an email address")
	ErrWeakPassword = errors.New("password: password too short")
	ErrBadToken     = errors.New("password: invalid or expired token")
)

type Config struct {
	MinLength int           // shortest password accepted, in characters (default 8)
	MaxFails  int           // wrong passwords in a row that lock the account (default 10; -1 never locks)
	Lockout   time.Duration // how long a lock lasts (default 15m)
	TokenTTL  time.Duration // how long an emailed token works (default 1h)
	// RequireVerified refuses login until the email is verified. Needs Send.
	RequireVerified bool
	// Send emails token to email: a link to the brand's page that posts it back. Nil: no
	// verification and no reset (Routes doesn't add those routes).
	Send func(ctx context.Context, email string, kind Kind, token string) error
}

type Provider struct {
	pool *pgxpool.Pool
	q    *store.Queries
	cfg  Config
	sem  chan struct{}
}

var _ auth.Provider = (*Provider)(nil)

// New migrates the module's tables and returns the provider; add it to app.Drivers.Auth, and call
// Routes with the app's mux for sign-up and reset.
func New(ctx context.Context, pool *pgxpool.Pool, cfg Config) (*Provider, error) {
	if cfg.MinLength < 0 || cfg.MaxFails < -1 || cfg.Lockout < 0 || cfg.TokenTTL < 0 {
		return nil, errors.New("password: negative setting")
	}
	if cfg.RequireVerified && cfg.Send == nil {
		return nil, errors.New("password: RequireVerified needs Send")
	}
	cfg.MinLength = cmp.Or(cfg.MinLength, 8)
	cfg.MaxFails = cmp.Or(cfg.MaxFails, 10)
	cfg.Lockout = cmp.Or(cfg.Lockout, 15*time.Minute)
	cfg.TokenTTL = cmp.Or(cfg.TokenTTL, time.Hour)
	if err := db.Migrate(ctx, pool, Migrations, "goose_auth_password"); err != nil {
		return nil, err
	}
	return &Provider{pool: pool, q: store.New(pool), cfg: cfg, sem: make(chan struct{}, maxInFlight)}, nil
}

func (*Provider) Name() string { return "password" }

func (p *Provider) Verify(ctx context.Context, credential json.RawMessage, now time.Time) (auth.Identity, error) {
	var c struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(credential, &c); err != nil {
		return auth.Identity{}, invalid(`want {"email": …, "password": …}`)
	}
	email, err := normalize(c.Email)
	if err != nil || c.Password == "" || len(c.Password) > maxPassword {
		return auth.Identity{}, invalid("wrong email or password")
	}
	if err := p.acquire(ctx); err != nil {
		return auth.Identity{}, err
	}
	defer p.release()
	a, err := p.q.GetAccount(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		argon.Check(argon.Dummy, c.Password) // as slow as a wrong password: don't reveal which emails exist
		return auth.Identity{}, invalid("wrong email or password")
	}
	if err != nil {
		return auth.Identity{}, err
	}
	if a.LockedUntil.Valid && now.Before(a.LockedUntil.Time) {
		return auth.Identity{}, invalid("too many wrong passwords, try again later")
	}
	if !argon.Check(a.Hash, c.Password) {
		if p.cfg.MaxFails > 0 {
			err := p.q.LoginFailed(ctx, store.LoginFailedParams{ID: a.ID, Max: int32(p.cfg.MaxFails),
				LockedUntil: pgtype.Timestamptz{Time: now.Add(p.cfg.Lockout), Valid: true}})
			if err != nil {
				return auth.Identity{}, err
			}
		}
		return auth.Identity{}, invalid("wrong email or password")
	}
	if err := p.q.LoginOK(ctx, a.ID); err != nil {
		return auth.Identity{}, err
	}
	if p.cfg.RequireVerified && !a.VerifiedAt.Valid {
		return auth.Identity{}, invalid("email not verified")
	}
	return auth.Identity{Provider: "password", Subject: strconv.FormatInt(a.ID, 10),
		Meta: map[string]string{"email": email, "email_verified": strconv.FormatBool(a.VerifiedAt.Valid)}}, nil
}

// Signup creates an account and, with Send, emails a verification token. It returns the account's
// ID, the Identity.Subject its logins get.
func (p *Provider) Signup(ctx context.Context, email, password string, now time.Time) (int64, error) {
	email, err := normalize(email)
	if err != nil {
		return 0, err
	}
	hash, err := p.hash(ctx, password)
	if err != nil {
		return 0, err
	}
	id, err := p.q.CreateAccount(ctx, store.CreateAccountParams{Email: email, Hash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrEmailTaken
	}
	if err != nil {
		return 0, err
	}
	if p.cfg.Send != nil {
		if err := p.send(ctx, id, email, KindVerify, now); err != nil {
			return id, err
		}
	}
	return id, nil
}

// ConfirmEmail marks the token's account verified.
func (p *Provider) ConfirmEmail(ctx context.Context, token string, now time.Time) error {
	id, err := p.take(ctx, token, KindVerify, now)
	if err != nil {
		return err
	}
	return p.q.MarkVerified(ctx, id)
}

// Forgot emails a reset token to email if it has an account, and returns nil either way.
func (p *Provider) Forgot(ctx context.Context, email string, now time.Time) error {
	if p.cfg.Send == nil {
		return errors.New("password: Forgot needs Send")
	}
	email, err := normalize(email)
	if err != nil {
		return nil
	}
	a, err := p.q.GetAccount(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return p.send(ctx, a.ID, email, KindReset, now)
}

// Reset sets a new password for the reset token's account, lifts its lockout and marks its email
// verified (the token came through it).
func (p *Provider) Reset(ctx context.Context, token, password string, now time.Time) error {
	if !p.strong(password) { // before the token is spent
		return ErrWeakPassword
	}
	id, err := p.take(ctx, token, KindReset, now)
	if err != nil {
		return err
	}
	hash, err := p.hash(ctx, password)
	if err != nil {
		return err
	}
	return p.q.SetPassword(ctx, store.SetPasswordParams{ID: id, Hash: hash})
}

func (p *Provider) hash(ctx context.Context, password string) (string, error) {
	if !p.strong(password) {
		return "", ErrWeakPassword
	}
	if err := p.acquire(ctx); err != nil {
		return "", err
	}
	defer p.release()
	return argon.Hash(password)
}

func (p *Provider) send(ctx context.Context, id int64, email string, kind Kind, now time.Time) error {
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	err := p.q.PutToken(ctx, store.PutTokenParams{Hash: sum[:], AccountID: id, Kind: string(kind),
		ExpiresAt: pgtype.Timestamptz{Time: now.Add(p.cfg.TokenTTL), Valid: true}})
	if err != nil {
		return err
	}
	if err := p.cfg.Send(ctx, email, kind, token); err != nil {
		return fmt.Errorf("password: send %s email: %w", kind, err)
	}
	return nil
}

func (p *Provider) take(ctx context.Context, token string, kind Kind, now time.Time) (int64, error) {
	sum := sha256.Sum256([]byte(token))
	id, err := p.q.TakeToken(ctx, store.TakeTokenParams{Hash: sum[:], Kind: string(kind), Now: pgtype.Timestamptz{Time: now, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrBadToken
	}
	return id, err
}

func (p *Provider) strong(password string) bool {
	return utf8.RuneCountInString(password) >= p.cfg.MinLength && len(password) <= maxPassword
}

// acquire waits for a slot to run argon2id, or until the request is gone.
func (p *Provider) acquire(ctx context.Context) error {
	select {
	case p.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Provider) release() { <-p.sem }

// normalize trims and lowercases an email and checks its shape: one @, something on both sides,
// at most 254 bytes, no spaces or control characters. Whether it receives mail is Send's to find.
func normalize(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(email) > 254 || !utf8.ValidString(email) ||
		strings.ContainsFunc(email, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", ErrBadEmail
	}
	return email, nil
}

func invalid(why string) error { return fmt.Errorf("%w: %s", auth.ErrInvalidCredential, why) }
