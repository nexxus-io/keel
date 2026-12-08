package authorization

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
)

var ErrAuditRequired = errors.New("authorized operation and successful audit are required")

// SQLTransaction deliberately omits commit, rollback and connection methods.
// It is an infrastructure port; business domain and application code must use
// their own ports and must not import pgx. Driver result types can expose a raw
// connection, so this is not a security sandbox: adapters and SQL must be
// trusted and must not control transactions or read another context's tables.
type SQLTransaction interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}
type sqlView struct{ tx pgx.Tx }

func (v *sqlView) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return v.tx.Exec(ctx, sql, args...)
}
func (v *sqlView) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return v.tx.Query(ctx, sql, args...)
}
func (v *sqlView) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return v.tx.QueryRow(ctx, sql, args...)
}

// Target must be read from trusted, transactionally consistent business data;
// it must never be copied from an untrusted HTTP or RPC request.
type Target struct{ OwnerID, OrganizationID string }

// Decision is scoped to one transaction and is not safe for concurrent use.
// Callers must authorize each affected object and audit the actual operation.
type Decision struct {
	module        *Module
	guard         *roleGuard
	tx            pgx.Tx
	approved      map[string]int
	audited       int
	policyChanged bool
	failure       error
	closed        bool
}

// WithinResourceWrite starts a same-database transaction. Identity, hierarchy
// and role state are locked in that order. The callback must call Require or
// RequireGlobal, perform authorized work and call RecordSuccess. An error or a
// unmatched decision/audit aborts the entire transaction, provided the callback
// obeys the trusted SQL contract. Long callbacks and new cross-context locks
// require explicit timeout and lock-order design.
func (m *Module) WithinResourceWrite(ctx context.Context, principal identity.Principal, fn func(SQLTransaction, *Decision) error) error {
	if m == nil || fn == nil {
		return errors.New("authorization module and callback are required")
	}
	if err := m.Ready(ctx); err != nil {
		return fmt.Errorf("authorization module unready: %w", err)
	}
	return m.roles.policyHooks().Within(ctx, m.roles.pool, func(tx pgx.Tx, invalidate func() error) error {
		return m.withinResourceTransaction(ctx, tx, principal, fn, invalidate)
	})
}

// withinResourceTransaction owns authorization and audit validation, while
// its caller owns transaction lifetime. It is deliberately private until a
// recoverable multi-database coordinator can uphold the same contract.
func (m *Module) withinResourceTransaction(ctx context.Context, tx pgx.Tx, principal identity.Principal, fn func(SQLTransaction, *Decision) error, invalidate func() error) error {
	guard := &roleGuard{identities: m.roles.identities, principal: principal, catalogue: m.roles.catalogue}
	if err := guard.Prepare(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
		return err
	}
	if err := guard.Revalidate(ctx, tx); err != nil {
		return err
	}
	decision := &Decision{module: m, guard: guard, tx: tx, approved: map[string]int{}}
	defer func() { decision.closed = true }()
	if err := fn(&sqlView{tx: tx}, decision); err != nil {
		return err
	}
	if decision.failure != nil {
		return decision.failure
	}
	if decision.audited == 0 {
		return ErrAuditRequired
	}
	for _, pending := range decision.approved {
		if pending != 0 {
			return ErrAuditRequired
		}
	}
	if err := guard.checkIdentity(ctx, tx); err != nil {
		return err
	}
	if decision.policyChanged && invalidate != nil {
		return invalidate()
	}
	return nil
}

// Require checks one registered action against one trusted resource target.
// Even super-admins cannot authorize unregistered actions or inactive orgs.
func (d *Decision) Require(ctx context.Context, action string, target Target) error {
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if (target.OwnerID == "" && target.OrganizationID == "") || (target.OwnerID != "" && !domain.ValidRoleID(target.OwnerID)) || (target.OrganizationID != "" && !domain.ValidRoleID(target.OrganizationID)) {
		return d.fail(domain.ErrInvalidTarget)
	}
	if target.OrganizationID != "" {
		active, err := d.guard.tree.Active(ctx, target.OrganizationID)
		if err != nil {
			return d.fail(err)
		}
		if !active {
			return d.fail(ErrForbidden)
		}
	}
	if !d.guard.account.SuperAdmin {
		allowed, err := d.guard.evaluator.Allows(ctx, domain.PermissionCode(action), domain.Target{OwnerID: target.OwnerID, OrganizationID: target.OrganizationID})
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	d.approved[action]++
	return nil
}

// RequireCreateInOrganization resolves an untrusted proposed organization
// against the locked active hierarchy before authorizing creation. It never
// accepts an owner supplied by the caller, so self-only scope cannot grant
// creation in an arbitrary organization.
func (d *Decision) RequireCreateInOrganization(ctx context.Context, action, organizationID string) error {
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if !domain.ValidRoleID(organizationID) {
		return d.fail(domain.ErrInvalidTarget)
	}
	active, err := d.guard.tree.Active(ctx, organizationID)
	if err != nil {
		return d.fail(err)
	}
	if !active {
		return d.fail(ErrForbidden)
	}
	return d.Require(ctx, action, Target{OrganizationID: organizationID})
}

// RequireGlobal accepts only an all-scope grant for this action.
func (d *Decision) RequireGlobal(ctx context.Context, action string) error {
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if !d.guard.account.SuperAdmin {
		allowed, err := d.guard.evaluator.AllowsGlobal(domain.PermissionCode(action))
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	d.approved[action]++
	return nil
}

// FindAnyGlobal checks whether any registered action has a global grant.
// It does not approve a mutation; callers must separately RequireGlobal and
// record an audit for every action actually performed.
func (d *Decision) FindAnyGlobal(ctx context.Context, actions []string) (string, error) {
	if len(actions) == 0 || len(actions) > 100 {
		return "", d.fail(ErrForbidden)
	}
	seen := map[string]bool{}
	for _, action := range actions {
		if seen[action] {
			return "", d.fail(ErrForbidden)
		}
		seen[action] = true
		if err := d.check(ctx, action); err != nil {
			return "", err
		}
	}
	for _, action := range actions {
		if d.guard.account.SuperAdmin {
			return action, nil
		}
		allowed, err := d.guard.evaluator.AllowsGlobal(domain.PermissionCode(action))
		if err != nil {
			return "", d.fail(err)
		}
		if allowed {
			return action, nil
		}
	}
	return "", d.fail(ErrForbidden)
}

// BeginScopedList authorizes a filtered query attempt, not any candidate.
// The caller must filter every target through CanAccessRelated and record an
// audit for the collection before returning data.
func (d *Decision) BeginScopedList(ctx context.Context, action string) error {
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if !d.guard.account.SuperAdmin {
		allowed, err := d.guard.evaluator.HasPermission(domain.PermissionCode(action))
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	d.approved[action]++
	return nil
}

// BeginUserList authorizes an attempt to filter users by user.read scope; it
// does not authorize exposing any individual user. Each candidate must be
// checked using CanReadUser before it can leave the trusted adapter.
func (d *Decision) BeginUserList(ctx context.Context) error {
	const action = "user.read"
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if !d.guard.account.SuperAdmin {
		allowed, err := d.guard.evaluator.HasPermission(domain.PermissionCode(action))
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	d.approved[action]++
	return nil
}

// CanCreateUser reports whether the current actor has the global user.create
// grant. This is a UI hint scoped to an already authorized account list; it
// never approves a write and the create transaction must check again.
func (d *Decision) CanCreateUser(ctx context.Context) (bool, error) {
	if err := d.check(ctx, "user.create"); err != nil {
		return false, err
	}
	if d.approved["user.read"] < 1 {
		return false, d.fail(ErrForbidden)
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	allowed, err := d.guard.evaluator.AllowsGlobal(domain.PermissionCode("user.create"))
	if err != nil {
		return false, d.fail(err)
	}
	return allowed, nil
}

type UserActions struct{ Update, Status, ResetPassword bool }

// ListedUserActions is a non-authorizing hint for an already-visible account.
// The caller must obtain superAdmin from the trusted identity query in this
// transaction. Every write re-locks the target and rechecks all permissions.
func (d *Decision) ListedUserActions(ctx context.Context, id string, superAdmin bool) (UserActions, error) {
	visible, err := d.CanReadUser(ctx, id)
	if err != nil {
		return UserActions{}, err
	}
	if !visible || id == d.guard.account.ID || superAdmin {
		return UserActions{}, nil
	}
	for _, action := range []string{"user.update", "user.status", "user.reset_password"} {
		if err := d.check(ctx, action); err != nil {
			return UserActions{}, err
		}
	}
	if d.guard.account.SuperAdmin {
		return UserActions{Update: true, Status: true, ResetPassword: true}, nil
	}
	primary, err := d.guard.tree.PrimaryOrganization(ctx, id)
	if err != nil {
		return UserActions{}, d.fail(err)
	}
	target := domain.Target{OwnerID: id, OrganizationID: primary}
	var result UserActions
	for _, item := range []struct {
		action  string
		allowed *bool
	}{{"user.update", &result.Update}, {"user.status", &result.Status}, {"user.reset_password", &result.ResetPassword}} {
		*item.allowed, err = d.guard.evaluator.Allows(ctx, domain.PermissionCode(item.action), target)
		if err != nil {
			return UserActions{}, d.fail(err)
		}
	}
	if !result.Update && !result.Status && !result.ResetPassword {
		return result, nil
	}
	roles, err := authpg.LoadAllAssignedRoles(ctx, d.tx, id)
	if err != nil {
		return UserActions{}, d.fail(err)
	}
	for _, role := range roles {
		allowed, err := d.guard.canGrantKnown(ctx, role.Permissions(), role.Scope())
		if err != nil {
			return UserActions{}, d.fail(err)
		}
		if !allowed {
			return UserActions{}, nil
		}
	}
	return result, nil
}

// ListedUserRoleAssignment is a non-authorizing hint for an already visible
// account. Both flags come from the trusted identity query in this transaction.
// Assignment reads and writes re-lock and reauthorize the actual target.
func (d *Decision) ListedUserRoleAssignment(ctx context.Context, id string, superAdmin, enabled bool) (bool, error) {
	visible, err := d.CanReadUser(ctx, id)
	if err != nil || !visible || id == d.guard.account.ID || superAdmin || !enabled {
		return false, err
	}
	if err := d.check(ctx, "user.assign"); err != nil {
		return false, err
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	allowed, err := d.guard.evaluator.AllowsGlobal(domain.PermissionCode("user.assign"))
	if err != nil {
		return false, d.fail(err)
	}
	if !allowed {
		return false, nil
	}
	roles, err := authpg.LoadAllAssignedRoles(ctx, d.tx, id)
	if err != nil {
		return false, d.fail(err)
	}
	for _, role := range roles {
		allowed, err = d.guard.canGrantKnown(ctx, role.Permissions(), role.Scope())
		if err != nil {
			return false, d.fail(err)
		}
		if !allowed {
			return false, nil
		}
	}
	return true, nil
}

// ListedUserMembershipCandidate is only an optimistic entry hint for a visible
// account. It checks the primary scope and role delegation but deliberately
// does not read all memberships without locking the target account. The
// membership use case must independently lock and authorize the complete set.
func (d *Decision) ListedUserMembershipCandidate(ctx context.Context, id string, superAdmin, enabled bool) (bool, error) {
	visible, err := d.CanReadUser(ctx, id)
	if err != nil || !visible || id == d.guard.account.ID || superAdmin || !enabled {
		return false, err
	}
	if err := d.check(ctx, "user.membership"); err != nil {
		return false, err
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	primary, err := d.guard.tree.PrimaryOrganization(ctx, id)
	if err != nil {
		return false, d.fail(err)
	}
	allowed, err := d.guard.evaluator.Allows(ctx, "user.membership", domain.Target{OwnerID: id, OrganizationID: primary})
	if err != nil {
		return false, d.fail(err)
	}
	if !allowed {
		return false, nil
	}
	roles, err := authpg.LoadAllAssignedRoles(ctx, d.tx, id)
	if err != nil {
		return false, d.fail(err)
	}
	for _, role := range roles {
		allowed, err = d.guard.canGrantKnown(ctx, role.Permissions(), role.Scope())
		if err != nil {
			return false, d.fail(err)
		}
		if !allowed {
			return false, nil
		}
	}
	return true, nil
}

// CanReadUser resolves the candidate's active primary organization under the
// hierarchy lock. accountID must come from identity's trusted account query,
// not an unvalidated request. A denied candidate is not a transaction error.
func (d *Decision) CanReadUser(ctx context.Context, accountID string) (bool, error) {
	const action = "user.read"
	if err := d.check(ctx, action); err != nil {
		return false, err
	}
	if d.approved[action] < 1 {
		return false, d.fail(ErrForbidden)
	}
	if !domain.ValidRoleID(accountID) {
		return false, d.fail(domain.ErrInvalidTarget)
	}
	primary, err := d.guard.tree.PrimaryOrganization(ctx, accountID)
	if err != nil {
		return false, d.fail(err)
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	allowed, err := d.guard.evaluator.Allows(ctx, domain.PermissionCode(action), domain.Target{OwnerID: accountID, OrganizationID: primary})
	if err != nil {
		return false, d.fail(err)
	}
	return allowed, nil
}

// BeginOrganizationList permits only an attempt to filter organization
// candidates. Each candidate must be checked by CanReadOrganization.
func (d *Decision) BeginOrganizationList(ctx context.Context) error {
	const action = "org.read"
	if err := d.check(ctx, action); err != nil {
		return err
	}
	if !d.guard.account.SuperAdmin {
		allowed, err := d.guard.evaluator.HasPermission(domain.PermissionCode(action))
		if err != nil {
			return d.fail(err)
		}
		if !allowed {
			return d.fail(ErrForbidden)
		}
	}
	d.approved[action]++
	return nil
}

// CanReadOrganization checks an ID supplied by the trusted organization
// query. A denied or inactive unit is filtered without failing the transaction.
func (d *Decision) CanReadOrganization(ctx context.Context, id string) (bool, error) {
	const action = "org.read"
	if err := d.check(ctx, action); err != nil {
		return false, err
	}
	if d.approved[action] < 1 {
		return false, d.fail(ErrForbidden)
	}
	if !domain.ValidRoleID(id) {
		return false, d.fail(domain.ErrInvalidTarget)
	}
	active, err := d.guard.tree.Active(ctx, id)
	if err != nil {
		return false, d.fail(err)
	}
	if !active {
		return false, nil
	}
	if d.guard.account.SuperAdmin {
		return true, nil
	}
	allowed, err := d.guard.evaluator.Allows(ctx, domain.PermissionCode(action), domain.Target{OrganizationID: id})
	if err != nil {
		return false, d.fail(err)
	}
	return allowed, nil
}

type OrganizationActions struct{ CreateChild, Update, Move bool }

// ListedOrganizationActions only provides hints for a visible, active unit.
// isRoot comes from the trusted unit listing; all writes reauthorize separately.
func (d *Decision) ListedOrganizationActions(ctx context.Context, id string, isRoot bool) (OrganizationActions, error) {
	visible, err := d.CanReadOrganization(ctx, id)
	if err != nil || !visible {
		return OrganizationActions{}, err
	}
	for _, action := range []string{"org.create", "org.update", "org.move"} {
		if err := d.check(ctx, action); err != nil {
			return OrganizationActions{}, err
		}
	}
	if d.guard.account.SuperAdmin {
		return OrganizationActions{CreateChild: true, Update: true, Move: !isRoot}, nil
	}
	target := domain.Target{OrganizationID: id}
	create, err := d.guard.evaluator.Allows(ctx, "org.create", target)
	if err != nil {
		return OrganizationActions{}, d.fail(err)
	}
	update, err := d.guard.evaluator.Allows(ctx, "org.update", target)
	if err != nil {
		return OrganizationActions{}, d.fail(err)
	}
	move, err := d.guard.evaluator.AllowsGlobal("org.move")
	if err != nil {
		return OrganizationActions{}, d.fail(err)
	}
	return OrganizationActions{CreateChild: create, Update: update, Move: update && move && !isRoot}, nil
}

// RecordSuccess persists a minimal audit event for an action already approved
// in this transaction. kind and id must identify the actual business object and
// must not contain secrets. Audit storage failure aborts the transaction.
func (d *Decision) RecordSuccess(ctx context.Context, action, kind, id string) error {
	return d.recordSuccess(ctx, action, action, kind, id)
}

func (d *Decision) recordSuccess(ctx context.Context, permission, action, kind, id string) error {
	if d == nil {
		return ErrModuleUnavailable
	}
	if d.closed || d.failure != nil {
		return d.fail(ErrModuleUnavailable)
	}
	if d.approved[permission] == 0 {
		return d.fail(ErrForbidden)
	}
	if err := d.guard.checkIdentity(ctx, d.tx); err != nil {
		return d.fail(err)
	}
	entry, err := audit.Success(d.guard.account.ID, action, kind, id)
	if err != nil {
		return d.fail(err)
	}
	if err := audit.Record(ctx, d.tx, entry); err != nil {
		return d.fail(err)
	}
	d.approved[permission]--
	d.audited++
	switch permission {
	case "org.create", "org.update", "org.move", "user.status", "user.reset_password":
		d.policyChanged = true
	case "user.membership":
		d.policyChanged = action == "user.membership_replace"
	}
	return nil
}
func (d *Decision) check(ctx context.Context, action string) error {
	if d == nil {
		return ErrModuleUnavailable
	}
	if d.closed {
		return d.fail(ErrModuleUnavailable)
	}
	if d.failure != nil {
		return d.failure
	}
	if err := d.guard.checkIdentity(ctx, d.tx); err != nil {
		return d.fail(err)
	}
	if _, err := d.module.roles.catalogue.Resolve([]domain.PermissionCode{domain.PermissionCode(action)}); err != nil {
		return d.fail(err)
	}
	return nil
}
func (d *Decision) fail(err error) error {
	if d == nil {
		return err
	}
	if d.failure == nil {
		d.failure = err
	}
	return d.failure
}
