package identity

import (
	"context"
	"time"
)

// PolicyState shares the initialized authentication client. Consumers must
// serialize policy changes, publication and cache rebuild against PostgreSQL.
type PolicyState interface {
	BeginPolicy(context.Context) error
	NeedsPolicyRecovery(context.Context) (bool, error)
	PublishPolicy(context.Context) error
	PolicySnapshot(context.Context, string) (string, []string, error)
	SavePolicy(context.Context, string, string, []string, time.Duration) error
}

func (r *Runtime) PolicyState() PolicyState {
	if r == nil || r.cache == nil {
		return nil
	}
	return r.cache
}

func (r *Runtime) PermissionCacheLifetime() time.Duration { return r.permissionTTL }
