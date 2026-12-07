package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/ids"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

var ErrInvalidAccountInput = domain.ErrInvalidAccountInput
var ErrLoginTaken = domain.ErrLoginTaken

// PendingAccount contains a password hash and is bound to its identity runtime.
// Its fields are intentionally private. It is not a serialization contract.
type PendingAccount struct {
	id, login, passwordHash string
	origin                  *Runtime
}

func (p *PendingAccount) ID() string {
	if p == nil {
		return ""
	}
	return p.id
}
func (p *PendingAccount) Login() string {
	if p == nil {
		return ""
	}
	return p.login
}
func (PendingAccount) String() string   { return "[redacted account preparation]" }
func (PendingAccount) GoString() string { return "[redacted account preparation]" }

// PrepareAccount hashes an operator-supplied initial password and creates a
// random ID. It must not be logged. It does not authenticate or authorize.
func (r *Runtime) PrepareAccount(login, secret string) (*PendingAccount, error) {
	if r == nil || r.service == nil {
		return nil, errors.New("identity runtime is not initialized")
	}
	normalized, err := domain.NormalizeLogin(login)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidateInitialPassword(secret); err != nil {
		return nil, err
	}
	hash, err := (password.Bcrypt{}).Hash(secret)
	if err != nil {
		return nil, err
	}
	id, err := (ids.UUID{}).NewID()
	if err != nil {
		return nil, err
	}
	return &PendingAccount{id: id, login: normalized, passwordHash: hash, origin: r}, nil
}

// AccountExecutor is a same-database infrastructure port, not an authorization
// decision or a security sandbox. Call only from a trusted transaction adapter.
type AccountExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// InsertPreparedAccount creates only an enabled, ordinary account requiring a
// password change. The caller must authorize user.create, write an audit event,
// and commit all of them atomically in the same configured PostgreSQL database.
func (r *Runtime) InsertPreparedAccount(ctx context.Context, tx AccountExecutor, account *PendingAccount) error {
	if r == nil || r.service == nil || tx == nil || account == nil || account.origin != r || account.id == "" || account.login == "" || account.passwordHash == "" {
		return domain.ErrInvalidAccountInput
	}
	return identitystore.InsertOrdinaryAccount(ctx, tx, account.id, account.login, account.passwordHash)
}
