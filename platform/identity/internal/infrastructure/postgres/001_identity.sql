CREATE SCHEMA IF NOT EXISTS identity;
CREATE TABLE IF NOT EXISTS identity.accounts (
    id uuid PRIMARY KEY,
    login text NOT NULL,
    password_hash text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    super_admin boolean NOT NULL DEFAULT false,
    must_change_password boolean NOT NULL DEFAULT false,
    failed_attempts integer NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
    locked_until timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version >= 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS identity_accounts_login ON identity.accounts (lower(login));
CREATE TABLE IF NOT EXISTS identity.sessions (
    id text PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES identity.accounts(id),
    account_version bigint NOT NULL,
    refresh_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS identity_sessions_account ON identity.sessions (account_id);
