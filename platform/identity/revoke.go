package identity

import (
	"context"
	"encoding/base64"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

// RevokeAccountSessionsInTransaction is for a trusted account-management
// adapter that has locked the target account and authorized the operation.
func (r *Runtime) RevokeAccountSessionsInTransaction(ctx context.Context, tx AccountExecutor, target TargetAccount, sid string) error {
	if r == nil || r.cache == nil || tx == nil || target.ID == "" {
		return ErrInvalidSession
	}
	if sid != "" {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(sid)
		if err != nil || len(raw) != 24 {
			return ErrInvalidAccountInput
		}
	}
	_, err := tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=clock_timestamp() WHERE account_id=$1 AND account_version=$2 AND ($3='' OR id=$3) AND revoked_at IS NULL`, target.ID, target.Version, sid)
	if err != nil {
		return err
	}
	if sid == "" {
		return r.cache.InvalidateAccount(ctx, target.ID, target.Version)
	}
	return r.cache.Revoke(ctx, domain.Principal{AccountID: target.ID, SessionID: sid, AccountVersion: target.Version})
}
