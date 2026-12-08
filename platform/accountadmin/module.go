// Package accountadmin composes secured ordinary-account administration.
package accountadmin

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/accountadmin/internal/application"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
)

var ErrUnavailable = errors.New("account administration module unavailable")

type Account struct{ ID, Login string }

type Module struct {
	identities    *identity.Runtime
	authorization *authorization.Module
	state         atomic.Uint32
}

func New(identities *identity.Runtime, auth *authorization.Module) (*Module, error) {
	if identities == nil || auth == nil || !auth.UsesIdentity(identities) {
		return nil, errors.New("matching identity and authorization are required")
	}
	return &Module{identities: identities, authorization: auth}, nil
}
func (*Module) Name() string       { return "account-admin" }
func (*Module) HTTPPrefix() string { return "" }
func (*Module) Requires() []string { return []string{"identity", "authorization"} }
func (m *Module) DependencyBindings() []module.Module {
	return []module.Module{m.identities.Module(), m.authorization}
}
func (*Module) RegisterRoutes(module.Router) error { return nil }

// UsesIdentity lets adapters reject mismatched identity instances at assembly.
func (m *Module) UsesIdentity(identities *identity.Runtime) bool {
	return m != nil && identities != nil && m.identities == identities
}
func (m *Module) Start(ctx context.Context) error {
	if m == nil || m.identities == nil || m.authorization == nil || !m.state.CompareAndSwap(0, 3) {
		return ErrUnavailable
	}
	if err := m.authorization.Ready(ctx); err != nil {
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
	if m == nil || m.identities == nil || m.authorization == nil || m.state.Load() != 1 {
		return ErrUnavailable
	}
	if err := m.authorization.Ready(ctx); err != nil {
		return err
	}
	if m.state.Load() != 1 {
		return ErrUnavailable
	}
	return nil
}

// Create makes an ordinary enabled account that must change its initial
// password. It never creates a super-admin or assigns any role or organization.
// The password is supplied by the trusted caller and must not be logged.
func (m *Module) Create(ctx context.Context, p identity.Principal, login, secret string) (Account, error) {
	if err := m.Ready(ctx); err != nil {
		return Account{}, err
	}
	creator, err := application.NewCreator(preparer{m.identities}, runner{m.authorization, m.identities, p})
	if err != nil {
		return Account{}, err
	}
	created, err := creator.Create(ctx, login, secret)
	if err != nil {
		return Account{}, err
	}
	return Account{ID: created.ID, Login: created.Login}, nil
}

type preparer struct{ identity *identity.Runtime }

func (p preparer) Prepare(login, secret string) (application.Prepared, error) {
	return p.identity.PrepareAccount(login, secret)
}

type runner struct {
	auth      *authorization.Module
	identity  *identity.Runtime
	principal identity.Principal
}

func (r runner) Within(ctx context.Context, fn func(application.Transaction) error) error {
	return r.auth.WithinResourceWrite(ctx, r.principal, func(tx authorization.SQLTransaction, d *authorization.Decision) error {
		return fn(transaction{tx: tx, decision: d, identity: r.identity})
	})
}

type transaction struct {
	tx       authorization.SQLTransaction
	decision *authorization.Decision
	identity *identity.Runtime
}

func (t transaction) AuthorizeCreate(ctx context.Context) error {
	return t.decision.RequireGlobal(ctx, "user.create")
}
func (t transaction) Insert(ctx context.Context, p application.Prepared) error {
	account, ok := p.(*identity.PendingAccount)
	if !ok {
		return errors.New("unexpected prepared account")
	}
	return t.identity.InsertPreparedAccount(ctx, t.tx, account)
}
func (t transaction) AuditCreate(ctx context.Context, id string) error {
	return t.decision.RecordSuccess(ctx, "user.create", "user", id)
}

var ErrInvalidQuery = application.ErrInvalidQuery
var ErrQueryTooBroad = application.ErrQueryTooBroad

type AccountQuery struct {
	Search, After string
	Limit         int
}
type AccountSummary struct {
	ID, Login, DisplayName, Email, Phone                                              string
	Enabled, SuperAdmin, MustChangePassword                                           bool
	Version, ProfileVersion                                                           int64
	CanUpdate, CanChangeStatus, CanResetPassword, CanAssignRoles, MayManageMembership bool
}
type AccountPage struct {
	Accounts  []AccountSummary
	NextAfter string
	CanCreate bool
}

// List returns only accounts covered by the caller's user.read scope. No total
// count is returned; cursor pages are not a consistent multi-page snapshot.
func (m *Module) List(ctx context.Context, p identity.Principal, q AccountQuery) (AccountPage, error) {
	if err := m.Ready(ctx); err != nil {
		return AccountPage{}, err
	}
	lister, err := application.NewLister(runner{m.authorization, m.identities, p})
	if err != nil {
		return AccountPage{}, err
	}
	page, err := lister.List(ctx, application.AccountQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return AccountPage{}, err
	}
	result := AccountPage{Accounts: make([]AccountSummary, 0, len(page.Accounts)), NextAfter: page.NextAfter, CanCreate: page.CanCreate}
	for _, a := range page.Accounts {
		result.Accounts = append(result.Accounts, AccountSummary{ID: a.ID, Login: a.Login, DisplayName: a.DisplayName, Email: a.Email, Phone: a.Phone, Enabled: a.Enabled, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword, Version: a.Version, ProfileVersion: a.ProfileVersion, CanUpdate: a.CanUpdate, CanChangeStatus: a.CanChangeStatus, CanResetPassword: a.CanResetPassword, CanAssignRoles: a.CanAssignRoles, MayManageMembership: a.MayManageMembership})
	}
	return result, nil
}
func (r runner) WithinList(ctx context.Context, fn func(application.ListTransaction) error) error {
	return r.auth.WithinResourceWrite(ctx, r.principal, func(tx authorization.SQLTransaction, d *authorization.Decision) error {
		return fn(transaction{tx: tx, decision: d, identity: r.identity})
	})
}
func (t transaction) BeginList(ctx context.Context) error { return t.decision.BeginUserList(ctx) }
func (t transaction) CanCreate(ctx context.Context) (bool, error) {
	return t.decision.CanCreateUser(ctx)
}
func (t transaction) Candidates(ctx context.Context, q application.AccountQuery) ([]application.AccountSummary, error) {
	accounts, err := t.identity.ListAccountsInTransaction(ctx, t.tx, identity.AccountQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return nil, err
	}
	result := make([]application.AccountSummary, 0, len(accounts))
	for _, a := range accounts {
		result = append(result, application.AccountSummary{ID: a.ID, Login: a.Login, DisplayName: a.DisplayName, Email: a.Email, Phone: a.Phone, Enabled: a.Enabled, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword, Version: a.Version, ProfileVersion: a.ProfileVersion})
	}
	return result, nil
}
func (t transaction) CanRead(ctx context.Context, id string) (bool, error) {
	return t.decision.CanReadUser(ctx, id)
}
func (t transaction) Actions(ctx context.Context, a application.AccountSummary) (bool, bool, bool, bool, bool, error) {
	r, err := t.decision.ListedUserActions(ctx, a.ID, a.SuperAdmin)
	if err != nil {
		return false, false, false, false, false, err
	}
	assign, err := t.decision.ListedUserRoleAssignment(ctx, a.ID, a.SuperAdmin, a.Enabled)
	if err != nil {
		return false, false, false, false, false, err
	}
	membership, err := t.decision.ListedUserMembershipCandidate(ctx, a.ID, a.SuperAdmin, a.Enabled)
	return r.Update, r.Status, r.ResetPassword, assign, membership, err
}
func (t transaction) AuditList(ctx context.Context) error {
	return t.decision.RecordSuccess(ctx, "user.read", "account_collection", "all")
}

var ErrAccountVersionConflict = application.ErrAccountVersionConflict
var ErrInvalidStatusInput = application.ErrInvalidStatusInput
var ErrInvalidPasswordInput = application.ErrInvalidPasswordInput

type StatusResult struct {
	ID      string
	Enabled bool
	Version int64
	Changed bool
}

// SetEnabled cannot target the caller or any super-admin. Authorization uses
// the target account's trusted primary organization and user.status scope.
func (m *Module) SetEnabled(ctx context.Context, p identity.Principal, targetID string, version int64, enabled bool) (StatusResult, error) {
	if err := m.Ready(ctx); err != nil {
		return StatusResult{}, err
	}
	service, err := application.NewStatusService(runner{m.authorization, m.identities, p})
	if err != nil {
		return StatusResult{}, err
	}
	result, err := service.Set(ctx, targetID, version, enabled)
	if err != nil {
		return StatusResult{}, err
	}
	return StatusResult{ID: result.ID, Enabled: result.Enabled, Version: result.Version, Changed: result.Changed}, nil
}

type statusTransaction struct {
	tx       authorization.SQLTransaction
	decision *authorization.AccountStatusDecision
	identity *identity.Runtime
}

func (r runner) WithinStatus(ctx context.Context, id string, fn func(application.StatusTransaction, application.TargetStatus) error) error {
	return r.auth.WithinAccountStatusWrite(ctx, r.principal, id, func(tx authorization.SQLTransaction, d *authorization.AccountStatusDecision, target identity.TargetAccount) error {
		return fn(statusTransaction{tx: tx, decision: d, identity: r.identity}, application.TargetStatus{ID: target.ID, Enabled: target.Enabled, Version: target.Version})
	})
}
func (t statusTransaction) AuthorizeStatus(ctx context.Context) error { return t.decision.Require(ctx) }
func (t statusTransaction) UpdateStatus(ctx context.Context, id string, version int64, enabled bool) error {
	return t.identity.SetAccountEnabledInTransaction(ctx, t.tx, id, version, enabled)
}
func (t statusTransaction) AuditStatus(ctx context.Context, enabled bool) error {
	return t.decision.RecordStatus(ctx, enabled)
}

// ResetPassword sets a temporary password for another ordinary account. It
// requires user.reset_password in the target's scope, invalidates all sessions,
// and forces the target to change the password after the next login.
func (m *Module) ResetPassword(ctx context.Context, p identity.Principal, targetID string, version int64, secret string) error {
	if err := m.Ready(ctx); err != nil {
		return err
	}
	service, err := application.NewPasswordService(preparer{m.identities}, runner{m.authorization, m.identities, p})
	if err != nil {
		return err
	}
	return service.Reset(ctx, targetID, version, secret)
}
func (p preparer) PreparePassword(secret string) (application.PasswordToken, error) {
	return p.identity.PreparePassword(secret)
}

type passwordTransaction struct {
	tx       authorization.SQLTransaction
	decision *authorization.AccountPasswordDecision
	identity *identity.Runtime
}

func (r runner) WithinPasswordReset(ctx context.Context, id string, fn func(application.PasswordTransaction, application.TargetStatus) error) error {
	return r.auth.WithinAccountPasswordResetWrite(ctx, r.principal, id, func(tx authorization.SQLTransaction, d *authorization.AccountPasswordDecision, target identity.TargetAccount) error {
		return fn(passwordTransaction{tx: tx, decision: d, identity: r.identity}, application.TargetStatus{ID: target.ID, Enabled: target.Enabled, Version: target.Version})
	})
}
func (t passwordTransaction) AuthorizePasswordReset(ctx context.Context) error {
	return t.decision.Require(ctx)
}
func (t passwordTransaction) ResetPassword(ctx context.Context, id string, version int64, p application.PasswordToken) error {
	prepared, ok := p.(*identity.PreparedPassword)
	if !ok {
		return errors.New("unexpected prepared password")
	}
	return t.identity.ResetPasswordInTransaction(ctx, t.tx, id, version, prepared)
}
func (t passwordTransaction) AuditPasswordReset(ctx context.Context) error {
	return t.decision.Record(ctx)
}

// RevokeSessions uses the same target scope as account status changes. An
// empty session ID revokes all of the account's existing sessions.
func (m *Module) RevokeSessions(ctx context.Context, p identity.Principal, targetID, sid string) error {
	if err := m.Ready(ctx); err != nil {
		return err
	}
	return m.authorization.WithinAccountStatusWrite(ctx, p, targetID, func(tx authorization.SQLTransaction, d *authorization.AccountStatusDecision, target identity.TargetAccount) error {
		if err := d.Require(ctx); err != nil {
			return err
		}
		if err := m.identities.RevokeAccountSessionsInTransaction(ctx, tx, target, sid); err != nil {
			return err
		}
		return d.RecordSessionRevocation(ctx)
	})
}
