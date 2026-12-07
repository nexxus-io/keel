package authorization

import (
	"context"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

// ValidatePermission confirms a trusted module's declared action exists.
func (m *Module) ValidatePermission(action string) error {
	if m == nil || m.roles == nil || m.roles.catalogue == nil {
		return ErrModuleUnavailable
	}
	_, err := m.roles.catalogue.Resolve([]domain.PermissionCode{domain.PermissionCode(action)})
	return err
}

// ValidatePermissionDefinition checks the complete, direct prerequisite contract
// of a trusted module against the assembled authorization catalogue. It is an
// assembly check, not an authorization decision or an ownership check.
func (m *Module) ValidatePermissionDefinition(def PermissionDefinition) error {
	if m == nil || m.roles == nil || m.roles.catalogue == nil {
		return ErrModuleUnavailable
	}
	requires := make([]domain.PermissionCode, len(def.Requires))
	for i, code := range def.Requires {
		requires[i] = domain.PermissionCode(code)
	}
	return m.roles.catalogue.ValidateDefinition(domain.PermissionDefinition{Code: domain.PermissionCode(def.Code), Requires: requires})
}

// BeginNavigation allows any current authenticated user to request a filtered
// menu. It does not authorize a business operation or expose a resource.
func (d *Decision) BeginNavigation(ctx context.Context) error {
	const action = "navigation.read"
	if err := d.check(ctx, action); err != nil {
		return err
	}
	d.approved[action]++
	return nil
}
func (d *Decision) CanShowNavigation(ctx context.Context, action string) (bool, error) {
	if err := d.check(ctx, action); err != nil {
		return false, err
	}
	if d.approved["navigation.read"] != 1 {
		return false, d.fail(ErrForbidden)
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	ok, err := d.guard.evaluator.HasPermission(domain.PermissionCode(action))
	if err != nil {
		return false, d.fail(err)
	}
	return ok, nil
}
func (d *Decision) RecordNavigation(ctx context.Context) error {
	return d.recordSuccess(ctx, "navigation.read", "navigation.read", "navigation", "all")
}

// RecordNavigationReset consumes a previously approved navigation.manage
// decision but records the specific operation for the audit trail.
func (d *Decision) RecordNavigationReset(ctx context.Context, id string) error {
	return d.recordSuccess(ctx, "navigation.manage", "navigation.reset", "navigation", id)
}
