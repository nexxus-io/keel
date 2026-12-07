CREATE TABLE "authorization".assignment_versions (
    account_id uuid PRIMARY KEY,
    version bigint NOT NULL CHECK (version >= 1)
);
-- Preserve any assignments created by earlier development snapshots.
INSERT INTO "authorization".assignment_versions(account_id,version)
SELECT DISTINCT account_id,1 FROM "authorization".role_assignments;
