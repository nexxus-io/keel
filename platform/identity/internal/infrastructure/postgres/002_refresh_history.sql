-- Retain only token digests, never plaintext. Session expiry bounds validity;
-- removing an expired session cascades to its history.
CREATE TABLE identity.used_refresh_tokens (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    session_id text NOT NULL REFERENCES identity.sessions(id) ON DELETE CASCADE,
    used_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX identity_used_refresh_tokens_session ON identity.used_refresh_tokens (session_id);
