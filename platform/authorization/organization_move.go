package authorization

import (
	"context"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
)

var ErrInactiveScopeScanLimit = authpg.ErrInactiveScopeScanLimit

// CheckInactiveOrganizationMove is a trusted same-transaction guard. The
// caller must obtain id and oldParent from the locked organization record and
// first authorize both org.update and global org.move. It protects inactive
// subtree grants from silently expanding or shrinking after a tree change.
func (d *Decision) CheckInactiveOrganizationMove(ctx context.Context, id, oldParent, newParent string) error {
	if err := d.check(ctx, "org.move"); err != nil {
		return err
	}
	if err := d.check(ctx, "org.update"); err != nil {
		return err
	}
	if d.approved["org.move"] < 1 || d.approved["org.update"] < 1 {
		return d.fail(ErrForbidden)
	}
	if !domain.ValidRoleID(id) || !domain.ValidRoleID(newParent) {
		return d.fail(ErrInvalidTarget)
	}
	// Root moves, inactive/nonexistent destinations and cycles are rejected by
	// the organization aggregate; avoid turning them into database errors here.
	if oldParent == "" {
		return nil
	}
	if !domain.ValidRoleID(oldParent) {
		return d.fail(ErrInvalidTarget)
	}
	active, err := d.guard.tree.Active(ctx, newParent)
	if err != nil {
		return d.fail(err)
	}
	if !active {
		return nil
	}
	if id == newParent {
		return nil
	}
	inside, err := d.guard.tree.Descendant(ctx, id, newParent)
	if err != nil {
		return d.fail(err)
	}
	if inside {
		return nil
	}
	knownCodes := d.guard.catalogue.Codes()
	known := make([]string, len(knownCodes))
	for i, code := range knownCodes {
		known[i] = string(code)
	}
	roles, err := authpg.LoadInactiveSubtreeRoles(ctx, d.tx, known)
	if err != nil {
		return d.fail(err)
	}
	if len(roles) == 0 {
		return nil
	}
	// Without global org.read, differing error behavior for a guessed parent
	// could reveal whether it is already the current parent. Deny all explicit
	// parent submissions while inactive subtree roles exist in that case.
	if !d.guard.account.SuperAdmin {
		globalRead, err := d.guard.evaluator.AllowsGlobal(domain.PermissionCode("org.read"))
		if err != nil {
			return d.fail(err)
		}
		if !globalRead {
			return d.fail(ErrForbidden)
		}
	}
	if oldParent == newParent {
		return nil
	}
	roots := map[string]bool{}
	accounts := map[string]string{}
	for _, role := range roles {
		if !domain.ValidRoleID(role.ID) {
			return d.fail(domain.ErrInvalidRole)
		}
		switch role.Kind {
		case string(domain.ScopeCustom):
			if _, err := domain.NewScope(domain.ScopeCustom, role.Roots, true); err != nil {
				return d.fail(err)
			}
			for _, root := range role.Roots {
				roots[root] = true
			}
		case string(domain.ScopeSubtree):
			if len(role.Roots) != 0 {
				return d.fail(domain.ErrInvalidScope)
			}
			for _, account := range role.Accounts {
				if !domain.ValidRoleID(account) {
					return d.fail(domain.ErrInvalidTarget)
				}
				primary, ok := accounts[account]
				if !ok {
					primary, err = d.guard.tree.PrimaryOrganization(ctx, account)
					if err != nil {
						return d.fail(err)
					}
					accounts[account] = primary
				}
				if primary != "" {
					roots[primary] = true
				}
			}
		default:
			return d.fail(domain.ErrInvalidScope)
		}
	}
	for root := range roots {
		active, err := d.guard.tree.Active(ctx, root)
		if err != nil {
			return d.fail(err)
		}
		if !active {
			return d.fail(ErrInactivePermissionScope)
		}
		if root == id {
			continue
		}
		inside, err := d.guard.tree.Descendant(ctx, id, root)
		if err != nil {
			return d.fail(err)
		}
		if inside {
			continue
		}
		before := root == oldParent
		if !before {
			before, err = d.guard.tree.Descendant(ctx, root, oldParent)
			if err != nil {
				return d.fail(err)
			}
		}
		after := root == newParent
		if !after {
			after, err = d.guard.tree.Descendant(ctx, root, newParent)
			if err != nil {
				return d.fail(err)
			}
		}
		if before != after {
			return d.fail(ErrInactivePermissionScope)
		}
	}
	return nil
}
