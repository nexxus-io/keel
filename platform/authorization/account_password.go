package authorization

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/platform/identity"
)

type AccountPasswordDecision struct {
	decision *Decision
	target   identity.TargetAccount
}

// WithinAccountPasswordResetWrite uses the same account/session/tree/role lock
// order as status changes. The actor cannot reset their own or a super-admin's
// password; disabled ordinary accounts remain eligible for a reset.
func (m *Module) WithinAccountPasswordResetWrite(ctx context.Context, p identity.Principal, targetID string, fn func(SQLTransaction, *AccountPasswordDecision, identity.TargetAccount) error) error {
	if m == nil || fn == nil {
		return errors.New("authorization module and callback are required")
	}
	return m.withinAccountWrite(ctx, p, targetID, func(tx SQLTransaction, d *Decision, target identity.TargetAccount) error {
		return fn(tx, &AccountPasswordDecision{decision: d, target: target}, target)
	})
}
func (d *AccountPasswordDecision) Require(ctx context.Context) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	return requireAccountAction(ctx, d.decision, d.target, "user.reset_password")
}
func (d *AccountPasswordDecision) Record(ctx context.Context) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	return d.decision.recordSuccess(ctx, "user.reset_password", "user.password_reset", "user", d.target.ID)
}
