package identity

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

// PreparedPassword contains only a hash, is bound to one identity runtime and
// must not be logged or serialized. Formatting is redacted as a precaution.
type PreparedPassword struct {
	hash   string
	origin *Runtime
}

func (PreparedPassword) String() string   { return "[redacted password preparation]" }
func (PreparedPassword) GoString() string { return "[redacted password preparation]" }
func (p *PreparedPassword) Valid() bool   { return p != nil && p.hash != "" && p.origin != nil }

// PreparePassword validates and hashes a supplied temporary password. It does
// not authorize a reset. Call after the actor's transactional permission check.
func (r *Runtime) PreparePassword(secret string) (*PreparedPassword, error) {
	if r == nil || r.service == nil {
		return nil, errors.New("identity runtime is not initialized")
	}
	if err := domain.ValidateInitialPassword(secret); err != nil {
		return nil, err
	}
	hash, err := (password.Bcrypt{}).Hash(secret)
	if err != nil {
		return nil, err
	}
	return &PreparedPassword{hash: hash, origin: r}, nil
}

// ResetPasswordInTransaction requires the caller to lock both accounts,
// authorize the target, and audit in this same identity database transaction.
// It cannot modify a super-admin; it forces a subsequent password change and
// invalidates all existing sessions by changing the version and revoking them.
func (r *Runtime) ResetPasswordInTransaction(ctx context.Context, tx AccountExecutor, target string, version int64, prepared *PreparedPassword) error {
	if r == nil || r.service == nil || tx == nil || target == "" || version < 0 || prepared == nil || prepared.origin != r || prepared.hash == "" {
		return domain.ErrInvalidAccountInput
	}
	err := identitystore.ResetAccountPassword(ctx, tx, target, version, prepared.hash)
	if err == nil && r.cache != nil {
		return r.cache.InvalidateAccount(ctx, target, version)
	}
	return err
}
