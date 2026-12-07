package postgres

import (
	"context"
	"errors"
)

// PruneExpiredSessions deletes at most limit sessions whose absolute expiry
// is at least 24 hours behind the database clock. It does not remove a live
// session merely because it was revoked. The grace period allows for ordinary
// clock skew; callers must still keep application and database clocks in sync.
// A single session can have many refresh digests, so limit bounds session count,
// not the number of cascaded rows or execution time. The caller must set a
// deadline and decide how frequently to invoke this operation.
func (s *Store) PruneExpiredSessions(ctx context.Context, limit int) (int64, error) {
	if s == nil || s.pool == nil {
		return 0, errors.New("identity PostgreSQL pool is required")
	}
	if limit < 1 || limit > 1000 {
		return 0, errors.New("session cleanup limit must be between 1 and 1000")
	}
	if err := s.Check(ctx); err != nil {
		return 0, err
	}
	tag, err := s.pool.Exec(ctx, `WITH candidates AS (
		SELECT id FROM identity.sessions
		WHERE expires_at < statement_timestamp() - interval '24 hours'
		ORDER BY expires_at, id
		FOR UPDATE SKIP LOCKED
		LIMIT $1
	)
	DELETE FROM identity.sessions s USING candidates c WHERE s.id=c.id`, limit)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
