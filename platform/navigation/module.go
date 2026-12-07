// Package navigation composes immutable, module-contributed navigation.
package navigation

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/navigation/internal/application"
	"github.com/nexxus-io/keel/platform/navigation/internal/domain"
	navpg "github.com/nexxus-io/keel/platform/navigation/internal/infrastructure/postgres"
)

var ErrUnavailable = errors.New("navigation module unavailable")
var ErrInvalidCatalogue = domain.ErrInvalid
var ErrInvalidOverride = domain.ErrInvalidOverride
var ErrVersionConflict = domain.ErrVersion
var ErrNotFound = domain.ErrNotFound

func Migrate(ctx context.Context, pool *pgxpool.Pool) error { return navpg.Migrate(ctx, pool) }
func Check(ctx context.Context, pool *pgxpool.Pool) error   { return navpg.Check(ctx, pool) }

type Entry struct {
	ID, Title, Icon, Path, Permission string
	Order                             int
	Owner                             string
	Hidden                            bool
	UsingDefault                      bool
	Version                           int64
	Children                          []Entry
}
type Contribution struct {
	Owner   string
	Entries []Entry
}
type Module struct {
	ids       *identity.Runtime
	auth      *authorization.Module
	catalogue *domain.Catalogue
	pool      *pgxpool.Pool
	requires  []string
	bindings  []module.Module
	state     atomic.Uint32
}

// New accepts contributions only from modules assembled into this host. The
// owner names also become host dependencies, so an omitted owner fails startup.
func New(pool *pgxpool.Pool, ids *identity.Runtime, auth *authorization.Module, enabled []module.Module, contributions []Contribution) (*Module, error) {
	if pool == nil || ids == nil || !ids.UsesPool(pool) || auth == nil || !auth.UsesIdentity(ids) {
		return nil, errors.New("matching identity and authorization required")
	}
	names := map[string]bool{}
	available := map[string]module.Module{}
	for _, m := range enabled {
		if m == nil {
			return nil, errors.New("nil module")
		}
		if names[m.Name()] {
			return nil, errors.New("duplicate module")
		}
		names[m.Name()] = true
		available[m.Name()] = m
	}
	imported := make([]domain.Contribution, 0, len(contributions))
	for _, c := range contributions {
		entries, err := importEntries(c.Entries, 1, new(int))
		if err != nil {
			return nil, err
		}
		imported = append(imported, domain.Contribution{Owner: c.Owner, Entries: entries})
	}
	catalogue, err := domain.New(imported, names, auth.ValidatePermission)
	if err != nil {
		return nil, err
	}
	dependencies := map[string]bool{"identity": true, "authorization": true}
	for _, owner := range catalogue.Owners() {
		// A contribution attributed to a core dependency must come from the
		// exact injected instance, not a same-named lookalike.
		if owner == "identity" || owner == "authorization" {
			expected := module.Module(auth)
			if owner == "identity" {
				expected = ids.Module()
			}
			contributor := available[owner]
			if contributor == nil || reflect.ValueOf(contributor).Kind() != reflect.Pointer || contributor != expected {
				return nil, errors.New("navigation contributor does not match injected dependency")
			}
		}
		dependencies[owner] = true
	}
	requires := make([]string, 0, len(dependencies))
	for name := range dependencies {
		requires = append(requires, name)
	}
	sort.Strings(requires)
	bindings := make([]module.Module, 0, len(requires))
	for _, name := range requires {
		switch name {
		case "identity":
			bindings = append(bindings, ids.Module())
		case "authorization":
			bindings = append(bindings, auth)
		default:
			bindings = append(bindings, available[name])
		}
	}
	return &Module{ids: ids, auth: auth, catalogue: catalogue, requires: requires, bindings: bindings, pool: pool}, nil
}
func importEntries(entries []Entry, depth int, count *int) ([]domain.Entry, error) {
	if depth > 8 && len(entries) > 0 {
		return nil, ErrInvalidCatalogue
	}
	out := make([]domain.Entry, 0, len(entries))
	for _, e := range entries {
		*count = *count + 1
		if *count > 1000 {
			return nil, ErrInvalidCatalogue
		}
		children, err := importEntries(e.Children, depth+1, count)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.Entry{ID: e.ID, Title: e.Title, Icon: e.Icon, Path: e.Path, Permission: e.Permission, Order: e.Order, Children: children})
	}
	return out, nil
}
func exportEntries(entries []domain.Entry) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, Entry{ID: e.ID, Title: e.Title, Icon: e.Icon, Path: e.Path, Permission: e.Permission, Order: e.Order, Owner: e.Owner, Hidden: e.Hidden, UsingDefault: e.UsingDefault, Version: e.Version, Children: exportEntries(e.Children)})
	}
	return out
}
func (*Module) Name() string         { return "navigation" }
func (*Module) HTTPPrefix() string   { return "" }
func (m *Module) Requires() []string { return append([]string(nil), m.requires...) }
func (m *Module) DependencyBindings() []module.Module {
	return append([]module.Module(nil), m.bindings...)
}
func (*Module) RegisterRoutes(module.Router) error { return nil }
func (m *Module) UsesIdentity(ids *identity.Runtime) bool {
	return m != nil && m.ids == ids && ids != nil
}
func (m *Module) Start(ctx context.Context) error {
	if m == nil || !m.state.CompareAndSwap(0, 3) {
		return ErrUnavailable
	}
	if err := m.auth.Ready(ctx); err != nil {
		m.state.Store(2)
		return err
	}
	if err := Check(ctx, m.pool); err != nil {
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
	if m == nil || m.state.Load() != 1 {
		return ErrUnavailable
	}
	if err := m.auth.Ready(ctx); err != nil {
		return err
	}
	if err := Check(ctx, m.pool); err != nil {
		return err
	}
	if m.state.Load() != 1 {
		return ErrUnavailable
	}
	return nil
}
func (m *Module) List(ctx context.Context, p identity.Principal) ([]Entry, error) {
	if err := m.Ready(ctx); err != nil {
		return nil, err
	}
	s, err := application.New(runner{m.auth, p}, m.catalogue)
	if err != nil {
		return nil, err
	}
	entries, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	return exportEntries(entries), nil
}

type runner struct {
	auth *authorization.Module
	p    identity.Principal
}

func (r runner) Within(ctx context.Context, fn func(application.Transaction) error) error {
	return r.auth.WithinResourceWrite(ctx, r.p, func(tx authorization.SQLTransaction, d *authorization.Decision) error { return fn(transaction{d, tx}) })
}

type transaction struct {
	d  *authorization.Decision
	tx authorization.SQLTransaction
}

func (t transaction) Begin(ctx context.Context) error { return t.d.BeginNavigation(ctx) }
func (t transaction) CanShow(ctx context.Context, p string) (bool, error) {
	return t.d.CanShowNavigation(ctx, p)
}
func (t transaction) Audit(ctx context.Context) error { return t.d.RecordNavigation(ctx) }

func (t transaction) BeginManage(ctx context.Context) error {
	return t.d.RequireGlobal(ctx, "navigation.manage")
}
func (t transaction) Load(ctx context.Context, keys []domain.Key) (map[string]domain.Override, error) {
	if err := navpg.Lock(ctx, t.tx); err != nil {
		return nil, err
	}
	return navpg.Load(ctx, t.tx, keys)
}
func (t transaction) Save(ctx context.Context, o domain.Override, expected int64) error {
	return navpg.Save(ctx, t.tx, o, expected)
}
func (t transaction) AuditManage(ctx context.Context, id string) error {
	return t.d.RecordSuccess(ctx, "navigation.manage", "navigation", id)
}
func (t transaction) AuditReset(ctx context.Context, id string) error {
	return t.d.RecordNavigationReset(ctx, id)
}

type Change struct {
	Title, Icon string
	Order       int
	Hidden      bool
	Version     int64
}
type ChangeResult struct {
	Entry   Entry
	Changed bool
}

func (m *Module) ManageList(ctx context.Context, p identity.Principal) ([]Entry, error) {
	if err := m.Ready(ctx); err != nil {
		return nil, err
	}
	s, err := application.New(runner{m.auth, p}, m.catalogue)
	if err != nil {
		return nil, err
	}
	entries, err := s.ManageList(ctx)
	if err != nil {
		return nil, err
	}
	return exportEntries(entries), nil
}
func (m *Module) Change(ctx context.Context, p identity.Principal, id string, in Change) (ChangeResult, error) {
	if err := m.Ready(ctx); err != nil {
		return ChangeResult{}, err
	}
	s, err := application.New(runner{m.auth, p}, m.catalogue)
	if err != nil {
		return ChangeResult{}, err
	}
	r, err := s.Change(ctx, id, application.Change{Title: in.Title, Icon: in.Icon, Order: in.Order, Hidden: in.Hidden, Version: in.Version})
	if err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Entry: exportEntries([]domain.Entry{r.Entry})[0], Changed: r.Changed}, nil
}

func (m *Module) Reset(ctx context.Context, p identity.Principal, id string, version int64) (ChangeResult, error) {
	if err := m.Ready(ctx); err != nil {
		return ChangeResult{}, err
	}
	s, err := application.New(runner{m.auth, p}, m.catalogue)
	if err != nil {
		return ChangeResult{}, err
	}
	r, err := s.Reset(ctx, id, version)
	if err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Entry: exportEntries([]domain.Entry{r.Entry})[0], Changed: r.Changed}, nil
}
