CREATE TABLE organization.units (
    id uuid PRIMARY KEY,
    parent_id uuid REFERENCES organization.units(id),
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    kind text NOT NULL CHECK (kind IN ('company', 'department', 'team')),
    description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    archived boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (parent_id IS NULL OR parent_id <> id),
    CHECK (parent_id IS NOT NULL OR kind = 'company')
);
CREATE UNIQUE INDEX organization_units_single_root ON organization.units ((true)) WHERE parent_id IS NULL AND NOT archived;
CREATE UNIQUE INDEX organization_units_sibling_name ON organization.units (parent_id, lower(name)) WHERE parent_id IS NOT NULL AND NOT archived;
CREATE INDEX organization_units_parent ON organization.units (parent_id) WHERE NOT archived;
INSERT INTO organization.units(id, parent_id, name, kind)
VALUES ('00000000-0000-4000-8000-000000000001', NULL, '组织', 'company');
