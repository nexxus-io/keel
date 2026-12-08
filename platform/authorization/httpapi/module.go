// Package httpapi provides an optional HTTP adapter for authorization management.
package httpapi

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	authhttp "github.com/nexxus-io/keel/platform/authorization/internal/interfaces/http"
	"github.com/nexxus-io/keel/platform/identity"
)

type Module struct {
	handler  *authhttp.Handler
	ids      *identity.Runtime
	provider *authorization.Module
}

// New explicitly binds the same identity runtime and authorization provider
// used by the host. Neither the adapter nor its handler holds database access.
func New(identities *identity.Runtime, provider *authorization.Module) (*Module, error) {
	if identities == nil || provider == nil || !provider.UsesIdentity(identities) {
		return nil, errors.New("matching identity and authorization are required")
	}
	h, err := authhttp.New(&reader{identities: identities, roles: provider.Service()})
	if err != nil {
		return nil, err
	}
	return &Module{handler: h, ids: identities, provider: provider}, nil
}
func (*Module) Name() string                { return "authorization-http" }
func (*Module) HTTPPrefix() string          { return "/api/v1/authorization" }
func (*Module) Requires() []string          { return []string{"identity", "authorization"} }
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error  { return nil }
func (m *Module) DependencyBindings() []module.Module {
	return []module.Module{m.ids.Module(), m.provider}
}
func (m *Module) RegisterRoutes(r module.Router) error {
	if err := m.handler.Register(r); err != nil {
		return err
	}
	if m.ids.PolicyState() == nil {
		return nil
	}
	return r.Handle(http.MethodGet, "/permissions", m.ids.Middleware(), m.permissions)
}
func (m *Module) permissions(c *gin.Context) {
	ctx := c.Request.Context()
	p, err := m.ids.CurrentPrincipal(ctx)
	var grants []string
	if err == nil {
		grants, err = m.provider.EffectivePermissions(ctx, p)
	}
	switch {
	case errors.Is(err, identity.ErrInvalidSession):
		c.JSON(401, gin.H{"code": "unauthenticated"})
	case errors.Is(err, authorization.ErrForbidden):
		c.JSON(403, gin.H{"code": "forbidden"})
	case err != nil:
		c.JSON(503, gin.H{"code": "authorization_unavailable"})
	default:
		c.JSON(200, gin.H{"permissions": grants})
	}
}

type reader struct {
	identities *identity.Runtime
	roles      authorization.Service
}

func (r *reader) Authenticate(ctx context.Context, token string) (authhttp.Session, error) {
	p, err := r.identities.Authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, identity.ErrInvalidSession) {
			return nil, authhttp.ErrUnauthenticated
		}
		return nil, err
	}
	return &session{roles: r.roles, principal: p}, nil
}

type session struct {
	roles     authorization.Service
	principal identity.Principal
}

func (s *session) ListRoles(ctx context.Context, q authhttp.Query) (authhttp.Page, error) {
	page, err := s.roles.List(ctx, s.principal, authorization.RoleQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return authhttp.Page{}, mapError(err)
	}
	result := authhttp.Page{Roles: make([]authhttp.Role, 0, len(page.Roles)), NextAfter: page.NextAfter, CanCreate: page.CanCreate, CanUpdate: page.CanUpdate, CanStatus: page.CanStatus, CanDelete: page.CanDelete, Permissions: make([]authhttp.PermissionDefinition, 0, len(page.Permissions))}
	for _, permission := range page.Permissions {
		requires := permission.Requires
		if requires == nil {
			requires = []string{}
		}
		result.Permissions = append(result.Permissions, authhttp.PermissionDefinition{Code: permission.Code, Requires: requires})
	}
	for _, role := range page.Roles {
		result.Roles = append(result.Roles, exportRole(role))
	}
	return result, nil
}

func (s *session) CreateRole(ctx context.Context, input authhttp.RoleInput) (authhttp.Role, error) {
	r, err := s.roles.Create(ctx, s.principal, convertInput(input))
	if err != nil {
		return authhttp.Role{}, mapError(err)
	}
	return exportRole(r), nil
}
func (s *session) ReviseRole(ctx context.Context, id string, version int64, input authhttp.RoleInput) (authhttp.Role, error) {
	r, err := s.roles.Revise(ctx, s.principal, id, version, convertInput(input))
	if err != nil {
		return authhttp.Role{}, mapError(err)
	}
	return exportRole(r), nil
}
func (s *session) SetRoleEnabled(ctx context.Context, id string, version int64, enabled bool) (authhttp.Role, error) {
	r, err := s.roles.SetEnabled(ctx, s.principal, id, version, enabled)
	if err != nil {
		return authhttp.Role{}, mapError(err)
	}
	return exportRole(r), nil
}
func (s *session) DeleteRole(ctx context.Context, id string, version int64) error {
	return mapError(s.roles.Delete(ctx, s.principal, id, version))
}
func (s *session) GetAssignments(ctx context.Context, id string) (authhttp.AssignmentSet, error) {
	result, err := s.roles.GetAssignments(ctx, s.principal, id)
	if err != nil {
		return authhttp.AssignmentSet{}, mapError(err)
	}
	return exportAssignments(result, false), nil
}
func (s *session) ReplaceAssignments(ctx context.Context, id string, version int64, roles []string) (authhttp.AssignmentSet, error) {
	result, err := s.roles.ReplaceAssignments(ctx, s.principal, id, version, roles)
	if err != nil {
		return authhttp.AssignmentSet{}, mapError(err)
	}
	return exportAssignments(result, true), nil
}
func exportAssignments(result authorization.AssignmentSet, includeChanged bool) authhttp.AssignmentSet {
	ids := result.RoleIDs
	if ids == nil {
		ids = []string{}
	}
	set := authhttp.AssignmentSet{Version: result.Version, RoleIDs: ids}
	if includeChanged {
		set.Changed = &result.Changed
	}
	return set
}
func convertInput(input authhttp.RoleInput) authorization.RoleInput {
	return authorization.RoleInput{Name: input.Name, Permissions: input.Permissions, Scope: authorization.Scope{Kind: input.Scope.Kind, Organizations: input.Scope.Organizations, IncludeDescendants: input.Scope.IncludeDescendants}}
}
func exportRole(role authorization.Role) authhttp.Role {
	orgs := role.Scope.Organizations
	if orgs == nil {
		orgs = []string{}
	}
	permissions := role.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	return authhttp.Role{ID: role.ID, Name: role.Name, Permissions: permissions, Scope: authhttp.Scope{Kind: role.Scope.Kind, Organizations: orgs, IncludeDescendants: role.Scope.IncludeDescendants}, Enabled: role.Enabled, BuiltIn: role.BuiltIn, Version: role.Version}
}
func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrInvalidSession):
		return authhttp.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return authhttp.ErrForbidden
	case errors.Is(err, authorization.ErrInvalidRoleQuery):
		return authhttp.ErrInvalidQuery
	case errors.Is(err, authorization.ErrRoleQueryTooBroad):
		return authhttp.ErrQueryTooBroad
	case errors.Is(err, authorization.ErrInvalidRole), errors.Is(err, authorization.ErrInvalidScope), errors.Is(err, authorization.ErrInvalidPermission), errors.Is(err, authorization.ErrUnknownPermission), errors.Is(err, authorization.ErrDuplicatePermission), errors.Is(err, authorization.ErrInvalidOrganizations), errors.Is(err, authorization.ErrInvalidAssignments):
		return authhttp.ErrInvalidInput
	case errors.Is(err, authorization.ErrInactivePermissionScope):
		return authhttp.ErrInactivePermissionScope
	case errors.Is(err, authorization.ErrInactiveRolePermissions):
		return authhttp.ErrInactiveRolePermissions
	case errors.Is(err, authorization.ErrRolePermissionState):
		return authhttp.ErrRolePermissionState
	case errors.Is(err, authorization.ErrRoleNotFound):
		return authhttp.ErrNotFound
	case errors.Is(err, authorization.ErrVersionConflict):
		return authhttp.ErrVersionConflict
	case errors.Is(err, authorization.ErrProtectedRole):
		return authhttp.ErrProtectedRole
	case errors.Is(err, authorization.ErrRoleAssigned):
		return authhttp.ErrRoleAssigned
	case errors.Is(err, authorization.ErrRoleNameTaken):
		return authhttp.ErrRoleNameTaken
	case errors.Is(err, authorization.ErrDisabledRoleAssignment):
		return authhttp.ErrDisabledRole
	default:
		return err
	}
}

// NavigationEntries declares the workbench entry owned by this HTTP adapter.
func (*Module) NavigationEntries() []module.NavigationEntry {
	return []module.NavigationEntry{{ID: "roles", Title: "角色管理", Path: "/system/roles", Permission: "role.read", Order: 20}}
}
