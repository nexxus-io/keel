package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

// LoadRolesForAccount reads only enabled assigned roles under the shared role
// lock. The caller must first revalidate and lock the identity and acquire
// any organization locks needed for the scope decision. All assignment and
// role mutations must obey RoleLockID. After waiting for this lock, the caller
// must revalidate time-sensitive identity state before using the result. The
// caller owns the transaction.
func LoadRolesForAccount(ctx context.Context, tx pgx.Tx, accountID string) ([]domain.Role, error) {
	return loadAssignedRoles(ctx, tx, accountID, true)
}

// LoadAllAssignedRoles also returns disabled roles, whose scopes may become
// effective later. The caller follows the same lock protocol as active roles.
func LoadAllAssignedRoles(ctx context.Context, tx pgx.Tx, accountID string) ([]domain.Role, error) {
	return loadAssignedRoles(ctx, tx, accountID, false)
}
func loadAssignedRoles(ctx context.Context, tx pgx.Tx, accountID string, onlyEnabled bool) ([]domain.Role, error) {
	if tx == nil || accountID == "" {
		return nil, errors.New("authorization transaction and account are required")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, RoleLockID); err != nil {
		return nil, err
	}
	var unversioned bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM "authorization".role_assignments a WHERE a.account_id=$1 AND NOT EXISTS(SELECT FROM "authorization".assignment_versions v WHERE v.account_id=a.account_id))`, accountID).Scan(&unversioned); err != nil {
		return nil, err
	}
	if unversioned {
		return nil, application.ErrAssignmentState
	}
	rows, err := tx.Query(ctx, `SELECT r.id::text,r.name,r.scope_kind,r.scope_descendants,r.enabled,r.built_in,r.version,
		ARRAY(SELECT p.permission FROM "authorization".role_permissions p WHERE p.role_id=r.id ORDER BY p.permission),
		ARRAY(SELECT o.organization_id::text FROM "authorization".role_scope_organizations o WHERE o.role_id=r.id ORDER BY o.organization_id)
		FROM "authorization".role_assignments a JOIN "authorization".roles r ON r.id=a.role_id
		WHERE a.account_id=$1 AND ($2::boolean=false OR r.enabled) ORDER BY r.id`, accountID, onlyEnabled)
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
		if len(roles) > 1000 {
			return nil, application.ErrAssignmentState
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return roles, nil
}
