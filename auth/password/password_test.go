package password

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amir1430/gamify/apptest"
	"github.com/amir1430/gamify/auth"
)

type mail struct {
	to    string
	kind  Kind
	token string
}

func setup(t *testing.T, cfg Config) (*Provider, *[]mail) {
	a := apptest.New(t)
	var sent []mail
	if cfg.Send == nil {
		cfg.Send = func(_ context.Context, to string, kind Kind, token string) error {
			sent = append(sent, mail{to, kind, token})
			return nil
		}
	}
	p, err := New(context.Background(), a.Pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p, &sent
}

func login(p *Provider, email, pw string, now time.Time) (auth.Identity, error) {
	b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	return p.Verify(context.Background(), b, now)
}

func TestSignupLogin(t *testing.T) {
	p, sent := setup(t, Config{MaxFails: 3, Lockout: time.Minute})
	ctx, now := context.Background(), time.Now()
	id, err := p.Signup(ctx, " Ann@Example.com ", "correct horse", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].to != "ann@example.com" || (*sent)[0].kind != KindVerify {
		t.Fatalf("sent %+v", *sent)
	}
	if _, err := p.Signup(ctx, "ann@example.com", "another one", now); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("second signup: %v", err)
	}
	if _, err := p.Signup(ctx, "bob@example.com", "short", now); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	for _, bad := range []string{"", "no-at", "@x", "x@", "a b@c", "a@b@c"} {
		if _, err := p.Signup(ctx, bad, "correct horse", now); !errors.Is(err, ErrBadEmail) {
			t.Errorf("%q: %v", bad, err)
		}
	}

	got, err := login(p, "ANN@example.com", "correct horse", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "password" || got.Subject != itoa(id) || got.Meta["email"] != "ann@example.com" || got.Meta["email_verified"] != "false" {
		t.Fatalf("identity %+v", got)
	}
	if _, err := login(p, "nobody@example.com", "correct horse", now); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("unknown email: %v", err)
	}

	// Three wrong passwords lock the account, the right one included, until Lockout passes.
	for range 3 {
		if _, err := login(p, "ann@example.com", "wrong horse", now); !errors.Is(err, auth.ErrInvalidCredential) {
			t.Fatal(err)
		}
	}
	if _, err := login(p, "ann@example.com", "correct horse", now); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("locked account logged in: %v", err)
	}
	if _, err := login(p, "ann@example.com", "correct horse", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("after lockout: %v", err)
	}

	// Verification: the emailed token works once.
	tok := (*sent)[0].token
	if err := p.ConfirmEmail(ctx, tok, now); err != nil {
		t.Fatal(err)
	}
	if err := p.ConfirmEmail(ctx, tok, now); !errors.Is(err, ErrBadToken) {
		t.Fatalf("token reused: %v", err)
	}
	if got, _ := login(p, "ann@example.com", "correct horse", now.Add(2*time.Minute)); got.Meta["email_verified"] != "true" {
		t.Fatalf("not verified: %+v", got)
	}
}

func TestReset(t *testing.T) {
	p, sent := setup(t, Config{RequireVerified: true, TokenTTL: time.Minute})
	ctx, now := context.Background(), time.Now()
	if _, err := p.Signup(ctx, "ann@example.com", "correct horse", now); err != nil {
		t.Fatal(err)
	}
	if _, err := login(p, "ann@example.com", "correct horse", now); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatalf("unverified login with RequireVerified: %v", err)
	}
	if err := p.Forgot(ctx, "nobody@example.com", now); err != nil || len(*sent) != 1 {
		t.Fatalf("forgot for an unknown email: %v, %d sent", err, len(*sent))
	}
	p.Forgot(ctx, "ann@example.com", now)
	p.Forgot(ctx, "ann@example.com", now) // replaces the first token
	first, second := (*sent)[1].token, (*sent)[2].token
	if err := p.Reset(ctx, first, "new password", now); !errors.Is(err, ErrBadToken) {
		t.Fatalf("replaced token: %v", err)
	}
	if err := p.Reset(ctx, second, "short", now); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	if err := p.Reset(ctx, second, "new password", now.Add(2*time.Minute)); !errors.Is(err, ErrBadToken) {
		t.Fatalf("expired token: %v", err)
	}
	p.Forgot(ctx, "ann@example.com", now)
	if err := p.Reset(ctx, (*sent)[3].token, "new password", now); err != nil {
		t.Fatal(err)
	}
	if _, err := login(p, "ann@example.com", "correct horse", now); !errors.Is(err, auth.ErrInvalidCredential) {
		t.Fatal("old password still works")
	}
	if got, err := login(p, "ann@example.com", "new password", now); err != nil || got.Meta["email_verified"] != "true" {
		t.Fatalf("after reset: %+v, %v", got, err)
	}
	if err := p.ConfirmEmail(ctx, (*sent)[3].token, now); !errors.Is(err, ErrBadToken) {
		t.Fatal("a reset token verified an email")
	}
}

func TestRoutes(t *testing.T) {
	p, _ := setup(t, Config{})
	mux := http.NewServeMux()
	p.Routes(mux)
	post := func(path, body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w.Code
	}
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/auth/password/signup", `{"email":"a@b.c","password":"correct horse"}`, 201},
		{"/auth/password/signup", `{"email":"a@b.c","password":"correct horse"}`, 409},
		{"/auth/password/signup", `{"email":"x@b.c","password":"short"}`, 400},
		{"/auth/password/signup", `nope`, 400},
		{"/auth/password/verify", `{"token":"nope"}`, 400},
		{"/auth/password/forgot", `{"email":"who@b.c"}`, 204},
		{"/auth/password/reset", `{"token":"nope","password":"long enough"}`, 400},
	} {
		if got := post(c.path, c.body); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.path, c.body, got, c.want)
		}
	}
}

func TestConfig(t *testing.T) {
	a := apptest.New(t)
	if _, err := New(context.Background(), a.Pool, Config{RequireVerified: true}); err == nil {
		t.Fatal("RequireVerified without Send accepted")
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
