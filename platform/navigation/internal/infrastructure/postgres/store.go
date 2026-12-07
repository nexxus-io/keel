package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/migrate"
	"github.com/nexxus-io/keel/platform/internal/pglocks"
	"github.com/nexxus-io/keel/platform/navigation/internal/domain"
)

//go:embed 001_navigation.sql
var initialMigration string

//go:embed 002_follow_defaults.sql
var followDefaultsMigration string

const migrationLockID int64 = pglocks.NavigationMigration
const configLockID int64 = pglocks.NavigationConfig

func migrations(pool *pgxpool.Pool) (*migrate.Runner, error) {
	return migrate.New(pool, "navigation", migrationLockID, []migrate.Migration{{Version: 1, SQL: initialMigration}, {Version: 2, SQL: followDefaultsMigration}})
}
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := migrations(pool)
	if err != nil {
		return err
	}
	return r.Apply(ctx)
}
func Check(ctx context.Context, pool *pgxpool.Pool) error {
	r, err := migrations(pool)
	if err != nil {
		return err
	}
	if err = r.Check(ctx); err != nil {
		return err
	}
	var exists bool
	if err = pool.QueryRow(ctx, `SELECT to_regclass('navigation.entry_overrides') IS NOT NULL`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("navigation table missing")
	}
	return nil
}

type Executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func Lock(ctx context.Context, tx Executor) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, configLockID)
	return err
}
func Load(ctx context.Context, tx Executor, keys []domain.Key) (map[string]domain.Override, error) {
	owners, ids := make([]string, 0, len(keys)), make([]string, 0, len(keys))
	for _, k := range keys {
		owners = append(owners, k.Owner)
		ids = append(ids, k.ID)
	}
	rows, err := tx.Query(ctx, `SELECT owner,entry_id,title,icon,sort_order,hidden,version,use_default FROM navigation.entry_overrides WHERE (owner,entry_id) IN (SELECT * FROM unnest($1::text[],$2::text[]))`, owners, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]domain.Override{}
	for rows.Next() {
		var o domain.Override
		if err := rows.Scan(&o.Owner, &o.ID, &o.Title, &o.Icon, &o.Order, &o.Hidden, &o.Version, &o.UseDefault); err != nil {
			return nil, err
		}
		if err := o.ValidateStored(); err != nil {
			return nil, err
		}
		if _, exists := result[o.ID]; exists {
			return nil, domain.ErrInvalidState
		}
		result[o.ID] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
func Save(ctx context.Context, tx Executor, o domain.Override, expected int64) error {
	if err := o.ValidateStored(); err != nil {
		return err
	}
	var tag pgconn.CommandTag
	var err error
	if expected == 0 {
		tag, err = tx.Exec(ctx, `INSERT INTO navigation.entry_overrides(owner,entry_id,title,icon,sort_order,hidden,version,use_default) VALUES($1,$2,$3,$4,$5,$6,1,$7) ON CONFLICT DO NOTHING`, o.Owner, o.ID, o.Title, o.Icon, o.Order, o.Hidden, o.UseDefault)
	} else {
		tag, err = tx.Exec(ctx, `UPDATE navigation.entry_overrides SET title=$3,icon=$4,sort_order=$5,hidden=$6,use_default=$8,version=version+1 WHERE owner=$1 AND entry_id=$2 AND version=$7`, o.Owner, o.ID, o.Title, o.Icon, o.Order, o.Hidden, expected, o.UseDefault)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrVersion
	}
	return nil
}
