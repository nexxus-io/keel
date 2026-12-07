// Package systemmigrate provides an explicitly invoked system migration plan.
// It does not run on startup and does not initialize an administrator.
package systemmigrate

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/navigation"
	"github.com/nexxus-io/keel/platform/organization"
)

// Apply migrates the system contexts in dependency order. Each context has
// its own transaction and migration lock: earlier successful steps remain
// committed if a later step fails. The caller selects and owns the pool.
func Apply(ctx context.Context, pool *pgxpool.Pool) error {
	for _, step := range []struct {
		name string
		run  func(context.Context, *pgxpool.Pool) error
	}{
		{"identity", identity.MigrateIdentity},
		{"organization", organization.Migrate},
		{"authorization", authorization.Migrate},
		{"audit", audit.Migrate},
		{"navigation", navigation.Migrate},
	} {
		if err := step.run(ctx, pool); err != nil {
			return fmt.Errorf("%s migration: %w", step.name, err)
		}
	}
	return nil
}
