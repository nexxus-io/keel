// Package identity exposes the reusable identity module and its public ports.
// Applications compose it explicitly; other modules must not import its internals.
package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/identity/internal/application"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	identityjwt "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/jwt"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	identityhttp "github.com/nexxus-io/keel/platform/identity/internal/interfaces/http"
)

var ErrInvalidSession = domain.ErrInvalidSession
var ErrAccountNotFound = domain.ErrAccountNotFound

type Options struct {
	JWTKey          []byte
	Issuer          string
	Audience        string
	AccessLifetime  time.Duration
	RefreshLifetime time.Duration
	SecureCookie    bool
}

// Principal is an opaque authenticated identity, not an authorization
// decision. Consumers cannot construct a non-zero principal from request data.
type Principal struct {
	accountID, sessionID string
	accountVersion       int64
	expiresAt            time.Time
	origin               *Runtime
}

func (p Principal) AccountID() string { return p.accountID }

// SessionID and AccountVersion are for trusted in-process adapters that must
// revalidate the authenticated session in the same transaction as a write.
func (p Principal) SessionID() string     { return p.sessionID }
func (p Principal) AccountVersion() int64 { return p.accountVersion }

type Account struct {
	ID, Login                      string
	SuperAdmin, MustChangePassword bool
}
type TargetAccount struct {
	ID                  string
	Enabled, SuperAdmin bool
	Version             int64
}

// Authenticator is a public contract for explicit composition with another
// module. Authentication alone never implies permission to access a resource.
type Authenticator interface {
	Authenticate(context.Context, string) (Principal, error)
	Account(context.Context, Principal) (Account, error)
}

type Runtime struct {
	service *application.Service
	module  module.Module
	pool    *pgxpool.Pool
}

func New(pool *pgxpool.Pool, options Options) (*Runtime, error) {
	store, err := identitystore.New(pool)
	if err != nil {
		return nil, err
	}
	signer, err := identityjwt.New(options.JWTKey, options.Issuer, options.Audience, options.AccessLifetime)
	if err != nil {
		return nil, err
	}
	verifier := password.Bcrypt{}
	dummy, err := verifier.Hash("not-an-existing-account")
	if err != nil {
		return nil, err
	}
	service, err := application.New(store, verifier, signer, dummy, options.RefreshLifetime)
	if err != nil {
		return nil, err
	}
	handler, err := identityhttp.New(service, options.SecureCookie, store.Check)
	if err != nil {
		return nil, err
	}
	return &Runtime{service: service, module: handler, pool: pool}, nil
}

func (r *Runtime) Module() module.Module { return r.module }

// UsesPool allows trusted composition to require identity and another
// same-database transaction to use the exact same pool instance.
func (r *Runtime) UsesPool(pool *pgxpool.Pool) bool {
	return r != nil && pool != nil && r.pool == pool
}

func (r *Runtime) Authenticate(ctx context.Context, access string) (Principal, error) {
	if r == nil || r.service == nil {
		return Principal{}, errors.New("identity runtime is not initialized")
	}
	p, err := r.service.Authenticate(ctx, access)
	if err != nil {
		return Principal{}, err
	}
	return Principal{accountID: p.AccountID, sessionID: p.SessionID, accountVersion: p.AccountVersion, expiresAt: p.AccessExpiresAt, origin: r}, nil
}

func (r *Runtime) Account(ctx context.Context, p Principal) (Account, error) {
	if r == nil || r.service == nil {
		return Account{}, errors.New("identity runtime is not initialized")
	}
	if !p.validFor(r, time.Now()) {
		return Account{}, ErrInvalidSession
	}
	a, err := r.service.AccountInfo(ctx, domain.Principal{AccountID: p.accountID, SessionID: p.sessionID, AccountVersion: p.accountVersion})
	if err != nil {
		return Account{}, err
	}
	if !p.validFor(r, time.Now()) {
		return Account{}, ErrInvalidSession
	}
	return Account{ID: a.ID, Login: a.Login, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword}, nil
}

func (p Principal) validAt(now time.Time) bool {
	return p.accountID != "" && p.sessionID != "" && p.accountVersion >= 0 && !p.expiresAt.IsZero() && p.expiresAt.After(now)
}

func (p Principal) validFor(r *Runtime, now time.Time) bool {
	return r != nil && p.origin == r && p.validAt(now)
}

// AccountInTransaction revalidates a principal against locked identity rows
// in a caller-owned PostgreSQL transaction. The caller must use the same
// database as the configured identity store and perform authorization,
// initial-password enforcement and auditing before committing. This method
// locks the account before the session, matching identity password changes.
// Callers must follow a consistent cross-context lock order and use bounded
// transaction timeouts. The access token is checked again after lock waits.
func (r *Runtime) AccountInTransaction(ctx context.Context, tx pgx.Tx, p Principal) (Account, error) {
	if r == nil || r.service == nil {
		return Account{}, errors.New("identity runtime is not initialized")
	}
	if tx == nil || !p.validFor(r, time.Now()) {
		return Account{}, ErrInvalidSession
	}
	a, err := identitystore.AccountInTransaction(ctx, tx, domain.Principal{AccountID: p.accountID, SessionID: p.sessionID, AccountVersion: p.accountVersion})
	if err != nil {
		return Account{}, err
	}
	if !p.validFor(r, time.Now()) {
		return Account{}, ErrInvalidSession
	}
	return Account{ID: a.ID, Login: a.Login, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword}, nil
}

// AccountPairInTransaction locks the actor and target accounts in stable UUID
// order, then verifies the actor session. It does not authorize the operation.
// The caller must use this runtime's database and preserve the lock order.
func (r *Runtime) AccountPairInTransaction(ctx context.Context, tx pgx.Tx, p Principal, targetID string) (Account, TargetAccount, error) {
	if r == nil || r.service == nil {
		return Account{}, TargetAccount{}, errors.New("identity runtime is not initialized")
	}
	if tx == nil || !p.validFor(r, time.Now()) {
		return Account{}, TargetAccount{}, ErrInvalidSession
	}
	a, target, err := identitystore.AccountPairInTransaction(ctx, tx, domain.Principal{AccountID: p.accountID, SessionID: p.sessionID, AccountVersion: p.accountVersion}, targetID)
	if !p.validFor(r, time.Now()) {
		return Account{}, TargetAccount{}, ErrInvalidSession
	}
	if err != nil {
		return Account{}, TargetAccount{}, err
	}
	return Account{ID: a.ID, Login: a.Login, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword}, TargetAccount{ID: target.ID, Enabled: target.Enabled, SuperAdmin: target.SuperAdmin, Version: target.Version}, nil
}

// MigrateIdentity applies only the identity schema migrations, never business migrations.
func MigrateIdentity(ctx context.Context, pool *pgxpool.Pool) error {
	store, err := identitystore.New(pool)
	if err != nil {
		return err
	}
	return store.Migrate(ctx)
}

// CheckIdentity verifies the current identity migration history and essential tables.
func CheckIdentity(ctx context.Context, pool *pgxpool.Pool) error {
	store, err := identitystore.New(pool)
	if err != nil {
		return err
	}
	return store.Check(ctx)
}
