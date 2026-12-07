package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrPermissionPreviewLimit = errors.New("permission preview exceeds the supported role or permission limit")

// RolePermissionSnapshot is read from a single repeatable-read transaction.
// Permission values remain untrusted until validated by the domain catalogue.
type RolePermissionSnapshot struct {
	ID          string
	Version     int64
	Enabled     bool
	Assignments int64
	Permissions []string
}

// VisitPermissionSnapshots holds no application locks and performs no writes.
// Its snapshot can become stale immediately after it returns; maintenance must
// coordinate all role and assignment writes separately.
func VisitPermissionSnapshots(ctx context.Context, pool *pgxpool.Pool, visit func(RolePermissionSnapshot) error) error {
	if pool == nil || visit == nil {
		return errors.New("pool and permission preview visitor are required")
	}
	runner, err := migrations(pool)
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		// Version 1 creates all three tables queried below. Later migrations
		// must preserve this read contract or explicitly revise this minimum.
		if err := runner.CheckHistoryAtLeast(ctx, tx, 1); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT r.id::text,r.version,r.enabled,
 (SELECT count(*) FROM "authorization".role_assignments a WHERE a.role_id=r.id),
 ARRAY(SELECT p.permission FROM "authorization".role_permissions p WHERE p.role_id=r.id ORDER BY p.permission LIMIT 1001)
 FROM "authorization".roles r ORDER BY r.id LIMIT 10001`)
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		permissionsCount := 0
		for rows.Next() {
			count++
			if count > 10000 {
				return ErrPermissionPreviewLimit
			}
			var role RolePermissionSnapshot
			if err := rows.Scan(&role.ID, &role.Version, &role.Enabled, &role.Assignments, &role.Permissions); err != nil {
				return err
			}
			if len(role.Permissions) == 0 || len(role.Permissions) > 1000 {
				return ErrPermissionPreviewLimit
			}
			permissionsCount += len(role.Permissions)
			if permissionsCount > 200000 {
				return ErrPermissionPreviewLimit
			}
			if err := visit(role); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}
