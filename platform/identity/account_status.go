package identity

import (
	"context"
	"errors"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

var ErrAccountStateConflict = identitystore.ErrAccountStateConflict

// SetAccountEnabledInTransaction is a trusted infrastructure port; the caller
// must lock actor and target in the identity lock order, authorize the target,
// and audit in the same identity database transaction. It never changes a
// super-admin. A status change increments the account version and revokes all
// existing sessions; no-op handling belongs to the application use case.
func (r *Runtime) SetAccountEnabledInTransaction(ctx context.Context, tx AccountExecutor, target string, version int64, enabled bool) error {
	if r == nil || r.service == nil || tx == nil || target == "" || version < 0 {
		return errors.New("identity status dependencies are invalid")
	}
	err := identitystore.SetAccountEnabled(ctx, tx, target, version, enabled)
	if err == nil && r.cache != nil {
		return r.cache.InvalidateAccount(ctx, target, version)
	}
	return err
}
