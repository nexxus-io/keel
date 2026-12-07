package postgres

import (
	"context"
	"errors"
)

var ErrAccountStateConflict = errors.New("account state changed or is protected")

// SetAccountEnabled assumes the identity account row was already locked in
// the caller's transaction. Any failure must roll back the whole transaction.
func SetAccountEnabled(ctx context.Context, tx accountExecutor, id string, version int64, enabled bool) error {
	tag, err := tx.Exec(ctx, `UPDATE identity.accounts SET enabled=$3,version=version+1 WHERE id=$1 AND version=$2 AND NOT super_admin AND enabled<>$3`, id, version, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrAccountStateConflict
	}
	_, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=COALESCE(revoked_at,clock_timestamp()) WHERE account_id=$1 AND revoked_at IS NULL`, id)
	return err
}
