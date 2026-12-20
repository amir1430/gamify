// Command gamify is a sample brand: the platform without games. Infra comes from gamify.yaml
// (GAMIFY_CONFIG), product settings and keys from env. A brand copies this file and registers its
// own games.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/amir1430/gamify/admin"
	"github.com/amir1430/gamify/app"
	"github.com/amir1430/gamify/auth"
	"github.com/amir1430/gamify/auth/custom"
	"github.com/amir1430/gamify/auth/guest"
	"github.com/amir1430/gamify/auth/oidc"
	"github.com/amir1430/gamify/auth/password"
	"github.com/amir1430/gamify/auth/telegram"
	"github.com/amir1430/gamify/config"
	"github.com/amir1430/gamify/config/drivers"
	"github.com/amir1430/gamify/fairness"
	"github.com/amir1430/gamify/flags"
	"github.com/amir1430/gamify/flags/flagsadmin"
	"github.com/amir1430/gamify/ledger"
	"github.com/amir1430/gamify/matchmaking"
	"github.com/amir1430/gamify/matchmaking/matchmakingadmin"
	"github.com/amir1430/gamify/party"
	"github.com/amir1430/gamify/party/partyadmin"
	"github.com/amir1430/gamify/payments"
	"github.com/amir1430/gamify/payments/paymentsadmin"
	"github.com/amir1430/gamify/payments/paymentstest"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		return adminCmd(os.Args[2:])
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(envOr("GAMIFY_CONFIG", "gamify.yaml"))
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.Log.Level})))
	d, closeDrivers, err := drivers.Build(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeDrivers()

	// Seed encryption key. Never in Postgres, never in the repo.
	seedKey, err := hex.DecodeString(env("SEED_KEY"))
	if err != nil {
		return err
	}
	sealer, err := fairness.NewSealer(envOr("SEED_KEY_ID", "k1"), seedKey)
	if err != nil {
		return err
	}
	currencies, err := parseCurrencies(envOr("CURRENCIES", "usd:1:1,tickets:2:10:1000"))
	if err != nil {
		return err
	}

	pw, err := logins(ctx, &d)
	if err != nil {
		return err
	}

	ac := cfg.App()
	ac.Currencies, ac.DevFaucet = currencies, os.Getenv("DEV_FAUCET") == "true"
	a, err := app.New(ctx, ac, d)
	if err != nil {
		return err
	}
	if pw != nil {
		pw.Routes(a.HTTP)
	}
	fair, err := fairness.Register(ctx, a, sealer)
	if err != nil {
		return err
	}
	// The sample has no game, so no queues; a brand calls mm.Queue(...) for each of its own.
	parties, err := party.Register(ctx, a, party.Config{})
	if err != nil {
		return err
	}
	mm, err := matchmaking.Register(ctx, a, parties, matchmaking.Config{})
	if err != nil {
		return err
	}
	// A brand registers its own Receivers and Senders here (see docs/writing-a-game.md).
	pay, err := payments.Register(ctx, a, payments.Config{})
	if err != nil {
		return err
	}
	fl, err := flags.Register(ctx, a, flags.Config{})
	if err != nil {
		return err
	}
	if ac.DevFaucet {
		if err := devPayments(pay, currencies); err != nil {
			return err
		}
	}
	acfg, adminOn, err := adminConfig(os.Getenv)
	if err != nil {
		return err
	}
	if adminOn {
		acfg.Fairness = fair
		adm, err := admin.Register(ctx, a, acfg)
		if err != nil {
			return err
		}
		if err := errors.Join(partyadmin.Register(adm, parties), matchmakingadmin.Register(adm, mm), paymentsadmin.Register(adm, pay, paymentsadmin.Config{}),
			flagsadmin.Register(adm, fl)); err != nil {
			return err
		}
	}
	return a.Run(ctx)
}

// devPayments registers the fake method "dev" for DEV_FAUCET: one receiver for every currency (it
// answers an address; nothing ever pays it, so dev deposits are never credited) and one sender
// (every withdrawal auto-approved and paid) for every withdrawable one. It moves no real money:
// never use it, or DEV_FAUCET, where money is real.
func devPayments(s *payments.Service, cs []ledger.CurrencyConfig) error {
	r, snd := &paymentstest.Receiver{Method: "dev"}, &paymentstest.Sender{Method: "dev"}
	for _, c := range cs {
		if err := s.Receiver(c.Code, r, payments.DepositLimits{}); err != nil {
			return err
		}
		if c.Withdrawable {
			if err := s.Sender(c.Code, snd, payments.WithdrawLimits{AutoApproveUpTo: math.MaxInt64}); err != nil {
				return err
			}
		}
	}
	return nil
}

// adminCmd runs `gamify admin add-user <email> <role>`: it opens only the Postgres pool.
func adminCmd(args []string) error {
	if len(args) != 3 || args[0] != "add-user" {
		return errors.New("usage: gamify admin add-user <email> <owner|operator|support|viewer>")
	}
	role, err := parseRole(args[2])
	if err != nil {
		return err
	}
	cfg, err := config.Load(envOr("GAMIFY_CONFIG", "gamify.yaml"))
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.Postgres.DSN)
	if err != nil {
		return err
	}
	defer pool.Close()
	pw, err := admin.CreateUser(ctx, pool, args[1], role)
	if err != nil {
		return err
	}
	fmt.Printf("created %s (%s)\npassword: %s\nlog in to enrol TOTP\n", strings.ToLower(strings.TrimSpace(args[1])), role, pw)
	return nil
}

func parseRole(s string) (admin.Role, error) {
	r := admin.Role(s)
	if !r.Valid() {
		return "", fmt.Errorf("role %q: want owner, operator, support or viewer", s)
	}
	return r, nil
}

// adminConfig reads the console's settings: off (false) unless ADMIN_ADDR is set. Also
// ADMIN_ORIGIN, ADMIN_TOTP_KEY (64 hex chars), ADMIN_ALLOW_IPS (CIDRs) and
// ADMIN_APPROVE_ABOVE ("code:minor-units,…"); TG_BOT_TOKEN enables Telegram login to the console.
func adminConfig(getenv func(string) string) (admin.Config, bool, error) {
	addr := getenv("ADMIN_ADDR")
	if addr == "" {
		return admin.Config{}, false, nil
	}
	cfg := admin.Config{Addr: addr, Origin: getenv("ADMIN_ORIGIN"), TelegramBotToken: getenv("TG_BOT_TOKEN")}
	key, err := hex.DecodeString(getenv("ADMIN_TOTP_KEY"))
	if err != nil || len(key) != 32 {
		return cfg, false, errors.New("ADMIN_TOTP_KEY: want 64 hex chars (openssl rand -hex 32)")
	}
	cfg.TOTPKey = key
	if v := getenv("ADMIN_ALLOW_IPS"); v != "" {
		for _, part := range strings.Split(v, ",") {
			p, err := netip.ParsePrefix(strings.TrimSpace(part))
			if err != nil {
				return cfg, false, fmt.Errorf("ADMIN_ALLOW_IPS: %w", err)
			}
			cfg.AllowIPs = append(cfg.AllowIPs, p)
		}
	}
	if v := getenv("ADMIN_APPROVE_ABOVE"); v != "" {
		cfg.ApproveAbove = map[ledger.Currency]int64{}
		for _, part := range strings.Split(v, ",") {
			code, amt, ok := strings.Cut(strings.TrimSpace(part), ":")
			n, err := strconv.ParseInt(amt, 10, 64)
			if !ok || code == "" || err != nil || n < 0 {
				return cfg, false, fmt.Errorf("ADMIN_APPROVE_ABOVE: %q: want code:minor-units (>= 0)", part)
			}
			cfg.ApproveAbove[ledger.Currency(code)] = n
		}
	}
	return cfg, true, nil
}

// parseCurrencies reads "code:ledger:minamount[:welcome[:decimals[:flags]]],…", the first being
// the default; flags are "t" (transferable) and "w" (withdrawable), in any order, or omitted.
func parseCurrencies(s string) ([]ledger.CurrencyConfig, error) {
	var out []ledger.CurrencyConfig
	for _, part := range strings.Split(s, ",") {
		f := strings.Split(strings.TrimSpace(part), ":")
		if len(f) < 3 || len(f) > 6 {
			return nil, fmt.Errorf("CURRENCIES: %q: want code:ledger:minamount[:welcome[:decimals[:flags]]]", part)
		}
		f = append(f, []string{"", "", "", "0", "0", ""}[len(f):]...)
		lg, err1 := strconv.ParseUint(f[1], 10, 32)
		minAmount, err2 := strconv.ParseInt(f[2], 10, 64)
		welcome, err3 := strconv.ParseInt(f[3], 10, 64)
		decimals, err4 := strconv.ParseUint(f[4], 10, 8)
		if err := errors.Join(err1, err2, err3, err4); err != nil {
			return nil, fmt.Errorf("CURRENCIES: %q: %w", part, err)
		}
		if !slices.Contains([]string{"", "t", "w", "tw", "wt"}, f[5]) {
			return nil, fmt.Errorf("CURRENCIES: %q: transferable/withdrawable flags: t, w", part)
		}
		if decimals > 18 {
			return nil, fmt.Errorf("CURRENCIES: %q: decimals %d > 18", part, decimals)
		}
		out = append(out, ledger.CurrencyConfig{Code: ledger.Currency(f[0]), Ledger: uint32(lg), MinAmount: minAmount,
			Welcome: welcome, Decimals: uint8(decimals), Transferable: strings.Contains(f[5], "t"), Withdrawable: strings.Contains(f[5], "w")})
	}
	return out, nil
}

// logins adds the login providers env turns on to d.Auth; at least one is required. It returns
// the password provider, if on, for its sign-up routes.
//
//	TG_BOT_TOKEN                                 Telegram Mini App
//	AUTH_JWT_SECRET, AUTH_JWT_AUDIENCE           a brand-signed JWT (custom)
//	AUTH_GUEST=true                              guest play with a device secret
//	AUTH_PASSWORD=true                           email and password (no verification or reset: the sample sends no email)
//	AUTH_GOOGLE_CLIENT_IDS                       Sign in with Google (comma-separated client IDs)
//	AUTH_APPLE_CLIENT_IDS                        Sign in with Apple (bundle and Services IDs)
//	AUTH_MICROSOFT_TENANT, _CLIENT_IDS           Microsoft Entra ID
//	AUTH_OIDC_NAME, _ISSUER, _CLIENT_IDS         any other OpenID Connect provider (Okta, Auth0, Keycloak…)
func logins(ctx context.Context, d *app.Drivers) (*password.Provider, error) {
	ids := func(k string) []string {
		var out []string
		for _, s := range strings.Split(os.Getenv(k), ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	add := func(p auth.Provider, err error) error {
		if err == nil {
			d.Auth = append(d.Auth, p)
		}
		return err
	}
	var errs []error
	if token := os.Getenv("TG_BOT_TOKEN"); token != "" {
		d.Auth = append(d.Auth, telegram.New(token))
	}
	if secret := os.Getenv("AUTH_JWT_SECRET"); secret != "" {
		errs = append(errs, add(custom.New(custom.Config{Secret: []byte(secret), Audience: os.Getenv("AUTH_JWT_AUDIENCE")})))
	}
	if os.Getenv("AUTH_GUEST") == "true" {
		d.Auth = append(d.Auth, guest.New())
	}
	if c := ids("AUTH_GOOGLE_CLIENT_IDS"); c != nil {
		errs = append(errs, add(oidc.Google(c...)))
	}
	if c := ids("AUTH_APPLE_CLIENT_IDS"); c != nil {
		errs = append(errs, add(oidc.Apple(c...)))
	}
	if t := os.Getenv("AUTH_MICROSOFT_TENANT"); t != "" {
		errs = append(errs, add(oidc.Microsoft(t, ids("AUTH_MICROSOFT_CLIENT_IDS")...)))
	}
	if iss := os.Getenv("AUTH_OIDC_ISSUER"); iss != "" {
		errs = append(errs, add(oidc.New(oidc.Config{Name: envOr("AUTH_OIDC_NAME", "sso"), Issuers: []string{iss},
			Audience: ids("AUTH_OIDC_CLIENT_IDS")})))
	}
	var pw *password.Provider
	if os.Getenv("AUTH_PASSWORD") == "true" {
		var err error
		if pw, err = password.New(ctx, d.Pool, password.Config{}); err != nil {
			return nil, err
		}
		d.Auth = append(d.Auth, pw)
	}
	return pw, errors.Join(errs...)
}

func env(k string) string {
	v := os.Getenv(k)
	if v == "" {
		slog.Error("missing env", "key", k)
		os.Exit(1)
	}
	return v
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
