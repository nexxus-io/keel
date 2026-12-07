package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
)

var ErrInactiveScopeScanLimit = errors.New("inactive permission scope inspection exceeds safety limit")

// InactiveSubtreeRole is a private authorization snapshot. The caller must
// already hold the organization-tree lock followed by RoleLockID and retain
// both until transaction end. Empty custom roots or invalid scope state must
// be rejected by the caller, not silently treated as harmless.
type InactiveSubtreeRole struct {
	ID, Kind        string
	Roots, Accounts []string
}

// LoadInactiveSubtreeRoles queries only authorization-owned tables. It reads
// disabled and unassigned roles too: a subsequent module restoration can make
// those permissions effective. Bounds fail closed without partial results.
func LoadInactiveSubtreeRoles(ctx context.Context, tx pgx.Tx, known []string) ([]InactiveSubtreeRole, error) {
	if tx == nil {
		return nil, errors.New("authorization transaction required")
	}
	rows, err := tx.Query(ctx, `SELECT r.id::text,r.scope_kind,
 EXISTS(SELECT 1 FROM "authorization".role_assignments a WHERE a.role_id=r.id AND NOT EXISTS(SELECT 1 FROM "authorization".assignment_versions v WHERE v.account_id=a.account_id)),
 ARRAY(SELECT o.organization_id::text FROM "authorization".role_scope_organizations o WHERE o.role_id=r.id ORDER BY o.organization_id LIMIT 1001),
 ARRAY(SELECT a.account_id::text FROM "authorization".role_assignments a WHERE a.role_id=r.id ORDER BY a.account_id LIMIT 10001)
 FROM "authorization".roles r
 WHERE (r.scope_kind='subtree' OR (r.scope_kind='custom' AND r.scope_descendants))
 AND EXISTS(SELECT 1 FROM "authorization".role_permissions p WHERE p.role_id=r.id AND NOT (p.permission=ANY($1::text[])))
 ORDER BY r.id LIMIT 10001`, known)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []InactiveSubtreeRole{}
	references := 0
	for rows.Next() {
		if len(roles) >= 10000 {
			return nil, ErrInactiveScopeScanLimit
		}
		var role InactiveSubtreeRole
		var unversioned bool
		if err := rows.Scan(&role.ID, &role.Kind, &unversioned, &role.Roots, &role.Accounts); err != nil {
			return nil, err
		}
		if unversioned {
			return nil, application.ErrAssignmentState
		}
		references += len(role.Roots) + len(role.Accounts)
		if len(role.Roots) > 1000 || len(role.Accounts) > 10000 || references > 100000 {
			return nil, ErrInactiveScopeScanLimit
		}
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return roles, nil
}
