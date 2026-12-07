// Package organizationadmin composes secured organization management.
package organizationadmin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/organization"
	"github.com/nexxus-io/keel/platform/organizationadmin/internal/application"
)

var ErrUnavailable = errors.New("organization administration module unavailable")
var ErrInvalidQuery = application.ErrInvalidQuery
var ErrQueryTooBroad = application.ErrQueryTooBroad

type Unit struct {
	ID, ParentID, Name, Kind, Description string
	Version                               int64
	ParentHidden                          bool
	CanCreateChild, CanUpdate, CanMove    bool
}
type Input struct{ ParentID, Name, Kind, Description string }
type Query struct {
	Search, After string
	Limit         int
}
type Page struct {
	Units     []Unit
	NextAfter string
}
type Module struct {
	ids   *identity.Runtime
	auth  *authorization.Module
	state atomic.Uint32
}

func New(ids *identity.Runtime, auth *authorization.Module) (*Module, error) {
	if ids == nil || auth == nil || !auth.UsesIdentity(ids) {
		return nil, errors.New("matching identity and authorization are required")
	}
	return &Module{ids: ids, auth: auth}, nil
}
func (*Module) Name() string                          { return "organization-admin" }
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
func (m *Module) Create(ctx context.Context, p identity.Principal, in Input) (Unit, error) {
	if err := m.Ready(ctx); err != nil {
		return Unit{}, err
	}
	s, err := application.New(runner{m.auth, p})
	if err != nil {
		return Unit{}, err
	}
	u, err := s.Create(ctx, application.Input{ParentID: in.ParentID, Name: in.Name, Kind: in.Kind, Description: in.Description})
	if err != nil {
		return Unit{}, err
	}
	return exportUnit(u), nil
}
func (m *Module) List(ctx context.Context, p identity.Principal, q Query) (Page, error) {
	if err := m.Ready(ctx); err != nil {
		return Page{}, err
	}
	s, err := application.New(runner{m.auth, p})
	if err != nil {
		return Page{}, err
	}
	page, err := s.List(ctx, application.Query{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return Page{}, err
	}
	result := Page{Units: make([]Unit, 0, len(page.Units)), NextAfter: page.NextAfter}
	for _, u := range page.Units {
		result.Units = append(result.Units, exportUnit(u))
	}
	return result, nil
}
func exportUnit(u application.Unit) Unit {
	return Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version, ParentHidden: u.ParentHidden, CanCreateChild: u.CanCreateChild, CanUpdate: u.CanUpdate, CanMove: u.CanMove}
}

type runner struct {
	auth *authorization.Module
	p    identity.Principal
}

func (r runner) Within(ctx context.Context, fn func(application.Transaction) error) error {
	return r.auth.WithinResourceWrite(ctx, r.p, func(tx authorization.SQLTransaction, d *authorization.Decision) error {
		return fn(transaction{tx: tx, d: d})
	})
}

type transaction struct {
	tx authorization.SQLTransaction
	d  *authorization.Decision
}

func (t transaction) AuthorizeParent(ctx context.Context, id string) error {
	return t.d.Require(ctx, "org.create", authorization.Target{OrganizationID: id})
}
func (t transaction) Create(ctx context.Context, in application.Input) (application.Unit, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return application.Unit{}, errors.New("cannot generate organization ID")
	}
	raw[6] = (raw[6] & 15) | 64
	raw[8] = (raw[8] & 63) | 128
	id := fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])
	u, err := organization.CreateUnitInTransaction(ctx, t.tx, organization.UnitInput{ID: id, ParentID: in.ParentID, Name: in.Name, Kind: in.Kind, Description: in.Description})
	if err != nil {
		return application.Unit{}, err
	}
	return application.Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version}, nil
}
func (t transaction) AuditCreate(ctx context.Context, id string) error {
	return t.d.RecordSuccess(ctx, "org.create", "organization", id)
}
func (t transaction) BeginList(ctx context.Context) error { return t.d.BeginOrganizationList(ctx) }
func (t transaction) Candidates(ctx context.Context, q application.Query) ([]application.Unit, error) {
	units, err := organization.ListUnitsInTransaction(ctx, t.tx, organization.UnitQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return nil, err
	}
	result := make([]application.Unit, 0, len(units))
	for _, u := range units {
		result = append(result, application.Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version})
	}
	return result, nil
}
func (t transaction) CanRead(ctx context.Context, id string) (bool, error) {
	return t.d.CanReadOrganization(ctx, id)
}
func (t transaction) Actions(ctx context.Context, u application.Unit) (bool, bool, bool, error) {
	r, err := t.d.ListedOrganizationActions(ctx, u.ID, u.ParentID == "" && !u.ParentHidden)
	return r.CreateChild, r.Update, r.Move, err
}
func (t transaction) AuditList(ctx context.Context) error {
	return t.d.RecordSuccess(ctx, "org.read", "organization_collection", "all")
}

var ErrInvalidMembershipInput = application.ErrInvalidMembershipInput
var ErrMembershipVersion = application.ErrMembershipVersion

type MembershipSelection struct {
	Primary       string
	Organizations []string
}
type MembershipSet struct {
	Version       int64
	Primary       string
	Organizations []string
	Changed       bool
}

// GetMemberships and ReplaceMemberships operate on another enabled, ordinary
// account. Authorization checks all old/new organizations and assigned roles.
func (m *Module) GetMemberships(ctx context.Context, p identity.Principal, id string) (MembershipSet, error) {
	if err := m.Ready(ctx); err != nil {
		return MembershipSet{}, err
	}
	service, err := application.NewMembershipService(runner{m.auth, p})
	if err != nil {
		return MembershipSet{}, err
	}
	result, err := service.Get(ctx, id)
	if err != nil {
		return MembershipSet{}, err
	}
	return exportMembership(result), nil
}
func (m *Module) ReplaceMemberships(ctx context.Context, p identity.Principal, id string, version int64, selection MembershipSelection) (MembershipSet, error) {
	if err := m.Ready(ctx); err != nil {
		return MembershipSet{}, err
	}
	service, err := application.NewMembershipService(runner{m.auth, p})
	if err != nil {
		return MembershipSet{}, err
	}
	result, err := service.Replace(ctx, id, version, application.MembershipSelection{Primary: selection.Primary, Organizations: selection.Organizations})
	if err != nil {
		return MembershipSet{}, err
	}
	return exportMembership(result), nil
}
func exportMembership(m application.MembershipSet) MembershipSet {
	return MembershipSet{Version: m.Version, Primary: m.Primary, Organizations: m.Organizations, Changed: m.Changed}
}

type membershipTransaction struct {
	tx     authorization.SQLTransaction
	d      *authorization.AccountMembershipDecision
	target string
}

func (r runner) WithinMembership(ctx context.Context, id string, fn func(application.MembershipTransaction) error) error {
	return r.auth.WithinAccountMembershipWrite(ctx, r.p, id, func(tx authorization.SQLTransaction, d *authorization.AccountMembershipDecision) error {
		return fn(membershipTransaction{tx: tx, d: d, target: id})
	})
}
func (t membershipTransaction) AuthorizeRead(ctx context.Context) (application.MembershipSet, error) {
	m, err := t.d.AuthorizeRead(ctx)
	if err != nil {
		return application.MembershipSet{}, err
	}
	return importMembership(m), nil
}
func (t membershipTransaction) AuthorizeReplace(ctx context.Context, s application.MembershipSelection) (application.MembershipSet, application.MembershipSelection, error) {
	current, normalized, err := t.d.AuthorizeReplace(ctx, organization.MembershipSelection{Primary: s.Primary, Organizations: s.Organizations})
	if err != nil {
		return application.MembershipSet{}, application.MembershipSelection{}, err
	}
	return importMembership(current), application.MembershipSelection{Primary: normalized.Primary, Organizations: normalized.Organizations}, nil
}
func (t membershipTransaction) Replace(ctx context.Context, version int64, s application.MembershipSelection) (application.MembershipSet, error) {
	m, err := organization.ReplaceMembershipsInTransaction(ctx, t.tx, t.target, version, organization.MembershipSelection{Primary: s.Primary, Organizations: s.Organizations})
	if err != nil {
		return application.MembershipSet{}, err
	}
	return importMembership(m), nil
}
func (t membershipTransaction) AuditRead(ctx context.Context) error { return t.d.RecordRead(ctx) }
func (t membershipTransaction) AuditReplace(ctx context.Context, changed bool) error {
	return t.d.RecordReplace(ctx, changed)
}
func importMembership(m organization.MembershipSet) application.MembershipSet {
	return application.MembershipSet{Version: m.Version, Primary: m.Primary, Organizations: m.Organizations, Changed: m.Changed}
}

type UpdateInput struct {
	Name, Kind, Description string
	ParentID                *string
	Version                 int64
}
type UpdateResult struct {
	ID      string
	Version int64
}

func (m *Module) Update(ctx context.Context, p identity.Principal, id string, in UpdateInput) (UpdateResult, error) {
	if err := m.Ready(ctx); err != nil {
		return UpdateResult{}, err
	}
	service, err := application.New(runner{m.auth, p})
	if err != nil {
		return UpdateResult{}, err
	}
	r, err := service.Update(ctx, id, application.UpdateInput{Name: in.Name, Kind: in.Kind, Description: in.Description, ParentID: in.ParentID, Version: in.Version})
	if err != nil {
		return UpdateResult{}, err
	}
	return UpdateResult{ID: r.ID, Version: r.Version}, nil
}
func (t transaction) AuthorizeUpdate(ctx context.Context, id string) error {
	return t.d.Require(ctx, "org.update", authorization.Target{OrganizationID: id})
}
func (t transaction) LoadUnit(ctx context.Context, id string) (application.Unit, error) {
	u, err := organization.GetUnitInTransaction(ctx, t.tx, id)
	if err != nil {
		return application.Unit{}, err
	}
	return application.Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version}, nil
}
func (t transaction) AuthorizeMove(ctx context.Context) error {
	return t.d.RequireGlobal(ctx, "org.move")
}
func (t transaction) CheckMoveImpact(ctx context.Context, id, oldParent, newParent string) error {
	return t.d.CheckInactiveOrganizationMove(ctx, id, oldParent, newParent)
}
func (t transaction) ReviseUnit(ctx context.Context, id string, in application.UpdateInput) (application.Unit, error) {
	u, err := organization.ReviseUnitInTransaction(ctx, t.tx, id, in.Version, organization.UnitInput{ParentID: *in.ParentID, Name: in.Name, Kind: in.Kind, Description: in.Description})
	if err != nil {
		return application.Unit{}, err
	}
	return application.Unit{ID: u.ID, ParentID: u.ParentID, Name: u.Name, Kind: u.Kind, Description: u.Description, Version: u.Version}, nil
}
func (t transaction) AuditUpdate(ctx context.Context, id string, moved bool) error {
	if err := t.d.RecordSuccess(ctx, "org.update", "organization", id); err != nil {
		return err
	}
	if moved {
		return t.d.RecordSuccess(ctx, "org.move", "organization", id)
	}
	return nil
}
