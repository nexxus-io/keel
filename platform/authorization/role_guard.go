package authorization

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
)

// roleGuard is created for a single use case. Lock order: account, session,
// organization tree, authorization. All modules in the same transaction must
// follow the same order. It never exposes a permissive fallback.
type roleGuard struct {
	identities *identity.Runtime
	principal  identity.Principal
	account    identity.Account
	tree       *organization.Hierarchy
	evaluator  *domain.Evaluator
	catalogue  *domain.Catalogue
}

func (g *roleGuard) checkIdentity(ctx context.Context, tx pgx.Tx) error {
	account, err := g.identities.AccountInTransaction(ctx, tx, g.principal)
	if err != nil {
		return err
	}
	if account.MustChangePassword {
		return application.ErrForbidden
	}
	g.account = account
	return nil
}
func (g *roleGuard) Prepare(ctx context.Context, tx pgx.Tx) error {
	if err := g.checkIdentity(ctx, tx); err != nil {
		return err
	}
	tree, err := organization.NewHierarchy(ctx, tx)
	if err != nil {
		return err
	}
	g.tree = tree
	return nil
}
func (g *roleGuard) Revalidate(ctx context.Context, tx pgx.Tx) error {
	if err := g.checkIdentity(ctx, tx); err != nil {
		return err
	}
	// Super-admin rights derive from the locked identity, not assigned roles.
	// Avoid making recovery depend on a malformed optional role or membership.
	if g.account.SuperAdmin {
		return nil
	}
	roles, err := authpg.LoadRolesForAccount(ctx, tx, g.account.ID)
	if err != nil {
		return err
	}
	for _, role := range roles {
		if err := g.catalogue.ValidateGrantedPrerequisites(role.Permissions()); err != nil {
			return err
		}
	}
	primary, err := g.tree.PrimaryOrganization(ctx, g.account.ID)
	if err != nil {
		return err
	}
	g.evaluator, err = domain.NewEvaluator(g.account.ID, primary, roles, g.tree)
	return err
}
func (g *roleGuard) matches(a application.Actor) bool {
	return a.AccountID == g.account.ID && a.AccountID == g.principal.AccountID() && a.SessionID == g.principal.SessionID() && a.AccountVersion == g.principal.AccountVersion()
}
func (g *roleGuard) Authorize(ctx context.Context, tx pgx.Tx, a application.Actor, action domain.PermissionCode) (bool, error) {
	if !g.matches(a) {
		return false, nil
	}
	if err := g.checkIdentity(ctx, tx); err != nil {
		return false, err
	}
	if g.account.SuperAdmin {
		return true, nil
	}
	return g.evaluator.AllowsGlobal(action)
}
func (g *roleGuard) CanGrant(ctx context.Context, tx pgx.Tx, a application.Actor, permissions []domain.PermissionCode, scope domain.Scope) (bool, error) {
	if !g.matches(a) {
		return false, nil
	}
	if err := g.checkIdentity(ctx, tx); err != nil {
		return false, err
	}
	if g.account.SuperAdmin {
		return true, nil
	}
	return g.canGrantKnown(ctx, permissions, scope)
}

// Inactive module permissions must never confer delegation authority merely
// because the actor also retains the same dormant code in an assigned role.
func (g *roleGuard) canGrantKnown(ctx context.Context, permissions []domain.PermissionCode, scope domain.Scope) (bool, error) {
	_, unknown, err := g.catalogue.InspectGrantedPrerequisites(permissions)
	if err != nil {
		return false, err
	}
	if len(unknown) != 0 {
		return false, nil
	}
	return g.evaluator.CanGrant(ctx, permissions, scope)
}
func (g *roleGuard) CanManageRole(ctx context.Context, tx pgx.Tx, a application.Actor, role domain.Role) (bool, error) {
	return g.CanGrant(ctx, tx, a, role.Permissions(), role.Scope())
}
func (g *roleGuard) OrganizationsExist(ctx context.Context, _ pgx.Tx, ids []string) (bool, error) {
	for _, id := range ids {
		ok, err := g.tree.Active(ctx, id)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
func (g *roleGuard) RecordAudit(ctx context.Context, tx pgx.Tx, event application.AuditEvent) error {
	if event.ActorID != g.account.ID {
		return application.ErrForbidden
	}
	if err := g.checkIdentity(ctx, tx); err != nil {
		return err
	}
	kind := "role"
	if event.Action == "role.list" && event.RoleID == "all" {
		kind = "role_collection"
	}
	entry, err := audit.Success(event.ActorID, event.Action, kind, event.RoleID)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, entry)
}
