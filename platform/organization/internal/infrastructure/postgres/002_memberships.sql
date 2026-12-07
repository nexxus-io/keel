CREATE TABLE organization.membership_sets (
    account_id uuid PRIMARY KEY,
    version bigint NOT NULL CHECK (version >= 1)
);
CREATE TABLE organization.memberships (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES organization.membership_sets(account_id),
    organization_id uuid NOT NULL REFERENCES organization.units(id),
    is_primary boolean NOT NULL DEFAULT false,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at timestamptz,
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE UNIQUE INDEX organization_memberships_active ON organization.memberships(account_id,organization_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX organization_memberships_primary ON organization.memberships(account_id) WHERE ended_at IS NULL AND is_primary;
CREATE INDEX organization_memberships_organization ON organization.memberships(organization_id,account_id) WHERE ended_at IS NULL;
