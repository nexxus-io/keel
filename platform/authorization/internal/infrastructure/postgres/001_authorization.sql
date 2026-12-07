CREATE TABLE "authorization".roles (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 180),
    scope_kind text NOT NULL CHECK (scope_kind IN ('self','organization','subtree','custom','all')),
    scope_descendants boolean NOT NULL DEFAULT false,
    enabled boolean NOT NULL DEFAULT true,
    built_in boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (scope_kind = 'custom' OR NOT scope_descendants)
);
CREATE UNIQUE INDEX authorization_roles_name ON "authorization".roles(lower(name));

CREATE TABLE "authorization".role_permissions (
    role_id uuid NOT NULL REFERENCES "authorization".roles(id) ON DELETE CASCADE,
    permission text NOT NULL CHECK (char_length(permission) BETWEEN 1 AND 128),
    PRIMARY KEY (role_id, permission)
);
CREATE TABLE "authorization".role_scope_organizations (
    role_id uuid NOT NULL REFERENCES "authorization".roles(id) ON DELETE CASCADE,
    organization_id uuid NOT NULL,
    PRIMARY KEY (role_id, organization_id)
);

-- This is an internal relation only; assignment lifecycle and authorization
-- are not implemented yet. Foreign keys prevent deleting assigned roles.
CREATE TABLE "authorization".role_assignments (
    role_id uuid NOT NULL REFERENCES "authorization".roles(id) ON DELETE RESTRICT,
    account_id uuid NOT NULL,
    PRIMARY KEY (role_id, account_id)
);
