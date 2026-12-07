package postgres

import (
	"context"
	"errors"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

var ErrProfileVersionConflict = errors.New("account profile version conflict")

// Caller has locked and authorized the account and owns transaction rollback.
func UpdateProfile(ctx context.Context, tx accountExecutor, id string, version int64, p domain.Profile) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE identity.accounts SET display_name=$3,email=$4,phone=$5,profile_version=profile_version+1 WHERE id=$1 AND profile_version=$2 AND NOT super_admin`, id, version, p.DisplayName, p.Email, p.Phone)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() != 1 {
		return 0, ErrProfileVersionConflict
	}
	return version + 1, nil
}
