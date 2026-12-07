CREATE TABLE audit.events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id uuid NOT NULL,
    action text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 128),
    target_kind text NOT NULL CHECK (char_length(target_kind) BETWEEN 1 AND 64),
    target_id text NOT NULL CHECK (octet_length(target_id) BETWEEN 1 AND 200),
    occurred_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
CREATE INDEX audit_events_occurred ON audit.events (occurred_at DESC, id DESC);
CREATE INDEX audit_events_actor ON audit.events (actor_id, occurred_at DESC);
