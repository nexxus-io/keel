package authorization

import (
	"context"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

// CanAccessRelated filters a trusted stored target without failing the
// transaction for a denied target. A previously approved primaryAction must
// still be outstanding. This check does not approve or audit another operation;
// callers must never use it to authorize changes to the related target.
func (d *Decision) CanAccessRelated(ctx context.Context, primaryAction, relatedAction string, target Target) (bool, error) {
	if err := d.check(ctx, primaryAction); err != nil {
		return false, err
	}
	if err := d.check(ctx, relatedAction); err != nil {
		return false, err
	}
	if d.approved[primaryAction] < 1 {
		return false, d.fail(ErrForbidden)
	}
	if !domain.ValidRoleID(target.OwnerID) || !domain.ValidRoleID(target.OrganizationID) {
		return false, d.fail(domain.ErrInvalidTarget)
	}
	active, err := d.guard.tree.Active(ctx, target.OrganizationID)
	if err != nil {
		return false, d.fail(err)
	}
	if !active {
		return false, nil
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	allowed, err := d.guard.evaluator.Allows(ctx, domain.PermissionCode(relatedAction), domain.Target{OwnerID: target.OwnerID, OrganizationID: target.OrganizationID})
	if err != nil {
		return false, d.fail(err)
	}
	return allowed, nil
}
