CREATE TABLE "authorization".resource_transactions (
    id uuid PRIMARY KEY,
    participant text NOT NULL,
    participant_id uuid NOT NULL,
    decision text NOT NULL DEFAULT 'pending' CHECK (decision IN ('pending', 'commit')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX resource_transactions_pending ON "authorization".resource_transactions(participant, created_at);
