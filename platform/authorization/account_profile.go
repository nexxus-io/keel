package authorization

import (
	"context"
	"errors"

	"github.com/nexxus-io/keel/platform/identity"
)

type AccountProfileDecision struct {
	decision *Decision
	target   identity.TargetAccount
}

// The caller must authorize and audit the bound account, never a supplied scope.
func (m *Module) WithinAccountProfileWrite(ctx context.Context, p identity.Principal, targetID string, fn func(SQLTransaction, *AccountProfileDecision, identity.TargetAccount) error) error {
	if m == nil || fn == nil {
		return errors.New("authorization module and callback required")
	}
	return m.withinAccountWrite(ctx, p, targetID, func(tx SQLTransaction, d *Decision, target identity.TargetAccount) error {
		return fn(tx, &AccountProfileDecision{decision: d, target: target}, target)
	})
}
func (d *AccountProfileDecision) Require(ctx context.Context) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	return requireAccountAction(ctx, d.decision, d.target, "user.update")
}
func (d *AccountProfileDecision) Record(ctx context.Context) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	return d.decision.RecordSuccess(ctx, "user.update", "user", d.target.ID)
}
