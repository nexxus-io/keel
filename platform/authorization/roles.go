// Package authorization composes reusable, explicitly secured authorization use cases.
package authorization

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
)

var (
	ErrForbidden                    = application.ErrForbidden
	ErrInvalidOrganizations         = application.ErrInvalidOrganizations
	ErrInvalidPermission            = domain.ErrInvalidPermission
	ErrUnknownPermission            = domain.ErrUnknownPermission
	ErrDuplicatePermission          = domain.ErrDuplicatePermission
	ErrPermissionDefinitionMismatch = domain.ErrPermissionDefinitionMismatch
	ErrRolePermissionState          = domain.ErrRolePermissionState
	ErrInactiveRolePermissions      = domain.ErrInactiveRolePermissions
	ErrInvalidScope                 = domain.ErrInvalidScope
	ErrInvalidRole                  = domain.ErrInvalidRole
	ErrVersionConflict              = domain.ErrVersionConflict
	ErrProtectedRole                = domain.ErrProtectedRole
	ErrRoleAssigned                 = domain.ErrRoleAssigned
	ErrRoleNotFound                 = domain.ErrRoleNotFound
	ErrRoleNameTaken                = domain.ErrRoleNameTaken
	ErrInvalidRoleQuery             = application.ErrInvalidRoleQuery
	ErrRoleQueryTooBroad            = application.ErrRoleQueryTooBroad
	ErrInactivePermissionScope      = application.ErrInactivePermissionScope
	ErrInvalidAssignments           = application.ErrInvalidAssignments
	ErrDisabledRoleAssignment       = application.ErrDisabledRoleAssignment
	ErrAssignmentState              = application.ErrAssignmentState
)

type PermissionDefinition struct {
	Code     string
	Requires []string
}
type Scope struct {
	Kind               string
	Organizations      []string
	IncludeDescendants bool
}
type RoleInput struct {
	Name        string
	Permissions []string
	Scope       Scope
}
type Role struct {
	ID, Name         string
	Permissions      []string
	Scope            Scope
	Enabled, BuiltIn bool
	Version          int64
}
type RoleQuery struct {
	Search, After string
	Limit         int
}
type RolePage struct {
	Roles                                      []Role
	NextAfter                                  string
	CanCreate, CanUpdate, CanStatus, CanDelete bool
	Permissions                                []PermissionDefinition
}
type AssignmentSet struct {
	Version int64
	RoleIDs []string
	Changed bool
}

// Roles provides role and assignment use cases. Each invocation binds an
// identity principal to a fresh guard and transaction. It exposes no HTTP
// routes, menu management, or organization mutations.
type Roles struct {
	pool       *pgxpool.Pool
	identities *identity.Runtime
	catalogue  *domain.Catalogue
}

// NewRoles requires the exact identity pool because each role, identity,
// organization, and audit operation must use one database transaction.
// definitions are trusted module contributions, not request input.
func NewRoles(pool *pgxpool.Pool, identities *identity.Runtime, definitions []PermissionDefinition) (*Roles, error) {
	if pool == nil || identities == nil || !identities.UsesPool(pool) {
		return nil, errors.New("authorization and identity must use the same database pool")
	}
	catalogue, err := newCatalogue(definitions)
	if err != nil {
		return nil, err
	}
	return &Roles{pool: pool, identities: identities, catalogue: catalogue}, nil
}

// newCatalogue is shared by live authorization and offline upgrade checks so
// they evaluate exactly the same builtin and module permission definitions.
func newCatalogue(definitions []PermissionDefinition) (*domain.Catalogue, error) {
	defs := []domain.PermissionDefinition{{Code: "audit.read"}, {Code: "navigation.read"}, {Code: "navigation.manage"}, {Code: "role.read"}, {Code: "role.create", Requires: []domain.PermissionCode{"role.read"}}, {Code: "role.update", Requires: []domain.PermissionCode{"role.read"}}, {Code: "role.status", Requires: []domain.PermissionCode{"role.read"}}, {Code: "role.delete", Requires: []domain.PermissionCode{"role.read"}}, {Code: "user.read"}, {Code: "user.create", Requires: []domain.PermissionCode{"user.read"}}, {Code: "user.update", Requires: []domain.PermissionCode{"user.read"}}, {Code: "user.status", Requires: []domain.PermissionCode{"user.read"}}, {Code: "user.reset_password", Requires: []domain.PermissionCode{"user.read"}}, {Code: "user.assign", Requires: []domain.PermissionCode{"user.read"}}, {Code: "user.membership", Requires: []domain.PermissionCode{"user.read", "org.read"}}, {Code: "org.read"}, {Code: "org.create", Requires: []domain.PermissionCode{"org.read"}}, {Code: "org.update", Requires: []domain.PermissionCode{"org.read"}}, {Code: "org.move", Requires: []domain.PermissionCode{"org.read"}}}
	for _, d := range definitions {
		requires := make([]domain.PermissionCode, len(d.Requires))
		for i, p := range d.Requires {
			requires[i] = domain.PermissionCode(p)
		}
		defs = append(defs, domain.PermissionDefinition{Code: domain.PermissionCode(d.Code), Requires: requires})
	}
	return domain.NewCatalogue(defs)
}

// Migrate is explicitly invoked by setup; it does not run during service startup.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error { return authpg.Migrate(ctx, pool) }
func Check(ctx context.Context, pool *pgxpool.Pool) error   { return authpg.Check(ctx, pool) }

func (r *Roles) service(p identity.Principal, mutating bool) (*application.Roles, application.Actor, error) {
	if r == nil || r.pool == nil || r.identities == nil || r.catalogue == nil {
		return nil, application.Actor{}, errors.New("authorization is not initialized")
	}
	guard := &roleGuard{identities: r.identities, principal: p, catalogue: r.catalogue}
	uow, err := authpg.New(r.pool, guard)
	if err != nil {
		return nil, application.Actor{}, err
	}
	if mutating {
		uow.Policy = r.policyHooks()
	}
	service, err := application.NewRoles(uow, uuidGenerator{}, r.catalogue)
	return service, application.Actor{AccountID: p.AccountID(), SessionID: p.SessionID(), AccountVersion: p.AccountVersion()}, err
}

func (r *Roles) assignments(p identity.Principal, target string, mutating bool) (*application.Assignments, application.Actor, error) {
	if r == nil || r.pool == nil || r.identities == nil || r.catalogue == nil {
		return nil, application.Actor{}, errors.New("authorization is not initialized")
	}
	guard := &assignmentGuard{roleGuard: roleGuard{identities: r.identities, principal: p, catalogue: r.catalogue}, targetID: target}
	uow, err := authpg.NewAssignmentUnitOfWork(r.pool, guard)
	if err != nil {
		return nil, application.Actor{}, err
	}
	if mutating {
		uow.Policy = r.policyHooks()
	}
	service, err := application.NewAssignments(uow, r.catalogue)
	return service, application.Actor{AccountID: p.AccountID(), SessionID: p.SessionID(), AccountVersion: p.AccountVersion()}, err
}

func (r *Roles) GetAssignments(ctx context.Context, p identity.Principal, target string) (AssignmentSet, error) {
	svc, actor, err := r.assignments(p, target, false)
	if err != nil {
		return AssignmentSet{}, err
	}
	version, ids, err := svc.Get(ctx, actor, target)
	if err != nil {
		return AssignmentSet{}, err
	}
	return AssignmentSet{Version: version, RoleIDs: ids}, nil
}

func (r *Roles) ReplaceAssignments(ctx context.Context, p identity.Principal, target string, expected int64, ids []string) (AssignmentSet, error) {
	svc, actor, err := r.assignments(p, target, true)
	if err != nil {
		return AssignmentSet{}, err
	}
	version, changed, err := svc.Replace(ctx, actor, target, expected, ids)
	if err != nil {
		return AssignmentSet{}, err
	}
	// Return a detached, canonical representation of the successfully requested set.
	return AssignmentSet{Version: version, RoleIDs: canonicalIDs(ids), Changed: changed}, nil
}

func (r *Roles) Create(ctx context.Context, p identity.Principal, input RoleInput) (Role, error) {
	svc, actor, err := r.service(p, true)
	if err != nil {
		return Role{}, err
	}
	args, err := convertInput(input)
	if err != nil {
		return Role{}, err
	}
	role, err := svc.Create(ctx, actor, args)
	if err != nil {
		return Role{}, err
	}
	return exportRole(role), nil
}

// List returns roles the caller has role.read and authority to manage. Pages
// are ordered by role ID; an empty NextAfter means no further visible roles.
func (r *Roles) List(ctx context.Context, p identity.Principal, query RoleQuery) (RolePage, error) {
	svc, actor, err := r.service(p, false)
	if err != nil {
		return RolePage{}, err
	}
	page, err := svc.List(ctx, actor, application.RoleQuery{Search: query.Search, After: query.After, Limit: query.Limit})
	if err != nil {
		return RolePage{}, err
	}
	result := RolePage{Roles: make([]Role, len(page.Roles)), NextAfter: page.NextAfter, CanCreate: page.CanCreate, CanUpdate: page.CanUpdate, CanStatus: page.CanStatus, CanDelete: page.CanDelete, Permissions: make([]PermissionDefinition, 0, len(page.Permissions))}
	for _, permission := range page.Permissions {
		requires := make([]string, len(permission.Requires))
		for i, code := range permission.Requires {
			requires[i] = string(code)
		}
		result.Permissions = append(result.Permissions, PermissionDefinition{Code: string(permission.Code), Requires: requires})
	}
	for i, role := range page.Roles {
		result.Roles[i] = exportRole(role)
	}
	return result, nil
}
func (r *Roles) Revise(ctx context.Context, p identity.Principal, id string, version int64, input RoleInput) (Role, error) {
	svc, actor, err := r.service(p, true)
	if err != nil {
		return Role{}, err
	}
	args, err := convertInput(input)
	if err != nil {
		return Role{}, err
	}
	role, err := svc.Revise(ctx, actor, id, version, args)
	if err != nil {
		return Role{}, err
	}
	return exportRole(role), nil
}
func (r *Roles) SetEnabled(ctx context.Context, p identity.Principal, id string, version int64, enabled bool) (Role, error) {
	svc, actor, err := r.service(p, true)
	if err != nil {
		return Role{}, err
	}
	role, err := svc.SetEnabled(ctx, actor, id, version, enabled)
	if err != nil {
		return Role{}, err
	}
	return exportRole(role), nil
}
func (r *Roles) Delete(ctx context.Context, p identity.Principal, id string, version int64) error {
	svc, actor, err := r.service(p, true)
	if err != nil {
		return err
	}
	return svc.Delete(ctx, actor, id, version)
}

func convertInput(input RoleInput) (application.RoleInput, error) {
	scope, err := domain.NewScope(domain.ScopeKind(input.Scope.Kind), input.Scope.Organizations, input.Scope.IncludeDescendants)
	if err != nil {
		return application.RoleInput{}, err
	}
	permissions := make([]domain.PermissionCode, len(input.Permissions))
	for i, p := range input.Permissions {
		permissions[i] = domain.PermissionCode(p)
	}
	return application.RoleInput{Name: input.Name, Permissions: permissions, Scope: scope}, nil
}
func exportRole(role domain.Role) Role {
	permissions := role.Permissions()
	values := make([]string, len(permissions))
	for i, p := range permissions {
		values[i] = string(p)
	}
	scope := role.Scope()
	return Role{ID: role.ID(), Name: role.Name(), Permissions: values, Scope: Scope{Kind: string(scope.Kind()), Organizations: scope.Organizations(), IncludeDescendants: scope.IncludesDescendants()}, Enabled: role.Enabled(), BuiltIn: role.BuiltIn(), Version: role.Version()}
}

type uuidGenerator struct{}

func canonicalIDs(ids []string) []string {
	result := slices.Clone(ids)
	slices.Sort(result)
	return result
}

func (uuidGenerator) NewID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", errors.New("cannot generate role ID")
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}
