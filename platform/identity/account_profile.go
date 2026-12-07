package identity

import (
	"context"
	"errors"
	"math"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

var ErrInvalidProfile = domain.ErrInvalidProfile
var ErrProfileVersionConflict = identitystore.ErrProfileVersionConflict

type Profile struct{ DisplayName, Email, Phone string }

// UpdateProfileInTransaction requires the trusted caller to lock the account,
// authorize its scope, and audit in the same identity database transaction.
// Profile version is independent of the version used to authenticate sessions.
func (r *Runtime) UpdateProfileInTransaction(ctx context.Context, tx AccountExecutor, target string, version int64, p Profile) (int64, error) {
	if r == nil || r.service == nil || tx == nil || target == "" {
		return 0, errors.New("identity profile dependencies required")
	}
	if version < 1 || version == math.MaxInt64 {
		return 0, ErrProfileVersionConflict
	}
	normalized, err := domain.NormalizeProfile(domain.Profile{DisplayName: p.DisplayName, Email: p.Email, Phone: p.Phone})
	if err != nil {
		return 0, err
	}
	return identitystore.UpdateProfile(ctx, tx, target, version, normalized)
}
