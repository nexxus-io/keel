// Package httpapi provides an optional organization management HTTP adapter.
package httpapi

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
	"github.com/nexxus-io/keel/platform/organizationadmin"
	httpadapter "github.com/nexxus-io/keel/platform/organizationadmin/internal/interfaces/http"
)

type Module struct {
	handler *httpadapter.Handler
	ids     *identity.Runtime
	orgs    *organizationadmin.Module
}

func New(ids *identity.Runtime, orgs *organizationadmin.Module) (*Module, error) {
	if ids == nil || orgs == nil || !orgs.UsesIdentity(ids) {
		return nil, errors.New("matching identity and organization administration required")
	}
	h, err := httpadapter.New(&authenticator{ids: ids, orgs: orgs})
	if err != nil {
		return nil, err
	}
	return &Module{handler: h, ids: ids, orgs: orgs}, nil
}
func (*Module) Name() string                           { return "organization-admin-http" }
func (*Module) HTTPPrefix() string                     { return "/api/v1/organizations" }
func (*Module) Requires() []string                     { return []string{"identity", "organization-admin"} }
func (*Module) Start(context.Context) error            { return nil }
func (*Module) Stop(context.Context) error             { return nil }
func (m *Module) DependencyBindings() []module.Module  { return []module.Module{m.ids.Module(), m.orgs} }
func (m *Module) RegisterRoutes(r module.Router) error { return m.handler.Register(r) }

type authenticator struct {
	ids  *identity.Runtime
	orgs *organizationadmin.Module
}

func (a *authenticator) Authenticate(ctx context.Context, token string) (httpadapter.Session, error) {
	p, err := a.ids.Authenticate(ctx, token)
	if errors.Is(err, identity.ErrInvalidSession) {
		return nil, httpadapter.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return &session{orgs: a.orgs, p: p}, nil
}

type session struct {
	orgs *organizationadmin.Module
	p    identity.Principal
}

func (s *session) Create(ctx context.Context, in httpadapter.Input) (httpadapter.Unit, error) {
	u, err := s.orgs.Create(ctx, s.p, organizationadmin.Input{ParentID: in.ParentID, Name: in.Name, Kind: in.Kind, Description: in.Description})
	if err != nil {
		return httpadapter.Unit{}, mapError(err)
	}
	return export(u), nil
}
func (s *session) List(ctx context.Context, q httpadapter.Query) (httpadapter.Page, error) {
	page, err := s.orgs.List(ctx, s.p, organizationadmin.Query{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return httpadapter.Page{}, mapError(err)
	}
	result := httpadapter.Page{Units: make([]httpadapter.Unit, 0, len(page.Units)), NextAfter: page.NextAfter}
	for _, u := range page.Units {
		result.Units = append(result.Units, export(u))
	}
	return result, nil
}
func export(u organizationadmin.Unit) httpadapter.Unit {
	return httpadapter.Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version, ParentHidden: u.ParentHidden, CanCreateChild: u.CanCreateChild, CanUpdate: u.CanUpdate, CanMove: u.CanMove}
}
func mapError(err error) error {
	switch {
	case errors.Is(err, identity.ErrInvalidSession):
		return httpadapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return httpadapter.ErrForbidden
	case errors.Is(err, authorization.ErrInactiveScopeScanLimit):
		return httpadapter.ErrInactiveScopeScanLimit
	case errors.Is(err, authorization.ErrInactivePermissionScope):
		return httpadapter.ErrInactivePermissionScope
	case errors.Is(err, authorization.ErrInvalidTarget), errors.Is(err, organization.ErrInvalidUnit), errors.Is(err, organization.ErrUnitNotFound), errors.Is(err, organization.ErrInvalidMembership), errors.Is(err, organizationadmin.ErrInvalidMembershipInput):
		return httpadapter.ErrInvalidInput
	case errors.Is(err, organization.ErrUnitVersion):
		return httpadapter.ErrUnitVersion
	case errors.Is(err, organization.ErrUnitCycle), errors.Is(err, organization.ErrUnitRoot):
		return httpadapter.ErrInvalidMove
	case errors.Is(err, organizationadmin.ErrMembershipVersion), errors.Is(err, organization.ErrMembershipVersion):
		return httpadapter.ErrMembershipVersion
	case errors.Is(err, organization.ErrInvalidQuery), errors.Is(err, organizationadmin.ErrInvalidQuery):
		return httpadapter.ErrInvalidQuery
	case errors.Is(err, organization.ErrDuplicateUnit):
		return httpadapter.ErrDuplicate
	case errors.Is(err, organizationadmin.ErrQueryTooBroad):
		return httpadapter.ErrQueryTooBroad
	default:
		return err
	}
}

func (s *session) GetMemberships(ctx context.Context, id string) (httpadapter.MembershipSet, error) {
	m, err := s.orgs.GetMemberships(ctx, s.p, id)
	if err != nil {
		return httpadapter.MembershipSet{}, mapError(err)
	}
	return exportMembership(m), nil
}
func (s *session) ReplaceMemberships(ctx context.Context, id string, version int64, in httpadapter.MembershipSelection) (httpadapter.MembershipSet, error) {
	m, err := s.orgs.ReplaceMemberships(ctx, s.p, id, version, organizationadmin.MembershipSelection{Primary: in.Primary, Organizations: in.Organizations})
	if err != nil {
		return httpadapter.MembershipSet{}, mapError(err)
	}
	return exportMembership(m), nil
}
func exportMembership(m organizationadmin.MembershipSet) httpadapter.MembershipSet {
	ids := append([]string{}, m.Organizations...)
	return httpadapter.MembershipSet{Version: m.Version, Primary: m.Primary, Organizations: ids, Changed: m.Changed}
}

// NavigationEntries declares the workbench entry owned by this HTTP adapter.
func (*Module) NavigationEntries() []module.NavigationEntry {
	return []module.NavigationEntry{{ID: "organizations", Title: "组织管理", Path: "/system/organizations", Permission: "org.read", Order: 30}}
}

func (s *session) Update(ctx context.Context, id string, in httpadapter.UpdateInput) (httpadapter.UpdateResult, error) {
	r, err := s.orgs.Update(ctx, s.p, id, organizationadmin.UpdateInput{Name: in.Name, Kind: in.Kind, Description: in.Description, ParentID: in.ParentID, Version: in.Version})
	if err != nil {
		return httpadapter.UpdateResult{}, mapError(err)
	}
	return httpadapter.UpdateResult{ID: r.ID, Version: r.Version}, nil
}
