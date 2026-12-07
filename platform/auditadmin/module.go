// Package auditadmin composes globally authorized audit queries.
package auditadmin

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/auditadmin/internal/application"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"sync/atomic"
	"time"
)

var ErrUnavailable = errors.New("audit administration unavailable")
var ErrInvalidQuery = audit.ErrInvalidQuery

type Query struct {
	ActorID, Action string
	Before          int64
	Since, Until    *time.Time
	Limit           int
}
type Entry struct {
	ID                                    int64
	ActorID, Action, TargetKind, TargetID string
	OccurredAt                            time.Time
}
type Page struct {
	Entries    []Entry
	NextBefore int64
}
type Module struct {
	ids   *identity.Runtime
	auth  *authorization.Module
	state atomic.Uint32
}

func New(ids *identity.Runtime, auth *authorization.Module) (*Module, error) {
	if ids == nil || auth == nil || !auth.UsesIdentity(ids) {
		return nil, errors.New("matching identity and authorization required")
	}
	return &Module{ids: ids, auth: auth}, nil
}
func (*Module) Name() string                          { return "audit-admin" }
func (*Module) HTTPPrefix() string                    { return "" }
func (*Module) Requires() []string                    { return []string{"identity", "authorization"} }
func (m *Module) DependencyBindings() []module.Module { return []module.Module{m.ids.Module(), m.auth} }
func (*Module) RegisterRoutes(module.Router) error    { return nil }
func (m *Module) UsesIdentity(ids *identity.Runtime) bool {
	return m != nil && ids != nil && m.ids == ids
}
func (m *Module) Start(ctx context.Context) error {
	if m == nil || m.ids == nil || m.auth == nil || !m.state.CompareAndSwap(0, 3) {
		return ErrUnavailable
	}
	if err := m.auth.Ready(ctx); err != nil {
		m.state.Store(2)
		return err
	}
	if err := ctx.Err(); err != nil {
		m.state.Store(2)
		return err
	}
	if !m.state.CompareAndSwap(3, 1) {
		return ErrUnavailable
	}
	return nil
}
func (m *Module) Stop(context.Context) error {
	if m != nil {
		m.state.Store(2)
	}
	return nil
}
func (m *Module) Ready(ctx context.Context) error {
	if m == nil || m.ids == nil || m.auth == nil || m.state.Load() != 1 {
		return ErrUnavailable
	}
	if err := m.auth.Ready(ctx); err != nil {
		return err
	}
	if m.state.Load() != 1 {
		return ErrUnavailable
	}
	return nil
}
func (m *Module) List(ctx context.Context, p identity.Principal, q Query) (Page, error) {
	if err := m.Ready(ctx); err != nil {
		return Page{}, err
	}
	svc, err := application.New(runner{m.auth, p})
	if err != nil {
		return Page{}, err
	}
	page, err := svc.List(ctx, application.Query{ActorID: q.ActorID, Action: q.Action, Before: q.Before, Since: q.Since, Until: q.Until, Limit: q.Limit})
	if err != nil {
		return Page{}, err
	}
	result := Page{Entries: make([]Entry, 0, len(page.Entries)), NextBefore: page.NextBefore}
	for _, e := range page.Entries {
		result.Entries = append(result.Entries, Entry{ID: e.ID, ActorID: e.ActorID, Action: e.Action, TargetKind: e.TargetKind, TargetID: e.TargetID, OccurredAt: e.OccurredAt})
	}
	return result, nil
}

type runner struct {
	auth      *authorization.Module
	principal identity.Principal
}

func (r runner) Within(ctx context.Context, fn func(application.Transaction) error) error {
	return r.auth.WithinResourceWrite(ctx, r.principal, func(tx authorization.SQLTransaction, d *authorization.Decision) error { return fn(transaction{tx, d}) })
}

type transaction struct {
	tx authorization.SQLTransaction
	d  *authorization.Decision
}

func (t transaction) Authorize(ctx context.Context) error {
	return t.d.RequireGlobal(ctx, "audit.read")
}
func (t transaction) List(ctx context.Context, q application.Query) ([]application.Entry, error) {
	list, err := audit.ListInTransaction(ctx, t.tx, audit.Query{ActorID: q.ActorID, Action: q.Action, Before: q.Before, Since: q.Since, Until: q.Until, Limit: q.Limit})
	if err != nil {
		return nil, err
	}
	result := make([]application.Entry, 0, len(list))
	for _, e := range list {
		result = append(result, application.Entry{ID: e.ID, ActorID: e.ActorID, Action: e.Action, TargetKind: e.TargetKind, TargetID: e.TargetID, OccurredAt: e.OccurredAt})
	}
	return result, nil
}
func (t transaction) Audit(ctx context.Context) error {
	return t.d.RecordSuccess(ctx, "audit.read", "audit_collection", "all")
}
