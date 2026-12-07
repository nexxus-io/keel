// Package httpapi is an optional navigation HTTP adapter.
package httpapi

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/navigation"
	adapter "github.com/nexxus-io/keel/platform/navigation/internal/interfaces/http"
)

type Module struct {
	h   *adapter.Handler
	ids *identity.Runtime
	nav *navigation.Module
}

func New(ids *identity.Runtime, nav *navigation.Module) (*Module, error) {
	if ids == nil || nav == nil || !nav.UsesIdentity(ids) {
		return nil, errors.New("matching identity and navigation required")
	}
	h, err := adapter.New(&authenticator{ids, nav})
	if err != nil {
		return nil, err
	}
	return &Module{h: h, ids: ids, nav: nav}, nil
}
func (*Module) Name() string                           { return "navigation-http" }
func (*Module) HTTPPrefix() string                     { return "/api/v1/navigation" }
func (*Module) Requires() []string                     { return []string{"identity", "navigation"} }
func (*Module) Start(context.Context) error            { return nil }
func (*Module) Stop(context.Context) error             { return nil }
func (m *Module) DependencyBindings() []module.Module  { return []module.Module{m.ids.Module(), m.nav} }
func (m *Module) RegisterRoutes(r module.Router) error { return m.h.Register(r) }

type authenticator struct {
	ids *identity.Runtime
	nav *navigation.Module
}

func (a *authenticator) Authenticate(ctx context.Context, token string) (adapter.Session, error) {
	p, err := a.ids.Authenticate(ctx, token)
	if errors.Is(err, identity.ErrInvalidSession) {
		return nil, adapter.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return &session{a.nav, p}, nil
}

type session struct {
	nav *navigation.Module
	p   identity.Principal
}

func (s *session) List(ctx context.Context) ([]adapter.Entry, error) {
	entries, err := s.nav.List(ctx, s.p)
	if errors.Is(err, authorization.ErrForbidden) {
		return nil, adapter.ErrForbidden
	}
	if errors.Is(err, identity.ErrInvalidSession) {
		return nil, adapter.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	return export(entries), nil
}
func export(entries []navigation.Entry) []adapter.Entry {
	out := make([]adapter.Entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, adapter.Entry{ID: e.ID, Title: e.Title, Icon: e.Icon, Path: e.Path, Order: e.Order, Children: export(e.Children)})
	}
	return out
}

func mapManageError(err error) error {
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		return adapter.ErrForbidden
	case errors.Is(err, identity.ErrInvalidSession):
		return adapter.ErrUnauthenticated
	case errors.Is(err, navigation.ErrInvalidOverride):
		return adapter.ErrInvalidInput
	case errors.Is(err, navigation.ErrVersionConflict):
		return adapter.ErrVersionConflict
	case errors.Is(err, navigation.ErrNotFound):
		return adapter.ErrNotFound
	default:
		return err
	}
}
func (s *session) ManageList(ctx context.Context) ([]adapter.ManageEntry, error) {
	entries, err := s.nav.ManageList(ctx, s.p)
	if err != nil {
		return nil, mapManageError(err)
	}
	return exportManage(entries), nil
}
func (s *session) Change(ctx context.Context, id string, in adapter.Change) (adapter.ChangeResult, error) {
	r, err := s.nav.Change(ctx, s.p, id, navigation.Change{Title: in.Title, Icon: in.Icon, Order: in.Order, Hidden: in.Hidden, Version: in.Version})
	if err != nil {
		return adapter.ChangeResult{}, mapManageError(err)
	}
	return adapter.ChangeResult{Entry: exportManage([]navigation.Entry{r.Entry})[0], Changed: r.Changed}, nil
}
func (s *session) Reset(ctx context.Context, id string, version int64) (adapter.ChangeResult, error) {
	r, err := s.nav.Reset(ctx, s.p, id, version)
	if err != nil {
		return adapter.ChangeResult{}, mapManageError(err)
	}
	return adapter.ChangeResult{Entry: exportManage([]navigation.Entry{r.Entry})[0], Changed: r.Changed}, nil
}
func exportManage(entries []navigation.Entry) []adapter.ManageEntry {
	out := make([]adapter.ManageEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, adapter.ManageEntry{ID: e.ID, Owner: e.Owner, Title: e.Title, Icon: e.Icon, Path: e.Path, Permission: e.Permission, Order: e.Order, Hidden: e.Hidden, UsingDefault: e.UsingDefault, Version: e.Version, Children: exportManage(e.Children)})
	}
	return out
}
