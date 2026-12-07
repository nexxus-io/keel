-- Batch expiry cleanup needs a stable oldest-first order without scanning every session.
CREATE INDEX identity_sessions_expiry ON identity.sessions (expires_at, id);
