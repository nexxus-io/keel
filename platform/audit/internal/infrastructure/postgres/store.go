// Package postgres implements transaction-bound audit event persistence.
package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/migrate"
	"github.com/nexxus-io/keel/platform/audit/internal/domain"
	"github.com/nexxus-io/keel/platform/internal/pglocks"
)

//go:embed 001_audit.sql
var initialMigration string

//go:embed 002_query_indexes.sql
var queryIndexesMigration string

func runner(pool *pgxpool.Pool) (*migrate.Runner, error) {
	return migrate.New(pool, "audit", pglocks.AuditMigration, []migrate.Migration{{Version: 1, SQL: initialMigration}, {Version: 2, SQL: queryIndexesMigration}})
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := runner(pool)
	if err != nil {
		return err
	}
	return r.Apply(ctx)
}
func Check(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := runner(pool)
	if err != nil {
		return err
	}
	if err := r.Check(ctx); err != nil {
		return err
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('audit.events') IS NOT NULL`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("audit events table is missing")
	}
	return nil
}

// Record never starts or commits a transaction; the use-case adapter must
// abort the caller-owned transaction when it returns an error.
func Record(ctx context.Context, tx pgx.Tx, event domain.Event) error {
	if tx == nil {
		return errors.New("audit transaction is required")
	}
	if !event.Valid() {
		return domain.ErrInvalid
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit.events(actor_id,action,target_kind,target_id) VALUES($1,$2,$3,$4)`, event.Actor(), event.Action(), event.TargetKind(), event.TargetID())
	return err
}
