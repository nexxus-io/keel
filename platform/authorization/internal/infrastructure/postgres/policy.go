package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PolicyHooks are optional for legacy deployments. Invalidate must run after
// the authorization lock is held and before database commit.
type PolicyHooks struct {
	Invalidate, Publish func(context.Context) error
}

func (h PolicyHooks) Within(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx, func() error) error) error {
	attempted := false
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return fn(tx, func() error {
			if h.Invalidate == nil {
				return nil
			}
			attempted = true
			return h.Invalidate(ctx)
		})
	})
	if !attempted {
		return err
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return errors.Join(err, h.Publish(cleanup))
}
