package authorization

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
)

var ErrInvalidTarget = domain.ErrInvalidTarget

type AccountStatusDecision struct {
	decision *Decision
	target   identity.TargetAccount
}

// WithinAccountStatusWrite locks both accounts in UUID order, then the actor's
// session, organization tree and roles. It rejects self and super-admin targets.
// The callback is trusted infrastructure: it must authorize the bound target,
// perform the status operation through identity, and record its result.
func (m *Module) WithinAccountStatusWrite(ctx context.Context, p identity.Principal, targetID string, fn func(SQLTransaction, *AccountStatusDecision, identity.TargetAccount) error) error {
	if m == nil || fn == nil {
		return errors.New("authorization module and callback are required")
	}
	return m.withinAccountWrite(ctx, p, targetID, func(tx SQLTransaction, d *Decision, target identity.TargetAccount) error {
		return fn(tx, &AccountStatusDecision{decision: d, target: target}, target)
	})
}

// withinAccountWrite is the shared lock and lifecycle protocol for operations
// on another account. Specific operations must still enforce their own action.
func (m *Module) withinAccountWrite(ctx context.Context, p identity.Principal, targetID string, fn func(SQLTransaction, *Decision, identity.TargetAccount) error) error {
	if !domain.ValidRoleID(targetID) {
		return ErrInvalidTarget
	}
	if targetID == p.AccountID() {
		return ErrForbidden
	}
	if err := m.Ready(ctx); err != nil {
		return fmt.Errorf("authorization module unready: %w", err)
	}
	return m.roles.policyHooks().Within(ctx, m.roles.pool, func(tx pgx.Tx, invalidate func() error) error {
		actor, target, err := m.roles.identities.AccountPairInTransaction(ctx, tx, p, targetID)
		if errors.Is(err, identity.ErrAccountNotFound) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		if actor.MustChangePassword || target.SuperAdmin {
			return ErrForbidden
		}
		tree, err := organization.NewHierarchy(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
			return err
		}
		guard := &roleGuard{identities: m.roles.identities, principal: p, account: actor, tree: tree, catalogue: m.roles.catalogue}
		if err := guard.Revalidate(ctx, tx); err != nil {
			return err
		}
		d := &Decision{module: m, guard: guard, tx: tx, approved: map[string]int{}}
		defer func() { d.closed = true }()
		if err := fn(&sqlView{tx: tx}, d, target); err != nil {
			return err
		}
		if d.failure != nil {
			return d.failure
		}
		if d.audited == 0 {
			return ErrAuditRequired
		}
		for _, pending := range d.approved {
			if pending != 0 {
				return ErrAuditRequired
			}
		}
		if err := guard.checkIdentity(ctx, tx); err != nil {
			return err
		}
		if d.policyChanged {
			return invalidate()
		}
		return nil
	})
}

// Require checks user.status against the bound account and its active primary
// organization; callers cannot substitute a target from request data.
func (d *AccountStatusDecision) Require(ctx context.Context) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	return requireAccountAction(ctx, d.decision, d.target, "user.status")
}

func requireAccountAction(ctx context.Context, d *Decision, target identity.TargetAccount, action string) error {
	if err := d.check(ctx, action); err != nil {
		return err
	}
	primary, err := d.guard.tree.PrimaryOrganization(ctx, target.ID)
	if err != nil {
		return d.fail(err)
	}
	if err := d.Require(ctx, action, Target{OwnerID: target.ID, OrganizationID: primary}); err != nil {
		return err
	}
	if d.guard.account.SuperAdmin {
		return nil
	}
	// Resetting another user's password can assume all of that user's rights;
	// status and profile management are kept under the same conservative rule.
	// Include disabled roles because they may later be enabled.
	roles, err := authpg.LoadAllAssignedRoles(ctx, d.tx, target.ID)
	if err != nil {
		return d.fail(err)
	}
	for _, role := range roles {
		allowed, err := d.guard.canGrantKnown(ctx, role.Permissions(), role.Scope())
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	return nil
}

// RecordStatus derives a non-sensitive audit action from the actual requested
// status and the locked prior status; it does not accept an arbitrary target.
func (d *AccountStatusDecision) RecordStatus(ctx context.Context, enabled bool) error {
	if d == nil || d.decision == nil {
		return ErrModuleUnavailable
	}
	action := "user.status_noop"
	if enabled != d.target.Enabled {
		if enabled {
			action = "user.enable"
		} else {
			action = "user.disable"
		}
	}
	return d.decision.recordSuccess(ctx, "user.status", action, "user", d.target.ID)
}

// RecordSessionRevocation records a user.status-authorized administrative
// session revocation without including a credential in the audit payload.
func (d *AccountStatusDecision) RecordSessionRevocation(ctx context.Context) error {
	return d.decision.recordSuccess(ctx, "user.status", "user.sessions_revoked", "user", d.target.ID)
}
