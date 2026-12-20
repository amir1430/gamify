-- name: CreateAccount :one
-- No row: the email is taken.
INSERT INTO password_accounts (email, hash) VALUES ($1, $2)
ON CONFLICT (email) DO NOTHING
RETURNING id;

-- name: GetAccount :one
SELECT id, hash, verified_at, locked_until FROM password_accounts WHERE email = $1;

-- name: LoginFailed :exec
-- The max-th wrong password in a row locks the account until locked_until and starts counting again.
UPDATE password_accounts SET
  fails = CASE WHEN fails + 1 >= @max::int THEN 0 ELSE fails + 1 END,
  locked_until = CASE WHEN fails + 1 >= @max::int THEN @locked_until::timestamptz ELSE locked_until END
WHERE id = @id;

-- name: LoginOK :exec
UPDATE password_accounts SET fails = 0, locked_until = NULL WHERE id = $1 AND (fails <> 0 OR locked_until IS NOT NULL);

-- name: PutToken :exec
INSERT INTO password_tokens (hash, account_id, kind, expires_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (account_id, kind) DO UPDATE SET hash = excluded.hash, expires_at = excluded.expires_at;

-- name: TakeToken :one
-- Used once: a valid token is deleted as it's read.
DELETE FROM password_tokens WHERE hash = @hash AND kind = @kind AND expires_at > @now::timestamptz
RETURNING account_id;

-- name: MarkVerified :exec
UPDATE password_accounts SET verified_at = COALESCE(verified_at, now()) WHERE id = $1;

-- name: SetPassword :exec
-- A reset proves the email too, and lifts a lockout.
UPDATE password_accounts SET hash = $2, fails = 0, locked_until = NULL, verified_at = COALESCE(verified_at, now())
WHERE id = $1;
