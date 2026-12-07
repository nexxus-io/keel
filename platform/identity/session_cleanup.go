package identity

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

// PruneExpiredSessions is an explicit maintenance operation, not a background
// task or an HTTP API. It removes up to limit long-expired sessions and their
// refresh-token digests. See the identity README for timing and concurrency.
func PruneExpiredSessions(ctx context.Context, pool *pgxpool.Pool, limit int) (int64, error) {
	store, err := identitystore.New(pool)
	if err != nil {
		return 0, err
	}
	return store.PruneExpiredSessions(ctx, limit)
}
