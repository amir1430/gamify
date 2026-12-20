-- +goose Up
CREATE TABLE password_accounts (
  id           bigserial PRIMARY KEY,
  email        text NOT NULL UNIQUE, -- trimmed, lowercased
  hash         text NOT NULL,        -- argon2id PHC string
  verified_at  timestamptz,
  fails        int NOT NULL DEFAULT 0, -- wrong passwords since the last success or lockout
  locked_until timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);

-- Email verification and password reset tokens: only their SHA-256 is stored, one per account
-- and kind (a new one replaces the old), used once.
CREATE TABLE password_tokens (
  hash       bytea PRIMARY KEY,
  account_id bigint NOT NULL REFERENCES password_accounts (id) ON DELETE CASCADE,
  kind       text NOT NULL CHECK (kind IN ('verify', 'reset')),
  expires_at timestamptz NOT NULL,
  UNIQUE (account_id, kind)
);

-- +goose Down
DROP TABLE password_tokens;
DROP TABLE password_accounts;
