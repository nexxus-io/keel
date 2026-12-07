package postgres

import "context"

// ResetAccountPassword assumes the target row is locked. A failure in either
// statement must roll back the caller-owned transaction.
func ResetAccountPassword(ctx context.Context, tx accountExecutor, id string, version int64, hash string) error {
	tag, err := tx.Exec(ctx, `UPDATE identity.accounts SET password_hash=$3,must_change_password=true,version=version+1 WHERE id=$1 AND version=$2 AND NOT super_admin`, id, version, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrAccountStateConflict
	}
	_, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=COALESCE(revoked_at,clock_timestamp()) WHERE account_id=$1 AND revoked_at IS NULL`, id)
	return err
}
