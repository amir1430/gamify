# Changelog

All notable changes, for brands upgrading. Format: [Keep a Changelog](https://keepachangelog.com),
versions: [semver](https://semver.org). Upgrade notes call out migrations and API changes.

## Unreleased

## [1.4.2] - 2026-12-30

### Fixed
- `payments`: approving a withdrawal no longer takes a second pool connection inside its transaction. `Service.Approve` read the method's limits, and the console's withdrawal actions the row's status before the change, on the pool, so as many of them at once as `max_conns` waited for each other forever, and everything else that needed Postgres with them. Both now read in the transaction.

## [1.4.1] - 2026-12-29

### Fixed
- A panic in a brand's code no longer ends the process for every player. It is logged at Error as `panic`, with `in` (where) and `stack`, and:
  - an RPC handler, `Router.Check` or `CheckData`: that call answers 1000 (`CodeInternal`), counted in `gamify_rpc_total` like any other;
  - an `App.Reconcile` job: the other jobs run, and it runs again on the next pass;
  - an `App.Loop` function: it runs again on the next tick;
  - an `App.Go` worker: restarted with the same backoff as one that returned;
  - `payments`: a `Receiver.Run` is restarted and a `Sender` call counts as an error (the withdrawal stays `sending`, never voided). Both show in `Service.Health`.

  Goroutines a brand starts itself with `go` are still its own to recover.

### Upgrade notes
- Release locks with `defer` in this code: the process now outlives a panic, and so does a lock it left taken.
- In tests, `Router.Call` (`apptest.Call`) answers a panicking handler with 1000 and the stack in the log. `App.RunReconcile` (`apptest`'s `ReconcileNow`) still panics.

## [1.4.0] - 2026-12-20

### Fixed
- `restrict`: a `method?field=value` block matches the field's name case-insensitively, as `encoding/json` does when a handler decodes the payload into a struct. Before, a blocked player could send `{"Game":"chess"}` (or `{"game":"dice","GAME":"chess"}`) and reach the handler's `game` field unblocked. With several spellings of the field in one payload, any one matching blocks the call.
- `admin`: wrong TOTP enrolment codes are audited (`login.fail`, reason `enrol_code`) and limited: the 5th since the login (`maxLoginFails`) ends the enrolment (429 `enrol_ended`), deleting the `mfa=false` session and its pending secret, so the next try needs the password again. Before, `POST /api/totp/enrol` took unlimited guesses for the session's whole life, unaudited, so a session token leaked before enrolment could brute-force the six digits into a full session.
- `ledger.FeeOf` takes `pot*bp` in `math/big`. In int64 it wrapped once a pot passed about 1.84e16 minor units at 500 bp (0.018 of an 18-decimal token): the house fee came out short with no error, or negative so the pot could never settle. `SettlePotFee` and `SettlePoolFee` refuse entries or winners adding up past int64 (`ErrPotOverflow`) instead of wrapping, and so does matchmaking settlement for `Stake * players`. (#4)
- `matchmaking`: a `Numbers` rule's distance and widening are computed without overflow. Numbers come from the client, and a ticket whose number was 2^63 away from the anchor's (say `level = MinInt64` against `0`) read the distance as negative and matched past any `Diff`; with `MaxWait: Forever` and a tiny `Every` the widening could also wrap negative. (#5)
- `ledger/postgres`: a retried post or void is compared on its amount, as TigerBeetle does: a post's `AmountMax` or a void's 0 stands for the whole hold, any other amount must equal what the first one moved, else `ResultExistsDifferent`. Before, a retry of `SettleHeld` with another amount returned `exists` on Postgres, so the caller believed the new amount was charged, while TigerBeetle refused it. A post or void also checks its fields and amount before whether the hold is already posted or voided, in TigerBeetle's order. (#3)
- `ledger/tigerbeetle`: TigerBeetle's `pending_transfer_has_different_*` results map to `ledger.ResultPendingDifferent`, as on Postgres, instead of keeping TigerBeetle's name.

### Added
- `ledger.ErrPotOverflow`.
- Login providers beyond Telegram, each opt-in:
  - `auth/guest`: play without an account. The client keeps a random secret and posts it to `/auth/guest`; the server stores only its SHA-256 as the subject. Upgrade a guest with `auth.link`.
  - `auth/oidc`: any OpenID Connect ID token, verified against the provider's JWKS (RS256, ES256) with issuer, audience (and `azp`), `exp`, `iat`, `nbf` and optional `MaxAge` checks. Presets `oidc.Google`, `oidc.Apple`, `oidc.Microsoft`; `oidc.New` for Okta, Auth0, Keycloak, Entra ID, Cognito, Firebase and SAML directories behind such a broker. The email is in `Identity.Meta` with `email_verified`.
  - `auth/password`: email and password accounts in their own tables (goose table `goose_auth_password`). argon2id, a lockout after `MaxFails` wrong passwords, `Routes` for sign-up and, with a brand-supplied `Send`, email verification, forgot and reset with one-time hashed tokens; `RequireVerified` optional.
- Sample binary: `AUTH_GUEST`, `AUTH_PASSWORD`, `AUTH_GOOGLE_CLIENT_IDS`, `AUTH_APPLE_CLIENT_IDS`, `AUTH_MICROSOFT_TENANT`/`_CLIENT_IDS`, `AUTH_OIDC_ISSUER`/`_CLIENT_IDS`/`_NAME`.
- `docker-compose.yml`: `TG_BOT_TOKEN` is optional; the app gets the new `AUTH_*` variables.
- Releases: each tag gets a GitHub release whose notes are its CHANGELOG section, and the sample binary is published as `ghcr.io/amir1430/gamify:<version>` (and `:<major>.<minor>`). Pull requests are checked against the last release with `gorelease` (no exported API break) and for edits to migrations that release shipped.
- README: gamify is presented as a backend for web, mobile, desktop and Telegram games, with a Login section on the providers and on writing your own `auth.Provider`.

### Upgrade notes
- Dependencies: `pressly/goose/v3` 3.28.0 → 3.30.2, which drops a requirement on `pierrec/lz4/v4` v4.1.29, a version its author retracted (it drops data after a partial read). This raises the minimum `jackc/pgx/v5` to 5.12.0, `google.golang.org/grpc` to 1.85.0 and several `golang.org/x` modules in brands' builds.
- No breaking API change. `auth/password` adds a migration, run by `password.New` only when a brand uses it.
- On Postgres, a post or void retried with a different amount now fails as it always did on TigerBeetle; a caller that relied on it passing has a bug to fix.

## [1.3.2] - 2026-11-19

### Fixed
- Console: a player's Activity table didn't show which game each row is from. It now has a Game column (and a Game fact in the row's dialog), from `app.Activity.Game`, so a source that reports several games (one feed for every game) reads right. The console UI is rebuilt.

### Upgrade notes
- No migration and no API change.

## [1.3.1] - 2026-11-16

### Fixed
- `flags`: a background reload that read before a console change but finished after it could put the old flags back on that instance until the next reload (up to `ReloadEvery`). Reloads now only replace a newer read, and each reads flags and testers as of one moment.
- `flagsadmin`: two operators editing the same flag silently overwrote each other. The edit and testers forms carry the version they were opened at; a save over a newer change is refused (409) and the operator reopens it.
- `flags`: readable errors. `ErrBadKey` says what a key may contain instead of showing a pattern; `ErrUnknownPlayer` names the IDs that aren't players (still matched with `errors.Is`). The console shows them without the `flags:` prefix.

### Added
- `flags.ErrStale`; `Service.Update` checks a non-zero `Flag.Version` against the stored one; `Service.SetTestersAt(ctx, tx, id, version, userIDs)` (`SetTesters` is `SetTestersAt` with version 0: no check).
- `admin.Field.Hidden`: a row action's field the form sends with the row's value but doesn't show (for a version check). The console UI is rebuilt.

### Upgrade notes
- No migration and no breaking change. A caller passing a `Flag` with a stale `Version` to `Update` now gets `ErrStale`; pass 0 to skip the check.

## [1.3.0] - 2026-11-16

### Added
- `flags` module: on/off feature flags operators create in the console, with a sticky percentage rollout (raising it only adds players; each flag picks its own) and per-flag testers (they get it while it is on, even at 0%; off beats testers). `flags.Register`, `Config.ReloadEvery` (default 5 s), `Service.Bool(userID, key, fallback)`, `For`, `List`, `Get`, `Create`, `Update`, `SetTesters`, `Delete`, `Applied`, `Load`, `New`; `Flag`, `GetResponse`, `TypeBool`; errors `ErrBadKey`, `ErrExists`, `ErrNotFound`, `ErrBadPercent`, `ErrBadType`, `ErrUnknownPlayer`.
- RPC `flags.get` (no payload) returns `{flags: {key: bool}}` for the connected player, every flag listed. Keys are visible to every logged-in player.
- `flags/flagsadmin`: console page "Feature flags" (new, edit, testers, delete; all audited).
- `admin.PermFlags` (`flags.edit`): owner and operator by default.

### Changed
- `cmd/gamify` registers `flags` and, with the console on, `flagsadmin`.

### Upgrade notes
- New migration, goose table `goose_flags` (tables `flags`, `flag_testers`), run by `flags.Register`. Nothing changes for brands that don't register it.
- A brand's custom roles need `flags.edit` added to change flags.

## [1.2.0] - 2026-11-11

### Added
- `app.App.Go`: run a long-lived worker with Run's context, restarted with a 1 s to 1 min backoff when it returns.
- `apptest.WithMaxConns(n)`: the test app's Postgres pool size.
- `payments` module: `Receiver` (deposit methods; one Receiver may serve several currencies and its `Run` starts once per method name) and `Sender` (withdrawal methods) registration, per-method limits with Go defaults overlaid by the console, `paymentstest` fakes. Migrations: `goose_payments`.
- `payments`: deposits. RPC `payments.deposit {currency, method, amount}` returns a `DepositInfo` `{address, invoice_id, url?, amount, expires_at?}` (amount 0: the user's open address, stored and reused); a Receiver reports payments through `Host.Received`, credited once per external ID (`ErrDepositsOff` 1041 when `DepositLimits.Off`, push `payments.updated`). Payments below the method's minimum are `ignored`; unknown addresses, wrong currency and invoice amount mismatches are `unmatched` and never credited. The reconciler finishes `crediting` rows.
- `payments`: withdrawal requests. RPC `payments.withdraw {currency, method, amount, destination, idem_key}` returns a `Withdrawal`: checks the method's `WithdrawLimits` (min, max, flat fee stored on the row, amount must exceed the fee, per-user 24 h `DailyCap`, `Off`) and the Sender's `ValidateDestination`, then holds the amount in the ledger; `approved` up to `AutoApproveUpTo`, else `requested`. A repeated `idem_key` returns the stored withdrawal. RPC `payments.cancel {id}` cancels the caller's own `requested` withdrawal and releases the hold at once. `Service.Get`. Push `payments.updated` with `withdrawal` on every change. Errors `ErrBadDestination` 1042, `ErrLimit` 1043, `ErrDailyCap` 1044, `ErrInsufficient` 1045, `ErrNotCancellable` 1046, `ErrWithdrawalsOff` 1047, `ErrNotFound` 1049. The reconciler finishes withdrawals a crash left before their hold and releases cancelled ones.
- `payments`: sending and settling withdrawals. Approved withdrawals are sent through their `Sender` (`Payout.Amount` = amount − fee) in the background right after the RPC returns, and by a loop every `Config.Tick`, one worker at a time under a `Config.Lease` (the Send/Status `ctx` ends min(Lease/10, 5 s) before the lease: Senders must honor it); `paid` posts the hold and the fee to `house`, `failed` releases it; the Sender's `Ref` and `Reason` are stored on the row. Money-safety rule: a `Send`/`Status` error or a pending answer never refunds; the row stays `sending` and `Status` is asked again after the lease (re-sent with the same `Payout.ID` only when the Sender answers `StateUnknown`), so only a definite `StateFailed` refunds. `Register` rejects a negative `Tick` or `Lease`. `paymentstest.Sender` is scripted with `SetNext`, `SetErr`, `SetStatusErr`, `SetStatus` and read with `SentPayouts` (`Receiver.DepositCalls`), all goroutine-safe.
- `payments`: reads and the Go API. RPC `payments.history {kind?, status?, before?, limit?}` returns the caller's own `{deposits, withdrawals}` newest first (limit 1..100, default 20 per kind; `before` is an ID of that kind and needs `kind`). `Service.Withdrawals` / `Deposits(ctx, Filter, before, limit)`, and `Approve`, `Reject`, `Resolve` (take the admin's tx) with `Advance` (waits for the Sender) or `AdvanceAsync` for the `After` hook: `Approve` needs a second admin above `WithdrawLimits.SecondApprovalAbove` (`ErrSameApprover` 1048); `Reject` only `requested` or `approved` rows, never `sending` (`ErrWrongStatus`, a plain Go error); `Resolve` settles a `sending` row by hand as `paid` (with Ref) or `failed` (with reason), refused with `ErrSendInProgress` while a send holds its lease; `Approve` of a method no longer registered returns `ErrUnknownMethod`. `Withdrawal.Settled`. `a.History("payments")`: one `app.Activity` per deposit (`Payout`) and withdrawal (`Amount`); its `ID` is an opaque paging cursor (pass the last one as `beforeID`), the row's own ID and kind are in `Detail`. `Service.AdvanceAsync` (the console's `After` hooks use it, so a request never waits for a Sender) and `Service.Wait` (waits for background sends: call it in tests before asserting a withdrawal's status).
- `payments/paymentsadmin`: console pages Withdrawals (approve, reject, mark paid / mark failed for a stuck send; detail with the player's credited deposits and paid withdrawals), Deposits and Methods (edit limits), as tabs on the player page. Permissions `payments.approve` (`admin.PermPayApprove`; owner, operator), `payments.resolve` (`admin.PermPayResolve`) and `payments.limits` (`admin.PermPayLimits`) (owner); a brand's custom roles need them added to see the actions. `payments.Service.Methods`.
- `ledger`: withdrawals. `CurrencyConfig.Withdrawable` (off by default) and `Ledger.Withdrawable`;
  `Withdraw(ctx, g, c, withdrawalID, userID, amount)` holds the amount (pending user -> new
  `outflow` system account; the welcome grant stays play-only, `ErrInsufficientFunds`),
  `PostWithdraw` settles it with an optional fee to `house` (transfer kind `withdraw_fee`),
  `VoidWithdraw` releases it. Keyed by game `g` and the withdrawal ID, like `Spend`, so each is safe
  to repeat and two tables never collide.
  `ErrNotWithdrawable` in a currency without the flag, `ErrWithdrawSettled` for a post after a void
  or a void after a post. New system account `outflow` and transfer kinds `withdraw` and `withdraw_fee`.
- `ledger.DepositFor(ctx, g, c, depositID, userID, amount)`: `Deposit` keyed by a game's deposit rows, so a module's deposit IDs never collide with another's or with `Deposit`'s. `payments` uses it. `Deposit` is unchanged.
- `admin.Alert` and `GET /api/alerts`: a module registers a count an operator should look at (name, title, hint, `Perm`, tone `AlertWarn`/`AlertDanger`, an optional `View` with `Filters` to link to). The dashboard lists the ones above zero under "Needs attention", and a count with a view badges it in the menu. A failing `Count` shows that alert as unavailable, never a failed page.
- `admin.Status`: a module's table on the system page (`Columns` like a view's, `Rows`), shown to roles with its `Perm`. `GET /api/system` gains `sections` and each currency's `transferable` and `withdrawable`; the system page shows both flags.
- `GET /api/views`: each view lists `audit_actions` (every action's audit name, whatever the role may run), and the audit log's action filter gains a group per view.
- `ledger.Ledger.Transferable(c)`.
- `payments`: `Service.CountWithdrawals` and `CountDeposits(ctx, Filter)`; `Filter.Statuses` (any of them) for the lists and counts. `Service.Health()`: per method since start, the Receiver's `Run` (running, restarts) and when `Received` or `Send`/`Status` last answered or failed (`MethodHealth`, in memory).
- `paymentsadmin`: dashboard alerts `pay-approve` (withdrawals waiting for an approver, to `payments.approve` holders), `pay-stuck` (approved or sending, requested more than `Config.StuckAfter` ago, default 1 h) and `pay-unmatched` (unmatched deposits within `Config.UnmatchedWithin`, default 24 h), and the system page's "Payment methods" table with each method's health. The treasury page shows "Withdrawals out", and the `outflow` account and `withdraw_fee` kind have proper labels.
- `cmd/gamify`: the sixth `CURRENCIES` field takes flags `t` (transferable) and `w`
  (withdrawable), in any order: `usdt:3:1:0:6:w`, `gems:3:1:0:0:tw`.

### Changed
- `ledger`: `SystemAccounts()` and `TransferKinds()` gain `outflow`, `withdraw` and `withdraw_fee`, so the treasury page lists them. `Entry.Game` is set for `DepositFor` and withdrawal transfers.
- `cmd/gamify`: registers `payments` and `paymentsadmin` (the console only when it is on). With `DEV_FAUCET=true` it adds a fake method `dev` (`paymentstest`): withdrawals of every withdrawable currency are auto-approved and paid at once; deposits only return an address and are never credited (nothing pays it). It moves no real money: never use it where money is real.

### Fixed
- `matchmaking`: `Finish` and `Cancel` take a slot like the matcher's steps do, so many duplicate calls for one match waiting on its row lock can no longer exhaust the Postgres pool.

### Upgrade notes
- New goose table `goose_payments`: `payments.Register` runs its migrations on start. Nothing to run by hand.
- `payments` claims platform ledger game 2 (`payments.Game`, registered as "payments"): a brand that registered game ID 2 for its own game gets a startup error; brand games belong in `FirstBrandGame..MaxGame`.
- `ledger.Init` creates the `outflow` system account for every existing currency on the next start
  (idempotent, nothing to run). Existing currencies stay non-withdrawable until you set
  `CurrencyConfig.Withdrawable` (or the `w` flag in `CURRENCIES`).
- New admin permissions `payments.approve`, `payments.resolve` and `payments.limits`: a brand's custom roles need them to see the actions. The built-in `operator` role gains `payments.approve` by default: operators can approve and reject withdrawals once `paymentsadmin` is registered.
- `payments` migration 00002 adds indexes on `(status, created_at)` of `pay_withdrawals` and `pay_deposits` for the console's alerts. It runs on start.
- Client error codes 1040-1049 are reserved for `payments` (`ErrNotFound` is 1049). Don't use them in your own games.

## [1.1.13] - 2026-11-04

### Added
- `admin.View.PageActions`: buttons on a view's page rather than on a row, on the new route
  `POST /api/views/{name}/actions/{action}`. `Action.TargetField` names the input holding the row
  it acts on (`Call.ID` and the audit target).
- `admin.Action.State`: per row, an action can be `Unavailable` (greyed out with the reason) or
  carry an `Impact` shown as a warning in its form. Rows gain `_actions`, so that key is reserved.
  It's what the console shows: `Run` still refuses what can't run.
- `admin.Action.TypeConfirm`: text the operator must type before the form can be sent.
- `admin`: `OptionLabels` on `Field`, `Column` and `Filter` name Enum and Strings values.
- `admin`: a `Strings` field type, a list of strings (`[]string` in `Call.Input`): with `Options` a
  searchable multi-select, without them free tags. As a column it shows as chips.
- `admin.Field` gains `Help`, `Placeholder`, `Group` (form sections), `OptionHelp` (a line next to
  an option, those options first) and `OptionsFrom` (an Enum whose choices come from the row, as
  `[]admin.Option`; the action must check the value).
- `admin.View.Summary`: column keys shown atop an action's form, so it's clear which row it changes.
- `restrict.Config.BlockHelp` and `BlockLabels`: what each block covers and its name in the console.
- `restrictadmin`: "Add restriction" on the page, by player ID. It refuses a player who already has
  one, because its empty form would overwrite it, and an unknown player (`restrict.ErrUnknownPlayer`).

### Changed
- `admin` UI: dialogs keep their title and buttons in view while the fields scroll. Forms of four
  or more fields, or with a list to pick from, open in a bigger two-column dialog. A long enum, or
  one with hints, is a searchable list.
- `admin` UI: closing a form with something typed asks first, in every dialog with a reason.
- `admin` UI: an action opened from a row's details returns to them when it ends.
- `admin` UI: brand view pages get the search box (the first Text filter, applied as it's typed),
  a filter menu (Enum and Bool), chips for what's applied, and CSV export of the loaded rows.
- `restrictadmin`: blocks are one searchable multi-select instead of a switch per block.

### Fixed
- `restrictadmin`: "Set restriction" opened with every block off, so saving (to change only the end
  date, say) cleared the player's blocks. It now opens with the current ones.

Upgrade notes: no migration and no breaking Go API change. In the console's HTTP API, the
`restrictions` view's `set` takes `blocks` (a list) instead of one `block_<name>` bool per block,
and its rows' `blocks` is a list instead of a comma-joined string.

## [1.1.12] - 2026-11-04

### Added
- `admin` UI: an "Accepted currencies" section on each game's page, one switch per currency. A
  switch keeps the currency's stored limits. Currencies ruled out by code (`Game.Only`,
  `Service.Off`) show as "Off in code" and can't be switched on.
- `admin` API: `PUT /api/games/{game}/currencies/{currency}` `{enabled}` (`PermLimits`, audited as
  `game.currency.set`). `GET /api/games` items gain `currencies`: `code`, `accepted`, `locked`.
- `gameconfig.Service.SetCurrency` sets whether a game accepts a currency, and
  `gameconfig.Game.CurrencyOff` reports whether code rules one out.

### Changed
- `admin` UI: the games list (cards, table and currency filter) shows only the currencies a game
  accepts, not every currency it could take.

Upgrade notes: no migration and no breaking change. This uses the existing `enabled` flag on
whole-game `game_limits` rows, so currencies already switched off stay off.

## [1.1.11] - 2026-10-31

### Added
- `admin` UI: Coolify-style list tools so long lists stay quick to scan.
  - Games: a grid of compact cards (name, status, variants, currencies, overrides, open switch) or
    a table, with search (name, variant, currency), filters (status, mode, overrides, variants,
    currency), sort and pages. Each game's limits moved to its own page, `/games/:name`, with
    currency tabs and, for games with many variants, a variant search and an "overrides only"
    switch.
  - Console users and Online now: search, a filter menu, sort, pages and filter chips.
  - Players: the search runs as you type.
  - Audit log: search over action, target and reason, actions grouped by area, console users
    picked by email (owners), a time range (presets or custom), and a click on a row's action,
    admin or target filters by it.
  - Adjustments: search over the reason, and currency, player, requester ("me") and time range
    filters; a click on a status or requester filters by it.
  - Every choice lives in the URL (shareable); the page size and grid/table choice are remembered
    per browser. The command palette (⌘K) also finds games.
- `admin` API: `GET /api/audit` takes `q` (part of the action, target or reason, any case),
  `since` and `until` (RFC 3339). `GET /api/adjustments` takes `currency`, `requested_by`, `q`
  (part of the reason), `since` and `until`.

- `ledger.TransferReader`, an optional driver interface with the semantics of TigerBeetle's
  `get_account_transfers` (`AccountFilter`, `StoredTransfer`: the amount that moved and a unique,
  increasing nanosecond timestamp). Both drivers implement it; `ledgertest` covers it on each.
- `ledger.Ledger.History` (an account's entries newest first: kind, game, operation, stage,
  signed amount, effect on the posted balance, the other side), `Totals`, `HasHistory`,
  `GameName`, and `ledger.SystemAccounts`, `ledger.TransferKinds`, `ledger.Party`,
  `ledger.ErrNoHistory`.
- `admin`: a Treasury page (`/treasury`): what players hold and have in play, house net,
  deposits, rewards and sales, a card per system account with its totals, and the chosen
  account's transfers filtered by kind and time, with a running balance and CSV export. The
  player page's Wallet tab shows the player's own ledger the same way.
- `admin` API: `GET /api/treasury`, `GET /api/treasury/{currency}/{account}` and
  `GET /api/users/{id}/wallet?currency=` (history: `kind`, `since`, `until`, `limit`, `before`).

Upgrade: the Postgres ledger driver has a migration (`00002_transfer_timestamps`): it adds
`ledger_transfers.ts`, fills it for existing transfers one row at a time (minutes on a large table;
the table is locked meanwhile, so run it in a quiet window) and adds the `ledger_clock` table. A
batch that writes transfers now also takes `ledger_clock`'s row lock for the moment before its
commit. No API change breaks: a brand's own `ledger.Driver` keeps compiling, and the console hides
history until it implements `ledger.TransferReader`. Links to `/games` still work.

## [1.1.10] - 2026-10-31

### Added
- `admin`: two column, filter and field types for brand views.
  - `admin.URL`: an http(s) link. Table cells and the detail dialog show it as a link (host and
    path) that opens in a new tab. An action input must be an absolute http(s) URL (400
    otherwise). A filter takes any text, so a brand can still accept a slug.
  - `admin.Image`: an http(s) image URL. The table shows a thumbnail; the row's dialog shows it
    large at the top, linked to full size. Image columns can't be filtered.
  - The console never puts a non-http(s) value (`javascript:`, `data:`) in an href or src.
- `admin.Column.DetailOnly`: the column shows in the row's detail dialog only, not in the table
  (long URLs, images, notes).

### Fixed
- `admin` UI: the row's detail dialog cut long text to one line ("Which Senate Swing States
  will Republicans w..."). It now shows the whole value.

Upgrade: no migration, no breaking change. Switch a link or image column from `admin.Text` to
`admin.URL` / `admin.Image` (its filter's type too) to get the new look.

## [1.1.9] - 2026-10-31

### Fixed
- `admin` UI: `json` columns of brand views (and the `detail` of player activity) were shown as one
  truncated line of raw JSON. A table cell now shows the top-level fields as key/value chips
  ("+N" for the rest); the row's dialog shows each json column full width as readable fields
  (nested objects fold, lists of records as a small table, dates in local time, Yes/No for
  booleans) with a Raw view and Copy. Activity rows open a detail dialog. Long values in detail
  dialogs wrap instead of being cut. No API or Go change.

## [1.1.8] - 2026-10-31

### Added
- `auth`: `Users.Stats` (players in all, signed up and logged in within 24 h / 7 d / 30 d) and
  `Users.Signups(ctx, days)` (sign-ups per UTC day, zeros included, at most `MaxSignupDays`).
- `admin` API, all read-only and behind `view`:
  - `GET /api/dashboard` also returns `players` (`auth.Stats`), `signups` (per day, `?days=`,
    default 30, 1..366), `adjustments` (count per status) and `games` (`total`, `enabled`).
    Existing fields are unchanged.
  - `GET /api/online`: connected players, newest account first (`?limit=`, default 100, at most
    500), with `total` online and their open `connections`.
  - `GET /api/system`: the console's status page. Dependencies' health with latency, gamify's
    version, Go and process stats, the Postgres pool, currencies (decimals, min amount, approval
    threshold), registered RPCs, activity sources, each role's permissions and console settings.
    Nothing secret: no keys, tokens or addresses.
  - `GET /api/users` and `GET /api/users/{id}` carry each player's open `connections` (`null` when
    the transport can't say, so the list still loads while it is down).
- `admin` UI, redesigned:
  - A new shell: collapsible sidebar (remembered), a top bar with the live online count and a
    theme toggle, a drawer on narrow screens, and a command palette (`⌘K` / `Ctrl+K` or `/`) that
    jumps to any page or player by ID, name, username or Telegram ID.
  - Dashboard: KPI cards (online, players, new today, active, waiting approval, games on), a
    sign-ups chart (7/30/90 days), treasury per currency, recent console activity, system health.
  - New pages: **Online now** (connected players, refreshed every 10 s) and **System** (health,
    build, process, DB pool, currencies, RPCs by namespace, roles × permissions matrix).
  - Players: avatars and online status. Player page: a profile card with presence and balances,
    and a **Console history** tab (every audit entry on the player).
  - CSV export of the loaded rows on players, online, adjustments and the audit log; relative
    times everywhere (exact time on hover).

### Upgrade notes
- No migration. The new queries read existing tables. Rebuild nothing; the embedded
  `admin/ui/dist` has the new UI.

## [1.1.7] - 2026-10-31

### Added
- `realtime`: `Router.CheckData`, an optional guard that runs after `Check` with the request's
  payload too.
- `restrict`: a `Config.Blocks` entry can be `method?field=value`: it matches only calls whose JSON
  payload has that top-level field equal to value (a string, or a number or bool as written), so one
  block can cover one game of a method games share (`"duel.create?game=chess"`). A call without the
  field doesn't match: require the field on such a method. `Service.CheckCall` is the guard
  `Register` now installs (on `Router.CheckData`); `Service.Check` (no payload) counts a field entry
  as matching. A malformed entry is refused by `New`. Plain entries are unchanged.

## [1.1.6] - 2026-10-31

### Fixed
- `admin` UI: brand views (`Admin.View`) were served by the API but never drawn, so no brand page
  (and no restrictions editor) could be opened. The console now builds them from `GET /api/views`:
  a sidebar section per `Group` between Operations and Admin, a page per view at `/views/<name>`
  (typed columns, filters in the URL, keyset "Load more", a detail dialog when the view has `Get`),
  actions as forms (fields by type, prefilled from the row's columns of the same key; the reason
  when `Reason`; the `Confirm` text), and a player-page tab for each view with a `UserFilter`
  (e.g. `restrictadmin`'s Restrictions). No API or Go change; rebuild nothing, the embedded
  `admin/ui/dist` carries it.

## [1.1.5] - 2026-10-31

### Added
- `config`: optional RPC routing by namespace, for brands that deploy parts apart (e.g. single-instance
  game rooms next to scaled app instances). `centrifugo.rpc_namespaces` lists every RPC namespace the
  app serves (a method's part before `.`, the platform's included); `centrifugo.proxies`
  (`name`, `endpoint`, `namespaces`) sends some of them to another endpoint, with `proxy_timeout`.
  `gamify-config` then writes `rpc.namespace_boundary: "."`, `rpc.namespaces` and `proxies`.
  Unset (the default) is unchanged: every RPC goes to `proxy_endpoint`. Centrifugo refuses a method
  whose namespace isn't listed, so keep the list complete (a brand test over `Router.Methods()`).

## [1.1.4] - 2026-10-31

### Fixed
- `fairness`: `Service.Next` creates a player's missing seed pairs in the bet's own transaction.
  It took a second pool connection while holding the transaction's, so as many first bets at once
  as the pool has connections (players without pairs, e.g. a launch spike) deadlocked every bet
  until the requests timed out. Regression test `TestFirstBetsDontStarvePool`. No API change.

## [1.1.3] - 2026-10-31

### Added
- `app`: `App.OnLogin(f)`, a hook every successful login runs (after `LoginCheck`, before the token
  is sent) with `auth.Login` (`Created` on a first login) and the verified `auth.Identity` (its
  `Meta`, e.g. Telegram's `start_param`): referral attribution, welcome flows, analytics. Its error
  is logged; the login goes on.

## [1.1.2] - 2026-10-31

### Added
- `restrict`: new opt-in module for per-player restrictions set by operators.
  `restrict.Register(ctx, app, restrict.Config{Blocks: …})` adds the `user_restrictions` table
  (goose table `goose_restrict`), the login check, the RPC check and a reload loop
  (`Config.ReloadEvery`, default 5 s). A suspended player can't log in (403
  `{"error":"this account is suspended"}`) and every RPC is refused (1108); a block refuses the RPC
  methods of one group the brand names in `Config.Blocks` (1108), so the player can still finish
  what is in play. Each lasts until lifted or until a time. `Service.Set` writes in the caller's
  transaction, `Applied` makes it take effect at once and drops a suspended player's connections.
- `restrict/restrictadmin`: the console's Restrictions page (also a tab on the player page) with
  "Set restriction" and "Lift" actions, behind the new permission `restrict.set`
  (`admin.PermRestrict`: owner, operator, support).
- `app`: `App.LoginCheck(f)`, a check every login runs once the user is known; an error refuses the
  login with 403 (a `*realtime.ClientError`'s message as `{"error": …}`).
- `Router.Check` keeps working as before; `restrict.Register` runs after any check the brand set.

### Upgrade notes
- New migration in the opt-in `restrict` module only (runs when a brand registers it).
- Support console users gain `restrict.set`.

## [1.1.1] - 2026-10-31

### Added
- `config`: `centrifugo.namespaces` lists the brand's own channel namespaces (`name`, `presence`,
  `subscribe`), which `gamify-config` adds to the platform's `user`, `online` and `feed`. Until now a
  game could only publish to the platform's namespaces: Centrifugo refused any other channel
  (`102 unknown channel`). Names are letters, digits, `-` and `_`; a platform name or a duplicate is
  refused. No change for configs without the key.
- `realtime`: `Broadcast(ctx, transport, channels, data)` sends one message to many channels (a
  match's tick to every player): in one call when the transport implements the new optional
  `Broadcaster` interface, else one `Publish` per channel. A failed channel doesn't stop the
  others; the error names it. The Centrifugo driver implements `Broadcaster` (its `Broadcast` API).
  No change for existing `Transport` implementations.

## [1.1.0] - 2026-10-22

### Added
- `ledger`: `FeeOf(pot, bp)`, `SettlePotFee` and `SettlePoolFee` (the house's cut set per pot, 0..10_000
  basis points; `SettlePot`/`SettlePool` are the `FeeBP` case, transfer IDs unchanged), and
  `RewardPrize(ctx, game, currency, claimID, userID, amount)`, a prize from the rewards account in
  its own transfer-ID namespace.
- `app`: `App.Loop(every, f)`, a periodic job `Run` ticks until it ends (like the reconcile ticker).
- `apptest`: `Transport.SetOnline(ids...)` sets who `Online` reports (default nobody).
- `party`: new opt-in module: parties with a leader, closed-party join requests, chat/data messages
  and `Lock`/`Unlock` for other modules. `party.Register(ctx, app, party.Config{})` adds the
  `party.*` RPCs and the `Service` (`Get`, `Of`, `OnChange`). Config: `PartiesPerUser`, `MaxSize`,
  `MessageBytes`, `MessagesPerSec`. Client errors 1020-1026.
- `matchmaking`: new opt-in module, started: its tables, `Register(ctx, app, parties, Config{})`,
  `Service.Queue(QueueConfig)` (validated queue with defaults; `Queue.Config()`), the `Team`,
  `Ticket`, `Match`, `Player`, `Result` types, `Forever`, client errors 1030-1036 (1036 `ErrClosed`,
  "match closed"), and the OpenSkill
  `Rating`/`DefaultRating`/`Ordinal`. The ledger game ID `matchmaking.Game = 1` is claimed by `Register`.
  A queue needs 2+ teams unless FFA, a non-empty stake list per currency, `NumberRule.Every > 0`,
  and non-negative `FillAfter`/`MatchTimeout`/`MaxWait` (`Forever` allowed). The matcher (internal)
  fills teams anchor first, then larger parties first, oldest first among equal sizes, and falls
  back to a bounded search when that greedy fill misses a feasible packing.
- `matchmaking`: tickets and RPCs. `match.queue {queue, currency, stake, properties, numbers, idem_key}`
  returns a `QueueResult` (exactly one of `Ticket`, `MatchID`, `Removed`); `match.cancel {}`;
  `match.status {}` returns `{ticket, matches}` (the caller's non-final matches); `rating.get {key}`
  returns `{mu, sigma, ordinal, matches}`, and `Service.Rating(ctx, userID, key)` is the Go side.
  A queue call must carry every configured `Numbers` key and every declared `Properties` key and
  nothing else (`gameconfig.ErrInvalid`); `Stakes`/`Game.Check` limits apply (`ErrInvalid`,
  `ErrUnavailable`). The caller queues alone unless they lead a party of 2+ (then the whole party
  queues; with `PartiesPerUser` > 1 the oldest such party they lead), a mere member gets
  `party.ErrNotLeader`, a party larger than every team (FFA: 1) `ErrPartyTooBig`. Unless
  `Concurrent`, a user in a non-final match of the queue gets `ErrBusy`. `idem_key` (required, at
  most 64 bytes) replays the stored outcome even after the ticket is gone and whatever the payload.
  Pushes: `{"type":"match.ticket","ticket"}` and `{"type":"match.ticket_removed","reason"}`
  (`cancelled`, `party_changed`; a party change of any kind removes its ticket, and if that fails
  the next matcher pass removes a ticket whose party is gone or has another leader or members). `Ticket`, `Match`,
  `Player` and `Result` have JSON tags; `Ticket.Server` (set by `QueueConfig.Prepare`, which gets a
  copy of the ticket and only its `Server` is kept) is never sent to clients.
- `matchmaking`: formation. Every `Config.Tick` (`Service.MatchNow(ctx)` runs one pass; one instance
  per queue at a time) drops tickets older than `MaxWait` (`expired`) and, unless `AllowOffline`,
  tickets with a user not in `Realtime.Online` (`offline`), then forms matches (`forming`, deadline
  `MatchTimeout`, players in team then user order, `EntryID` = pot entry ID, ratings snapshotted).
  Staked: every stake is held (`HoldPot`, game `matchmaking.Game`); a refused hold refunds everyone,
  cancels the match (`insufficient_funds`), removes the short users' tickets (`match.ticket_removed`
  `insufficient_funds`) and re-queues the others with their original queue time (`match.ticket`);
  a user who queued again meanwhile keeps that ticket and the old one is removed (`match.ticket_removed`
  `already_queued`).
  Then `QueueConfig.OnMatch` (must be idempotent: it may run again; an error cancels and refunds,
  reason `on_match`, push `{"type":"match.cancelled","match","reason"}`), then `running` and
  `{"type":"match.found","match"}` to every player. A ledger outage leaves the match `forming`;
  the reconcile pass (`Service.Reconcile`) finishes `forming` and `cancelling` matches. A
  `match.queue` replay of a matched ticket returns `{match_id}`. `Service.Get(ctx, id)` returns a
  match (`ErrNotFound`).
- `matchmaking`: `Service.Create(ctx, NewMatch{Queue, Teams, Currency, Stake, Ref})` builds a match without
  tickets (tournament rounds, "challenge a friend") through the same pipeline: stakes held, `OnMatch`,
  running, `match.found`. Teams and stake are validated like a ticket; players need not be online. `Ref`
  (not empty, not `ticket:`-prefixed) makes it idempotent per queue: a repeat returns the existing match.
  A refused hold cancels and refunds it and returns `ledger.ErrInsufficientFunds` (nobody is re-queued);
  `ErrBusy` if the queue is not `Concurrent` and a player is in an open match of it.
- `matchmaking`: results, cancel, ratings, timeouts. `Service.Finish(ctx, id, Result)` (ranks per
  team, one per team, each >= 1) computes the payouts once and stores them with the result
  (`finishing`); settling and every retry pay exactly those, never re-reading the queue config.
  Staked: the pot (stake x players) less the fee (`FeeOf(pot, FeeBP)`, 0 with `NoFee`) goes to the
  best rank's players in equal shares, the remainder one unit each in `EntryID` order, or to
  `QueueConfig.Payout`'s winners (players of the match, adding up to the pot less the fee); an all-equal result in a
  `DrawRefund` queue refunds instead. A payout with no winner or more than `ledger.MaxPotWinners`
  is refused before anything is stored. Then `SettlePotFee`, and in the transaction that marks the
  match `settled`, ranked ratings (from `mm_ratings` as they are at settlement, not the formation
  snapshot) with `matches + 1`. After commit, push
  `{"type":"match.finished","match","payouts":[{user_id,amount}],"ratings":{user_id:{mu,sigma,ordinal}}}`
  (once), then `OnFinish` outside any transaction: at least once (an error or crash makes the
  reconcile pass call it again until it returns nil), must be idempotent, may Finish, Cancel or
  create other matches. The same result again is a no-op, a different one `ErrResultConflict`, a
  cancelled match `ErrClosed`. `Service.Cancel(ctx, id, reason)` refunds a forming or running match
  (`match.cancelled` with the reason); a finishing or settled match is `ErrClosed` (the result
  stands). `Service.Report(ctx, tx, id, Result)` and `Service.MarkCancel(ctx, tx, id, reason)` only
  record, in the caller's transaction (admin actions); the reconcile pass moves the money, settles
  `finishing` matches and cancels forming and running matches past their `MatchTimeout` deadline
  (reason `timeout`). `QueueConfig.FeeBP` must be below 10000.
- `matchmaking`: history, metrics, admin. `Register` adds the activity source `"matchmaking"`: one
  `app.Activity` per player of every staked match that ended (`settled` or `cancelled`; free matches
  are not listed), amount = stake, payout = what the player won, detail
  `{"queue","result":"won|lost|refunded|cancelled"}`. Metrics: `gamify_matchmaking_tickets{queue}`
  (gauge, updated every tick), `gamify_matchmaking_wait_seconds{queue}` (histogram, per ticket when its
  match forms) and `gamify_matchmaking_matches_total{queue,outcome}` (`formed`, `settled`,
  `cancelled`, counted once by the instance that made the transition). New Go reads for admin pages:
  `Service.Matches(ctx, MatchFilter, before, limit)`, `Service.QueueStats(ctx)`,
  `Service.Ratings(ctx, userID, before, limit)`. New package `matchmaking/matchmakingadmin`:
  `Register(adm, s)` adds the views `mm-matches` (actions `cancel`, `report` with ranks like `2,1`; the
  reconcile pass moves the money; reporting a forming match is a 409), `mm-queues` and `mm-ratings`.
- `matchmaking`: the transactions that hold a match row while calling the ledger (holds, refunds,
  settlement) take one of `max(1, pool MaxConns/2)` slots, so concurrent `Finish`/`Cancel`/`Create`
  calls can't take every pool connection and leave none for the Postgres ledger.
- `apptest`: `TEST_DATABASE_URL` may carry pgxpool settings (`pool_max_conns=4`).
- `party`: `OnChange` hooks (and the change pushes) run on a context that the RPC's caller hanging
  up does not cancel. Repeating `party.join` on a closed party keeps the one pending request and
  pushes `party.request` to the leader once. `party.get` answers anyone with the party ID.
- `party`: `Service.List(ctx, userID, before, limit)`, `Service.Disband(ctx, tx, id)` (deletes the
  party in the caller's transaction, a locked one too, and returns it) and `Service.Disbanded(ctx, p)`
  (after the commit: members get `"left":true`, `OnChange` hooks get no members). New package
  `party/partyadmin`: `Register(adm, p)` adds the view `parties` with the action `disband`.
- `admin`: built-in permissions `matchmaking.cancel`, `matchmaking.report` and `party.disband`
  (`PermMatchCancel`, `PermMatchReport`, `PermPartyDisband`), held by operators and owners.
  `Action.After(ctx, call, before, after)` runs once the action's transaction has committed (on a
  context that outlives the request). `Call.Reason` is the action's trimmed reason; actions return
  `admin.BadInput` (400), `admin.Conflict` (409) or `admin.ErrNotFound` (404, also wrapped) for
  operator mistakes instead of a logged 500.

### Upgrade
- `party`: new goose table `goose_party` (migrations run in `party.Register`); nothing changes unless you register it.
- `matchmaking`: new goose table `goose_matchmaking` (migrations run in `matchmaking.Register`, which also
  registers platform ledger game 1); nothing changes unless you register it.
- `admin`: operators and owners now also hold `matchmaking.cancel`, `matchmaking.report` and `party.disband`
  (they show in `/api/me` permissions); they only matter if you register `matchmakingadmin` or `partyadmin`.

## [1.0.0] - 2026-10-22

First public version, extracted from the casino's core and made game-neutral: the platform ships
no game and holds no game logic; every game, casino or not, brings its own rules.

### Added
- `admin`: new opt-in module, started: its tables (`admin_users`, `admin_sessions`,
  `admin_audit`, `admin_adjustments`), roles and permissions (`Role`, `Perm`, `Role.Can`,
  `Role.Valid`), `Config` and `Brand` types, argon2id passwords, TOTP (RFC 6238), and
  `CreateUser(ctx, pool, email, role)` (returns a one-time random password).
- `admin`: `Register(ctx, app, Config)` serves the console on its own listener (`Config.Addr`,
  through `App.Serve`; `Config.Origin` and a 32-byte `Config.TOTPKey` required): password + TOTP
  login (enrolment on first login), optional Telegram Login Widget login, lockout (at most 5
  failed logins per email or Telegram ID in any 15 minutes, then 429 `locked`) and at most 4
  login attempts in flight per process (then 429 `busy`, `Retry-After: 1`), cookie sessions (idle 30 min, absolute 12 h), CSRF (`X-Admin` header
  and `Origin`), `AllowIPs`, an audit row for every login, enrolment, logout and `CreateUser`;
  routes `/api/login`, `/api/login/telegram`, `/api/totp/enrol`, `/api/logout`, `/api/me`,
  `/api/brand/logo`. `Admin.Handler` for tests.
- `admin`: read endpoints for `view` roles: `GET /api/dashboard`, `/api/users` (+ `/{id}`,
  `/{id}/activity`, `/{id}/seeds`), `/api/games`, `/api/audit`, `/api/adjustments`. Lists page with
  `?limit=` (default 50, max 100) and `?before=` and answer `{"items", "next"}`.
- `admin`: write endpoints, all audited in the change's transaction: `PUT /api/games/{game}`,
  `PUT`/`DELETE /api/games/{game}/limits/{currency}/{variant}` (`_` = whole game; reloads the
  config and publishes it on `feed:config`), `DELETE /api/users/{id}/identities/{provider}` and
  `POST /api/users/{id}/disconnect` (both need a `reason`), console users (`GET`/`POST
  /api/admins`, `PATCH /api/admins/{id}`: role, disable, reset TOTP, reset password; kills their
  sessions; the last enabled owner stays) and `POST /api/me/password`. A write that changes
  nothing writes no audit row.
- `admin`: balance adjustments, the console's only way to move money: `POST /api/adjustments`
  (`adjust`; `{user_id, currency, amount, reason, idempotency_key}`, amount in minor units, < 0
  debits; a replay of the key returns the stored row, with different fields 409
  `idempotency_conflict`), and `POST /api/adjustments/{id}/approve` / `reject` (`approve`; not
  the requester's own, 403 `own_adjustment`; reject needs a `reason`). Above
  `Config.ApproveAbove[currency]` an adjustment waits for approval, otherwise it is applied with
  `Ledger.Adjust` straight away and marked `done`, or `failed` when the ledger refuses a debit
  beyond the balance. A reconciler (`App.Reconcile`) re-applies `approved` rows older than 10 s.
  Audited as `adjust.request`, `adjust.approve`, `adjust.reject`. `Register` refuses a negative
  `ApproveAbove` threshold.
- `admin`: brand views. `Admin.View(admin.View{…})` describes a page in Go (columns, filters,
  keyset `List`, optional `Get`, actions with typed inputs; types `Text`, `Int`, `Decimal`,
  `Money`, `Bool`, `Time`, `Enum`, `UserID`, `JSON`) and the console draws it; call it after
  `Register` and before `App.Run`. Routes `GET /api/views` (`{"items": [...]}`), `GET
  /api/views/{name}` (filters, `?before=`, `?limit=`), `GET /api/views/{name}/{id}` and `POST
  /api/views/{name}/{id}/actions/{action}` (`{reason, input}`; runs in a transaction with an
  audit row `view.<view>.<action>`, target `<view>:<id>`; an error or panic rolls back, 500
  `action_failed`). Integers beyond ±2^53 in integer columns are sent as JSON strings.
- `admin`: `Config.Perms map[Perm][]Role`, brand permissions for views and actions; owners hold
  every permission and `/api/me` lists the ones the role holds. `Register` refuses an empty key,
  a built-in name or an unknown role. `Role.Can` still answers built-ins only.
- `admin`: the console UI (React, Refine, shadcn; built into `admin/ui/dist` and embedded, so
  brands need no Node): sign-in with TOTP and first-login enrolment (QR), the shell (grouped
  sidebar, account menu), light, dark and system themes, `Brand.Accent` as its accent. Every
  non-`/api` path serves the app (client-side routes); unknown `/api` paths answer a JSON 404
  `not_found`. `Config.UI` replaces it whole and gets the same routing. Pages: dashboard
  (players online, system balances per currency), players and the player page (profile, linked
  identities with unlink, wallet and adjustments, activity per game, seed pairs, disconnect), games
  (on/off, per-currency limits with caps and overrides, edit/clear), adjustments (request with a
  confirmation step, approve/reject; the sidebar counts those waiting), audit log (filters,
  before/after view), console users (create, role, disable, reset TOTP or password), account
  (password change). Amounts are typed as decimal text and parsed exactly; anything else
  (`1.005` with 2 decimals, `1e3`, `-0`, spaces, grouping) is refused, never rounded.
- `admin`: `/api/me` currencies carry `approve_above` (`Config.ApproveAbove`, `null` = never
  waits), so the console says before sending whether an adjustment needs approval.
- `admin`: `ErrEmailTaken`, returned (wrapped) by `CreateUser` for an email in use; it was a
  plain error before, so match it with `errors.Is`.
- `ledger`: `Ledger.Decimals(c)` (a currency's display decimals).
- `fairness`: `Service.PairsOf` (a user's seed pairs for the admin; seeds only once revealed).
- `auth`: `Users.UnlinkTx` (`Unlink` inside the caller's transaction) and `Users.Identities`
  (a user's linked logins with link time).
- `gameconfig`: transactional writes for the admin (`SetGame`, `SetLimit`, `DeleteLimit` take a
  `pgx.Tx` and refuse overrides above the code caps) and `Overrides` (cached view). Writes don't
  reload the cache: call `Load` after commit.
- `app`: `App.Serve` for extra listeners; `App.History` registry of games' activity history
  (`app.Activity`, `app.HistorySource`, `App.HistorySources`); a game without money leaves amount
  and payout 0 and puts its own fields in `Detail`.
- `app`: wiring (migrations, ledger init, login, health, core RPCs `wallet.*`, `games.config`,
  `auth.link`, reconcile loop) on `net/http` (`App.HTTP` is a `*http.ServeMux`).
- `auth`: login through `auth.Provider` drivers; users with linked identities (one per
  provider); `Users.Unlink` for admins. Drivers: `auth/telegram` (Mini App initData),
  `auth/custom` (brand-signed HS256 JWT with `aud` and a lifetime cap).
- `fairness`: opt-in module (`fairness.Register`) with `seed.info` / `seed.rotate`.
- `ledger`: TigerBeetle and Postgres drivers with one conformance suite; game IDs checked
  (`1..MaxGame`) and claimed with `RegisterGame`; brands' games from `FirstBrandGame`.
- `config` + `config/drivers`: infra from `gamify.yaml` (secrets as `${VAR}`), Centrifugo's
  `config.json` generated by `cmd/gamify-config`.
- `docs/writing-a-game.md` for brands' own games: casino rounds, matches with pots, shops,
  gifts and endless runners. `cmd/gamify` is a sample brand without games.
- `apptest`: a real App for brands' game tests (fresh database per test, in-memory transport,
  `User`, `Fund`, `Call`, `Pushes`, `ReconcileNow`); `App.RunReconcile`.
- Local stack: `docker-compose.yml`, `make up`.
- `ledger`: `Ledger.Adjust` credits or debits a user from/to the currency's new adjust account
  (transfer ID from the adjustment row, so a retry moves money once; a debit can't overdraw);
  `Ledger.SystemBalances` reads every system account of a currency; `CurrencyConfig.Decimals`
  (display only, 0 = whole units); `ErrAlreadyFailed`. `cmd/gamify` reads `CURRENCIES` as
  `code:ledger:minamount[:welcome[:decimals[:transferable]]]` (decimals ≤ 18, transferable `t`
  or omitted).
- `cmd/gamify` (the sample): opt-in admin console via env `ADMIN_ADDR`, `ADMIN_ORIGIN`, `ADMIN_TOTP_KEY` (64 hex chars), `ADMIN_ALLOW_IPS`, `ADMIN_APPROVE_ABOVE` (`usd:10000,…`; `TG_BOT_TOKEN` also enables Telegram console login), and `gamify admin add-user <email> <role>` to create console users. Compose publishes the console on `127.0.0.1:8081` only.

- `ledger`: money calls in neutral terms: `SettleInstant`, `Hold`, `HoldExtra`, `SettleHeld`,
  `SettleHolds` take an operation ID and an amount; `CurrencyConfig.MinAmount` and
  `Ledger.MinAmount` (smallest real-money amount a game may charge). A `ledger.Game` is an ID space
  for one table of operation IDs.
- `ledger`: `Ledger.Spend` (user pays the brand: a shop item, an extra life) into a new `sales`
  system account per currency; the welcome grant may be spent.
- `ledger`: `Ledger.Transfer` (user to user: gifts, trades), only in a currency with
  `CurrencyConfig.Transferable` (else `ErrNotTransferable`); the sender's welcome grant stays
  play-only.
- `ledger`: `MaxPotWinners` (247): `SettlePot` refuses more winners with `ErrTooManyWinners`
  before moving anything (more would overflow a transfer ID's leg).
- `gameconfig`: limits in neutral terms: `Limits{Enabled, MinAmount, MaxAmount, MaxPayout}`
  (JSON `min_amount`, `max_amount`, also in `games.config` and the admin API), `Game.MaxAmount`,
  `Game.Check`; `ErrInvalid` reads "invalid amount". A game that never charges money only uses
  the on/off switch.

### Changed
- `ledger`: a retried failed transfer now returns `ledger.ErrAlreadyFailed` (was an untyped error).

### Upgrade notes
- `admin` has its own migrations (`admin.Migrations`, goose table `goose_admin`). They run only
  when a brand uses the module (`admin.CreateUser` now, `admin.Register` later); brands that
  don't import it get no new tables.
- `ledger.Init` creates two new system accounts per currency (adjust, kind 9; sales, kind 10) on
  start; nothing to run by hand.
