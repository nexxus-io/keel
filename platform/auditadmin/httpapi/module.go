// Package httpapi exposes the optional audit query adapter.
package httpapi

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/auditadmin"
	"github.com/nexxus-io/keel/platform/auditadmin/internal/application"
	adapter "github.com/nexxus-io/keel/platform/auditadmin/internal/interfaces/http"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
)

type Module struct {
	handler *adapter.Handler
	ids     *identity.Runtime
	admin   *auditadmin.Module
}

func New(ids *identity.Runtime, admin *auditadmin.Module) (*Module, error) {
	if ids == nil || admin == nil || !admin.UsesIdentity(ids) {
		return nil, errors.New("matching identity and audit administration required")
	}
	h, err := adapter.New(&authenticator{ids, admin})
	if err != nil {
		return nil, err
	}
	return &Module{handler: h, ids: ids, admin: admin}, nil
}
func (*Module) Name() string                { return "audit-admin-http" }
func (*Module) HTTPPrefix() string          { return "/api/v1/audit" }
func (*Module) Requires() []string          { return []string{"identity", "audit-admin"} }
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error  { return nil }
func (m *Module) DependencyBindings() []module.Module {
	return []module.Module{m.ids.Module(), m.admin}
}
func (m *Module) RegisterRoutes(r module.Router) error { return m.handler.Register(r) }

func (*Module) NavigationEntries() []module.NavigationEntry {
	return []module.NavigationEntry{{ID: "audit", Title: "操作审计", Path: "/system/audit", Permission: "audit.read", Order: 40}}
}

type authenticator struct {
	ids   *identity.Runtime
	admin *auditadmin.Module
}

func (a *authenticator) Authenticate(ctx context.Context, token string) (adapter.Session, error) {
	p, err := a.ids.Authenticate(ctx, token)
	if errors.Is(err, identity.ErrInvalidSession) {
		return nil, adapter.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return &session{a.admin, p}, nil
}

type session struct {
	admin     *auditadmin.Module
	principal identity.Principal
}

func (s *session) List(ctx context.Context, q application.Query) (application.Page, error) {
	page, err := s.admin.List(ctx, s.principal, auditadmin.Query{ActorID: q.ActorID, Action: q.Action, Before: q.Before, Since: q.Since, Until: q.Until, Limit: q.Limit})
	switch {
	case errors.Is(err, identity.ErrInvalidSession):
		return application.Page{}, adapter.ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return application.Page{}, adapter.ErrForbidden
	case errors.Is(err, auditadmin.ErrInvalidQuery):
		return application.Page{}, adapter.ErrInvalidQuery
	case err != nil:
		return application.Page{}, err
	}
	result := application.Page{Entries: make([]application.Entry, 0, len(page.Entries)), NextBefore: page.NextBefore}
	for _, e := range page.Entries {
		result.Entries = append(result.Entries, application.Entry{ID: e.ID, ActorID: e.ActorID, Action: e.Action, TargetKind: e.TargetKind, TargetID: e.TargetID, OccurredAt: e.OccurredAt})
	}
	return result, nil
}
