// Package postgres persists authorization roles. No management API is exposed.
package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/migrate"
	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	"github.com/nexxus-io/keel/platform/internal/pglocks"
)

//go:embed 001_authorization.sql
var initialMigration string

//go:embed 002_assignment_versions.sql
var assignmentMigration string

//go:embed 003_resource_transactions.sql
var resourceTransactionsMigration string

const migrationLockID int64 = pglocks.AuthorizationMigration

// RoleLockID serializes all role changes, assignment changes and authorization
// reads which need a stable authorization state through commit. All future
// writers/readers requiring that guarantee must follow this protocol.
const RoleLockID int64 = pglocks.AuthorizationRoles

// Guard is deliberately required: no default implementation grants access.
// Prepare must bind and revalidate the actual identity and acquire any other
// necessary locks before the role lock. Revalidate must recheck time-sensitive
// identity and session state after any wait for the role lock. Decisions and successful audit writes
// use the same transaction; failures must abort it. Authorization rules,
// organization references and cross-context lock order remain to be provided
// by trusted composition. Guards bound to a principal must be request-scoped
// or immutable and safe for concurrent use. Test-only guards are not production policies.
type Guard interface {
	Prepare(context.Context, pgx.Tx) error
	Revalidate(context.Context, pgx.Tx) error
	Authorize(context.Context, pgx.Tx, application.Actor, domain.PermissionCode) (bool, error)
	CanGrant(context.Context, pgx.Tx, application.Actor, []domain.PermissionCode, domain.Scope) (bool, error)
	CanManageRole(context.Context, pgx.Tx, application.Actor, domain.Role) (bool, error)
	OrganizationsExist(context.Context, pgx.Tx, []string) (bool, error)
	RecordAudit(context.Context, pgx.Tx, application.AuditEvent) error
}

type UnitOfWork struct {
	Policy PolicyHooks
	pool   *pgxpool.Pool
	guard  Guard
}

func New(pool *pgxpool.Pool, guard Guard) (*UnitOfWork, error) {
	if pool == nil || guard == nil {
		return nil, errors.New("authorization pool and guard are required")
	}
	return &UnitOfWork{pool: pool, guard: guard}, nil
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := migrations(pool)
	if err != nil {
		return err
	}
	return r.Apply(ctx)
}

func Check(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := migrations(pool)
	if err != nil {
		return err
	}
	if err := r.Check(ctx); err != nil {
		return err
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('"authorization".roles') IS NOT NULL AND to_regclass('"authorization".role_permissions') IS NOT NULL AND to_regclass('"authorization".role_scope_organizations') IS NOT NULL AND to_regclass('"authorization".role_assignments') IS NOT NULL AND to_regclass('"authorization".assignment_versions') IS NOT NULL`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("authorization tables are missing")
	}
	return nil
}

func migrations(pool *pgxpool.Pool) (*migrate.Runner, error) {
	return migrate.New(pool, "authorization", migrationLockID, []migrate.Migration{{Version: 1, SQL: initialMigration}, {Version: 2, SQL: assignmentMigration}, {Version: 3, SQL: resourceTransactionsMigration}})
}

func (u *UnitOfWork) Within(ctx context.Context, fn func(application.Transaction) error) error {
	if fn == nil {
		return errors.New("authorization transaction callback is required")
	}
	return u.Policy.Within(ctx, u.pool, func(tx pgx.Tx, invalidate func() error) error {
		if err := u.guard.Prepare(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, RoleLockID); err != nil {
			return err
		}
		if err := u.guard.Revalidate(ctx, tx); err != nil {
			return err
		}
		if err := fn(&transaction{tx: tx, guard: u.guard}); err != nil {
			return err
		}
		return invalidate()
	})
}

type transaction struct {
	tx    pgx.Tx
	guard Guard
}

func (t *transaction) Authorize(ctx context.Context, a application.Actor, p domain.PermissionCode) (bool, error) {
	return t.guard.Authorize(ctx, t.tx, a, p)
}
func (t *transaction) CanGrant(ctx context.Context, a application.Actor, p []domain.PermissionCode, s domain.Scope) (bool, error) {
	return t.guard.CanGrant(ctx, t.tx, a, p, s)
}
func (t *transaction) CanManageRole(ctx context.Context, a application.Actor, r domain.Role) (bool, error) {
	return t.guard.CanManageRole(ctx, t.tx, a, r)
}
func (t *transaction) OrganizationsExist(ctx context.Context, ids []string) (bool, error) {
	return t.guard.OrganizationsExist(ctx, t.tx, ids)
}
func (t *transaction) RecordAudit(ctx context.Context, event application.AuditEvent) error {
	return t.guard.RecordAudit(ctx, t.tx, event)
}

func (t *transaction) InsertRole(ctx context.Context, role domain.Role) error {
	if role.BuiltIn() || role.Version() != 1 {
		return domain.ErrInvalidRole
	}
	scope := role.Scope()
	_, err := t.tx.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind,scope_descendants,enabled,built_in,version) VALUES($1,$2,$3,$4,$5,false,$6)`, role.ID(), role.Name(), scope.Kind(), scope.IncludesDescendants(), role.Enabled(), role.Version())
	if err != nil {
		return mapError(err)
	}
	return t.replaceDetails(ctx, role)
}

func (t *transaction) FindRoleForUpdate(ctx context.Context, id string) (domain.Role, error) {
	var storedID, name, kind string
	var descendants, enabled, builtIn bool
	var version int64
	err := t.tx.QueryRow(ctx, `SELECT id::text,name,scope_kind,scope_descendants,enabled,built_in,version FROM "authorization".roles WHERE id=$1 FOR UPDATE`, id).Scan(&storedID, &name, &kind, &descendants, &enabled, &builtIn, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Role{}, domain.ErrRoleNotFound
	}
	if err != nil {
		return domain.Role{}, err
	}
	rows, err := t.tx.Query(ctx, `SELECT permission FROM "authorization".role_permissions WHERE role_id=$1 ORDER BY permission`, id)
	if err != nil {
		return domain.Role{}, err
	}
	var permissions []domain.PermissionCode
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return domain.Role{}, err
		}
		permissions = append(permissions, domain.PermissionCode(p))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.Role{}, err
	}
	rows.Close()
	rows, err = t.tx.Query(ctx, `SELECT organization_id::text FROM "authorization".role_scope_organizations WHERE role_id=$1 ORDER BY organization_id`, id)
	if err != nil {
		return domain.Role{}, err
	}
	var organizations []string
	for rows.Next() {
		var org string
		if err := rows.Scan(&org); err != nil {
			rows.Close()
			return domain.Role{}, err
		}
		organizations = append(organizations, org)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.Role{}, err
	}
	rows.Close()
	scope, err := domain.NewScope(domain.ScopeKind(kind), organizations, descendants)
	if err != nil {
		return domain.Role{}, err
	}
	return domain.RestoreRole(storedID, name, permissions, scope, enabled, builtIn, version)
}

func (t *transaction) ListRolesPage(ctx context.Context, search, after string, limit int) ([]domain.Role, error) {
	if limit < 1 || limit > 100 {
		return nil, application.ErrInvalidRoleQuery
	}
	rows, err := t.tx.Query(ctx, `SELECT r.id::text,r.name,r.scope_kind,r.scope_descendants,r.enabled,r.built_in,r.version,
		ARRAY(SELECT p.permission FROM "authorization".role_permissions p WHERE p.role_id=r.id ORDER BY p.permission),
		ARRAY(SELECT o.organization_id::text FROM "authorization".role_scope_organizations o WHERE o.role_id=r.id ORDER BY o.organization_id)
		FROM "authorization".roles r
		WHERE (NULLIF($2::text,'') IS NULL OR r.id>NULLIF($2::text,'')::uuid) AND strpos(lower(r.name),lower($1))>0
		ORDER BY r.id LIMIT $3`, search, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []domain.Role{}
	for rows.Next() {
		var id, name, kind string
		var descendants, enabled, builtIn bool
		var version int64
		var permissions, organizations []string
		if err := rows.Scan(&id, &name, &kind, &descendants, &enabled, &builtIn, &version, &permissions, &organizations); err != nil {
			return nil, err
		}
		scope, err := domain.NewScope(domain.ScopeKind(kind), organizations, descendants)
		if err != nil {
			return nil, err
		}
		codes := make([]domain.PermissionCode, len(permissions))
		for i, p := range permissions {
			codes[i] = domain.PermissionCode(p)
		}
		role, err := domain.RestoreRole(id, name, codes, scope, enabled, builtIn, version)
		if err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return roles, nil
}

func (t *transaction) UpdateRole(ctx context.Context, role domain.Role, expected int64) error {
	if role.BuiltIn() || role.Version() != expected+1 {
		return domain.ErrInvalidRole
	}
	scope := role.Scope()
	tag, err := t.tx.Exec(ctx, `UPDATE "authorization".roles SET name=$2,scope_kind=$3,scope_descendants=$4,enabled=$5,version=$6 WHERE id=$1 AND version=$7 AND NOT built_in`, role.ID(), role.Name(), scope.Kind(), scope.IncludesDescendants(), role.Enabled(), role.Version(), expected)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrVersionConflict
	}
	if _, err := t.tx.Exec(ctx, `DELETE FROM "authorization".role_permissions WHERE role_id=$1`, role.ID()); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, `DELETE FROM "authorization".role_scope_organizations WHERE role_id=$1`, role.ID()); err != nil {
		return err
	}
	return t.replaceDetails(ctx, role)
}

func (t *transaction) replaceDetails(ctx context.Context, role domain.Role) error {
	for _, p := range role.Permissions() {
		if _, err := t.tx.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES ($1,$2)`, role.ID(), p); err != nil {
			return err
		}
	}
	for _, id := range role.Scope().Organizations() {
		if _, err := t.tx.Exec(ctx, `INSERT INTO "authorization".role_scope_organizations(role_id,organization_id) VALUES ($1,$2)`, role.ID(), id); err != nil {
			return err
		}
	}
	return nil
}

func (t *transaction) CountAssignments(ctx context.Context, id string) (int, error) {
	var count int
	err := t.tx.QueryRow(ctx, `SELECT count(*) FROM "authorization".role_assignments WHERE role_id=$1`, id).Scan(&count)
	return count, err
}

func (t *transaction) DeleteRole(ctx context.Context, id string, expected int64) error {
	tag, err := t.tx.Exec(ctx, `DELETE FROM "authorization".roles WHERE id=$1 AND version=$2 AND NOT built_in`, id, expected)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrVersionConflict
	}
	return nil
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" && pgErr.ConstraintName == "authorization_roles_name" {
			return domain.ErrRoleNameTaken
		}
		if pgErr.Code == "23503" && pgErr.ConstraintName == "role_assignments_role_id_fkey" {
			return domain.ErrRoleAssigned
		}
	}
	return err
}
