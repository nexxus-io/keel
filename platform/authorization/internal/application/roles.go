// Package application coordinates authorization use cases via transaction ports.
package application

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

var (
	ErrForbidden               = errors.New("role operation forbidden")
	ErrInvalidOrganizations    = errors.New("unknown or unavailable organization")
	ErrInvalidRoleQuery        = errors.New("invalid role query")
	ErrRoleQueryTooBroad       = errors.New("role query exceeds scan limit")
	ErrInactivePermissionScope = errors.New("cannot change scope while retaining inactive permissions")
)

// Actor must be derived from a verified identity contract, never from request
// body fields. The transaction adapter must recheck the session and account.
type Actor struct {
	AccountID, SessionID string
	AccountVersion       int64
}

// Transaction is implemented by infrastructure. Authorize must recheck the
// account, session, initial-password state and permission inside the transaction.
// All checks and writes must observe a consistent authorization state until
// commit. CanGrant prevents privilege/scope escalation; CanManageRole checks the
// existing target. OrganizationsExist must remain valid until commit.
type Transaction interface {
	Authorize(context.Context, Actor, domain.PermissionCode) (bool, error)
	CanGrant(context.Context, Actor, []domain.PermissionCode, domain.Scope) (bool, error)
	CanManageRole(context.Context, Actor, domain.Role) (bool, error)
	OrganizationsExist(context.Context, []string) (bool, error)
	InsertRole(context.Context, domain.Role) error
	FindRoleForUpdate(context.Context, string) (domain.Role, error)
	ListRolesPage(context.Context, string, string, int) ([]domain.Role, error)
	UpdateRole(context.Context, domain.Role, int64) error
	CountAssignments(context.Context, string) (int, error)
	DeleteRole(context.Context, string, int64) error
	RecordAudit(context.Context, AuditEvent) error
}

// UnitOfWork must commit role changes and audit together, and roll both back
// on any returned error. Assignment and deletion must be serialized.
type UnitOfWork interface {
	Within(context.Context, func(Transaction) error) error
}
type IDGenerator interface{ NewID() (string, error) }

type AuditEvent struct{ ActorID, Action, RoleID, RoleName string }
type RoleInput struct {
	Name        string
	Permissions []domain.PermissionCode
	Scope       domain.Scope
}
type RoleQuery struct {
	Search, After string
	Limit         int
}
type RolePage struct {
	Roles                                      []domain.Role
	NextAfter                                  string
	CanCreate, CanUpdate, CanStatus, CanDelete bool
	Permissions                                []domain.PermissionDefinition
}

type Roles struct {
	tx        UnitOfWork
	ids       IDGenerator
	catalogue *domain.Catalogue
}

func NewRoles(tx UnitOfWork, ids IDGenerator, catalogue *domain.Catalogue) (*Roles, error) {
	if tx == nil || ids == nil || catalogue == nil {
		return nil, errors.New("roles dependencies are required")
	}
	return &Roles{tx: tx, ids: ids, catalogue: catalogue}, nil
}

// List returns only roles the actor can manage; cursor IDs identify returned
// roles and no total count leaks roles outside the caller's authority.
func (s *Roles) List(ctx context.Context, actor Actor, query RoleQuery) (RolePage, error) {
	if !validActor(actor) {
		return RolePage{}, ErrForbidden
	}
	if !utf8.ValidString(query.Search) || strings.ContainsRune(query.Search, '\x00') || utf8.RuneCountInString(query.Search) > 180 || query.Limit < 1 || query.Limit > 100 || (query.After != "" && !domain.ValidRoleID(query.After)) {
		return RolePage{}, ErrInvalidRoleQuery
	}
	query.Search = strings.TrimSpace(query.Search)
	page := RolePage{Roles: []domain.Role{}}
	err := s.tx.Within(ctx, func(tx Transaction) error {
		if err := require(ctx, tx, actor, "role.read"); err != nil {
			return err
		}
		// Hints are scoped to an authorized list and never authorize a write.
		// Role-specific restrictions and delegation are checked again on write.
		for _, hint := range []struct {
			action  domain.PermissionCode
			allowed *bool
		}{{"role.create", &page.CanCreate}, {"role.update", &page.CanUpdate}, {"role.status", &page.CanStatus}, {"role.delete", &page.CanDelete}} {
			allowed, err := tx.Authorize(ctx, actor, hint.action)
			if err != nil {
				return err
			}
			*hint.allowed = allowed
		}
		page.Permissions = s.catalogue.Definitions()
		after := query.After
		scanned := 0
		for {
			batchSize := min(100, 5000-scanned)
			if batchSize == 0 {
				return ErrRoleQueryTooBroad
			}
			batch, err := tx.ListRolesPage(ctx, query.Search, after, batchSize)
			if err != nil {
				return err
			}
			scanned += len(batch)
			for _, role := range batch {
				allowed, err := tx.CanManageRole(ctx, actor, role)
				if err != nil {
					return err
				}
				if allowed {
					page.Roles = append(page.Roles, role)
				}
				if len(page.Roles) > query.Limit {
					page.Roles = page.Roles[:query.Limit]
					page.NextAfter = page.Roles[len(page.Roles)-1].ID()
					return finishRoleList(ctx, tx, actor)
				}
			}
			if len(batch) < batchSize {
				break
			}
			after = batch[len(batch)-1].ID()
		}
		return finishRoleList(ctx, tx, actor)
	})
	if err != nil {
		return RolePage{}, err
	}
	return page, nil
}

// Do not return a successful page if reauthorization or its audit write fails.
// Search terms and results are deliberately excluded from the audit event.
func finishRoleList(ctx context.Context, tx Transaction, actor Actor) error {
	if err := require(ctx, tx, actor, "role.read"); err != nil {
		return err
	}
	return tx.RecordAudit(ctx, AuditEvent{ActorID: actor.AccountID, Action: "role.list", RoleID: "all"})
}

func (s *Roles) Create(ctx context.Context, actor Actor, input RoleInput) (domain.Role, error) {
	if !validActor(actor) {
		return domain.Role{}, ErrForbidden
	}
	var role domain.Role
	err := s.tx.Within(ctx, func(tx Transaction) error {
		if err := require(ctx, tx, actor, "role.create"); err != nil {
			return err
		}
		permissions, err := s.catalogue.Resolve(input.Permissions)
		if err != nil {
			return err
		}
		id, err := s.ids.NewID()
		if err != nil {
			return err
		}
		role, err = domain.NewRole(id, input.Name, permissions, input.Scope)
		if err != nil {
			return err
		}
		if err := validateOrganizations(ctx, tx, role.Scope()); err != nil {
			return err
		}
		if err := canGrant(ctx, tx, actor, role); err != nil {
			return err
		}
		if err := tx.InsertRole(ctx, role); err != nil {
			return err
		}
		return tx.RecordAudit(ctx, AuditEvent{ActorID: actor.AccountID, Action: "role.create", RoleID: role.ID(), RoleName: role.Name()})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return role, nil
}

func (s *Roles) Revise(ctx context.Context, actor Actor, roleID string, expectedVersion int64, input RoleInput) (domain.Role, error) {
	if !validActor(actor) {
		return domain.Role{}, ErrForbidden
	}
	if !domain.ValidRoleID(roleID) || expectedVersion < 1 {
		return domain.Role{}, domain.ErrInvalidRole
	}
	var updated domain.Role
	err := s.tx.Within(ctx, func(tx Transaction) error {
		if err := require(ctx, tx, actor, "role.update"); err != nil {
			return err
		}
		current, err := tx.FindRoleForUpdate(ctx, roleID)
		if err != nil {
			return err
		}
		if err := canManage(ctx, tx, actor, current); err != nil {
			return err
		}
		permissions, retainedInactive, err := s.catalogue.ResolveForRevision(input.Permissions, current.Permissions())
		if err != nil {
			return err
		}
		oldScope := current.Scope()
		if retainedInactive && (oldScope.Kind() != input.Scope.Kind() || oldScope.IncludesDescendants() != input.Scope.IncludesDescendants() || !slices.Equal(oldScope.Organizations(), input.Scope.Organizations())) {
			return ErrInactivePermissionScope
		}
		updated, err = current.Revise(expectedVersion, input.Name, permissions, input.Scope)
		if err != nil {
			return err
		}
		if err := validateOrganizations(ctx, tx, updated.Scope()); err != nil {
			return err
		}
		if err := canGrant(ctx, tx, actor, updated); err != nil {
			return err
		}
		if err := tx.UpdateRole(ctx, updated, expectedVersion); err != nil {
			return err
		}
		return tx.RecordAudit(ctx, AuditEvent{ActorID: actor.AccountID, Action: "role.update", RoleID: updated.ID(), RoleName: updated.Name()})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return updated, nil
}

func (s *Roles) SetEnabled(ctx context.Context, actor Actor, roleID string, expectedVersion int64, enabled bool) (domain.Role, error) {
	if !validActor(actor) {
		return domain.Role{}, ErrForbidden
	}
	if !domain.ValidRoleID(roleID) || expectedVersion < 1 {
		return domain.Role{}, domain.ErrInvalidRole
	}
	var updated domain.Role
	err := s.tx.Within(ctx, func(tx Transaction) error {
		if err := require(ctx, tx, actor, "role.status"); err != nil {
			return err
		}
		current, err := tx.FindRoleForUpdate(ctx, roleID)
		if err != nil {
			return err
		}
		if err := canManage(ctx, tx, actor, current); err != nil {
			return err
		}
		if enabled {
			if !current.Enabled() {
				if err := s.catalogue.ValidateActivatable(current.Permissions()); err != nil {
					return err
				}
			}
			if err := canGrant(ctx, tx, actor, current); err != nil {
				return err
			}
		}
		updated, err = current.SetEnabled(expectedVersion, enabled)
		if err != nil {
			return err
		}
		if updated.Version() == current.Version() {
			return nil
		}
		if err := tx.UpdateRole(ctx, updated, expectedVersion); err != nil {
			return err
		}
		return tx.RecordAudit(ctx, AuditEvent{ActorID: actor.AccountID, Action: "role.status", RoleID: updated.ID(), RoleName: updated.Name()})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return updated, nil
}

func (s *Roles) Delete(ctx context.Context, actor Actor, roleID string, expectedVersion int64) error {
	if !validActor(actor) {
		return ErrForbidden
	}
	if !domain.ValidRoleID(roleID) || expectedVersion < 1 {
		return domain.ErrInvalidRole
	}
	return s.tx.Within(ctx, func(tx Transaction) error {
		if err := require(ctx, tx, actor, "role.delete"); err != nil {
			return err
		}
		current, err := tx.FindRoleForUpdate(ctx, roleID)
		if err != nil {
			return err
		}
		if err := canManage(ctx, tx, actor, current); err != nil {
			return err
		}
		count, err := tx.CountAssignments(ctx, roleID)
		if err != nil {
			return err
		}
		if err := current.CheckDelete(expectedVersion, count); err != nil {
			return err
		}
		if err := tx.DeleteRole(ctx, roleID, expectedVersion); err != nil {
			return err
		}
		return tx.RecordAudit(ctx, AuditEvent{ActorID: actor.AccountID, Action: "role.delete", RoleID: current.ID(), RoleName: current.Name()})
	})
}

func validActor(actor Actor) bool {
	return actor.AccountID != "" && actor.SessionID != "" && actor.AccountVersion >= 0
}

func require(ctx context.Context, tx Transaction, actor Actor, action domain.PermissionCode) error {
	allowed, err := tx.Authorize(ctx, actor, action)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func canManage(ctx context.Context, tx Transaction, actor Actor, role domain.Role) error {
	allowed, err := tx.CanManageRole(ctx, actor, role)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func canGrant(ctx context.Context, tx Transaction, actor Actor, role domain.Role) error {
	allowed, err := tx.CanGrant(ctx, actor, role.Permissions(), role.Scope())
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func validateOrganizations(ctx context.Context, tx Transaction, scope domain.Scope) error {
	if scope.Kind() != domain.ScopeCustom {
		return nil
	}
	valid, err := tx.OrganizationsExist(ctx, scope.Organizations())
	if err != nil {
		return err
	}
	if !valid {
		return ErrInvalidOrganizations
	}
	return nil
}
