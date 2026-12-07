package authorization

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
)

type assignmentGuard struct {
	roleGuard
	targetID string
	target   identity.TargetAccount
}

func (g *assignmentGuard) checkPair(ctx context.Context, tx pgx.Tx) error {
	actor, target, err := g.identities.AccountPairInTransaction(ctx, tx, g.principal, g.targetID)
	if errors.Is(err, identity.ErrAccountNotFound) {
		return application.ErrForbidden
	}
	if err != nil {
		return err
	}
	if actor.MustChangePassword || !target.Enabled || target.SuperAdmin {
		return application.ErrForbidden
	}
	g.account = actor
	g.target = target
	return nil
}
func (g *assignmentGuard) Prepare(ctx context.Context, tx pgx.Tx) error {
	if err := g.checkPair(ctx, tx); err != nil {
		return err
	}
	tree, err := organization.NewHierarchy(ctx, tx)
	if err != nil {
		return err
	}
	g.tree = tree
	return nil
}
func (g *assignmentGuard) Revalidate(ctx context.Context, tx pgx.Tx) error {
	if err := g.checkPair(ctx, tx); err != nil {
		return err
	}
	return g.roleGuard.Revalidate(ctx, tx)
}
func (g *assignmentGuard) AuthorizeAssignment(ctx context.Context, tx pgx.Tx, actor application.Actor, target string) (bool, error) {
	if target != g.targetID || target != g.target.ID || !g.matches(actor) {
		return false, nil
	}
	if err := g.checkPair(ctx, tx); err != nil {
		return false, err
	}
	return g.roleGuard.Authorize(ctx, tx, actor, domain.PermissionCode("user.assign"))
}
func (g *assignmentGuard) RecordAssignmentAudit(ctx context.Context, tx pgx.Tx, actor application.Actor, target, role string, added bool) error {
	if !g.matches(actor) || target != g.targetID || target != g.target.ID {
		return application.ErrForbidden
	}
	if err := g.checkPair(ctx, tx); err != nil {
		return err
	}
	action := "user.role_remove"
	if added {
		action = "user.role_assign"
	}
	entry, err := audit.Success(actor.AccountID, action, "user_role", target+":"+role)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, entry)
}

func (g *assignmentGuard) RecordAssignmentReadAudit(ctx context.Context, tx pgx.Tx, actor application.Actor, target string) error {
	return g.recordAccessAudit(ctx, tx, actor, target, "user.role_list")
}
func (g *assignmentGuard) RecordAssignmentNoopAudit(ctx context.Context, tx pgx.Tx, actor application.Actor, target string) error {
	return g.recordAccessAudit(ctx, tx, actor, target, "user.role_replace_noop")
}
func (g *assignmentGuard) recordAccessAudit(ctx context.Context, tx pgx.Tx, actor application.Actor, target, action string) error {
	if !g.matches(actor) || target != g.targetID || target != g.target.ID {
		return application.ErrForbidden
	}
	if err := g.checkPair(ctx, tx); err != nil {
		return err
	}
	entry, err := audit.Success(actor.AccountID, action, "user", target)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, entry)
}
