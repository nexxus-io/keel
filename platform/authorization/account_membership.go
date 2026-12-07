package authorization

import (
	"context"
	"errors"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
)

type AccountMembershipDecision struct {
	decision *Decision
	target   identity.TargetAccount
	mode     uint8
}

// WithinAccountMembershipWrite follows the shared account/session/tree/role
// lock order. Self, super-admin and disabled targets are not editable.
func (m *Module) WithinAccountMembershipWrite(ctx context.Context, p identity.Principal, id string, fn func(SQLTransaction, *AccountMembershipDecision) error) error {
	if m == nil || fn == nil {
		return errors.New("authorization module and callback are required")
	}
	return m.withinAccountWrite(ctx, p, id, func(tx SQLTransaction, d *Decision, target identity.TargetAccount) error {
		if !target.Enabled {
			return ErrForbidden
		}
		return fn(tx, &AccountMembershipDecision{decision: d, target: target})
	})
}
func (d *AccountMembershipDecision) AuthorizeRead(ctx context.Context) (organization.MembershipSet, error) {
	if d == nil || d.decision == nil {
		return organization.MembershipSet{}, ErrModuleUnavailable
	}
	if d.mode != 0 {
		return organization.MembershipSet{}, d.decision.fail(ErrForbidden)
	}
	current, err := d.authorize(ctx, nil)
	if err == nil {
		d.mode = 1
	}
	return current, err
}
func (d *AccountMembershipDecision) AuthorizeReplace(ctx context.Context, selection organization.MembershipSelection) (organization.MembershipSet, organization.MembershipSelection, error) {
	if d == nil || d.decision == nil {
		return organization.MembershipSet{}, organization.MembershipSelection{}, ErrModuleUnavailable
	}
	if d.mode != 0 {
		return organization.MembershipSet{}, organization.MembershipSelection{}, d.decision.fail(ErrForbidden)
	}
	if err := d.decision.check(ctx, "user.membership"); err != nil {
		return organization.MembershipSet{}, organization.MembershipSelection{}, err
	}
	normalized, err := organization.NormalizeMembershipSelection(selection.Primary, selection.Organizations)
	if err != nil {
		return organization.MembershipSet{}, organization.MembershipSelection{}, d.decision.fail(err)
	}
	current, err := d.authorize(ctx, &normalized)
	if err == nil {
		d.mode = 2
	}
	return current, normalized, err
}
func (d *AccountMembershipDecision) authorize(ctx context.Context, desired *organization.MembershipSelection) (organization.MembershipSet, error) {
	if d == nil || d.decision == nil {
		return organization.MembershipSet{}, ErrModuleUnavailable
	}
	const action = "user.membership"
	if err := d.decision.check(ctx, action); err != nil {
		return organization.MembershipSet{}, err
	}
	current, err := organization.ReadMembershipsInTransaction(ctx, d.decision.tx, d.target.ID)
	if err != nil {
		return organization.MembershipSet{}, d.decision.fail(err)
	}
	changingPrimary := desired != nil && desired.Primary != current.Primary
	var roles []domain.Role
	if !d.decision.guard.account.SuperAdmin || changingPrimary {
		roles, err = authpg.LoadAllAssignedRoles(ctx, d.decision.tx, d.target.ID)
		if err != nil {
			return organization.MembershipSet{}, d.decision.fail(err)
		}
	}
	if changingPrimary {
		for _, role := range roles {
			kind := role.Scope().Kind()
			if kind != domain.ScopeOrganization && kind != domain.ScopeSubtree {
				continue
			}
			_, unknown, err := d.decision.guard.catalogue.InspectGrantedPrerequisites(role.Permissions())
			if err != nil {
				return organization.MembershipSet{}, d.decision.fail(err)
			}
			if len(unknown) != 0 {
				return organization.MembershipSet{}, d.decision.fail(ErrInactivePermissionScope)
			}
		}
	}
	if !d.decision.guard.account.SuperAdmin {
		// Dynamic scopes can expand with primary membership. Check every role,
		// including disabled ones which can later be enabled.
		for _, role := range roles {
			allowed, err := d.decision.guard.canGrantKnown(ctx, role.Permissions(), role.Scope())
			if err != nil {
				return organization.MembershipSet{}, d.decision.fail(err)
			}
			if !allowed {
				return organization.MembershipSet{}, d.decision.fail(ErrForbidden)
			}
		}
		allowed, err := d.decision.guard.evaluator.Allows(ctx, domain.PermissionCode(action), domain.Target{OwnerID: d.target.ID, OrganizationID: current.Primary})
		if err != nil {
			return organization.MembershipSet{}, d.decision.fail(err)
		}
		if !allowed {
			return organization.MembershipSet{}, d.decision.fail(ErrForbidden)
		}
	}
	all := append([]string(nil), current.Organizations...)
	if desired != nil {
		all = append(all, desired.Organizations...)
	}
	for _, id := range all {
		active, err := d.decision.guard.tree.Active(ctx, id)
		if err != nil {
			return organization.MembershipSet{}, d.decision.fail(err)
		}
		if !active {
			return organization.MembershipSet{}, d.decision.fail(ErrForbidden)
		}
		if !d.decision.guard.account.SuperAdmin {
			allowed, err := d.decision.guard.evaluator.Allows(ctx, domain.PermissionCode(action), domain.Target{OrganizationID: id})
			if err != nil {
				return organization.MembershipSet{}, d.decision.fail(err)
			}
			if !allowed {
				return organization.MembershipSet{}, d.decision.fail(ErrForbidden)
			}
		}
	}
	d.decision.approved[action]++
	return current, nil
}
func (d *AccountMembershipDecision) RecordRead(ctx context.Context) error {
	return d.record(ctx, "user.membership_read", 1)
}
func (d *AccountMembershipDecision) RecordReplace(ctx context.Context, changed bool) error {
	if changed {
		return d.record(ctx, "user.membership_replace", 2)
	}
	return d.record(ctx, "user.membership_noop", 2)
}
func (d *AccountMembershipDecision) record(ctx context.Context, action string, mode uint8) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	if d.mode != mode {
		return d.decision.fail(ErrForbidden)
	}
	if err := d.decision.recordSuccess(ctx, "user.membership", action, "user", d.target.ID); err != nil {
		return err
	}
	d.mode = 3
	return nil
}
