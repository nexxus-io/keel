package authorization

import (
	"context"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

// ListScope is a transaction-scoped query prefilter for trusted adapters. It
// contains organization IDs which must not be returned to a client. It is not
// an authorization decision for an individual item: every returned candidate
// must still be checked via CanAccessRelated in the same transaction.
type ListScope struct {
	All                                       bool
	OwnerID                                   string
	ActiveOrganizations, AllowedOrganizations []string
}

func (d *Decision) ScopedListFilter(ctx context.Context, action string) (ListScope, error) {
	if err := d.check(ctx, action); err != nil {
		return ListScope{}, err
	}
	if d.approved[action] < 1 {
		return ListScope{}, d.fail(ErrForbidden)
	}
	plan := domain.CandidateScope{All: d.guard.account.SuperAdmin}
	if !plan.All {
		var err error
		plan, err = d.guard.evaluator.CandidateScope(domain.PermissionCode(action))
		if err != nil {
			return ListScope{}, d.fail(err)
		}
	}
	// A global grant needs only the active-organization set. Avoid expanding
	// redundant subtree grants or duplicating all IDs in the allowed set.
	if plan.All {
		plan.ExactOrganizations = nil
		plan.Subtrees = nil
	}
	active, allowed, err := d.guard.tree.ActiveScope(ctx, false, plan.ExactOrganizations, plan.Subtrees)
	if err != nil {
		return ListScope{}, d.fail(err)
	}
	result := ListScope{All: plan.All, ActiveOrganizations: active, AllowedOrganizations: allowed}
	if plan.Self {
		result.OwnerID = d.guard.account.ID
	}
	if result.All {
		result.AllowedOrganizations = []string{}
	}
	return result, nil
}
