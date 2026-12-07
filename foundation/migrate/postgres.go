// Package migrate applies ordered, checksummed PostgreSQL migrations.
package migrate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidMigrations = errors.New("invalid migration configuration")
	ErrHistoryMismatch   = errors.New("migration history mismatch")
)
var schemaName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

type Migration struct {
	Version int64
	SQL     string
}
type Runner struct {
	pool       *pgxpool.Pool
	schema     string
	lockID     int64
	migrations []Migration
}

// New requires a stable, unique advisory lock ID for the owning context. SQL
// is trusted application code and must not contain transaction-control commands.
func New(pool *pgxpool.Pool, schema string, lockID int64, migrations []Migration) (*Runner, error) {
	if pool == nil || !schemaName.MatchString(schema) || lockID == 0 || len(migrations) == 0 {
		return nil, ErrInvalidMigrations
	}
	items := slices.Clone(migrations)
	for i, migration := range items {
		if migration.Version <= 0 || migration.Version > math.MaxInt32 || strings.TrimSpace(migration.SQL) == "" || (i > 0 && migration.Version <= items[i-1].Version) {
			return nil, ErrInvalidMigrations
		}
	}
	return &Runner{pool: pool, schema: schema, lockID: lockID, migrations: items}, nil
}

// Apply holds one transaction and advisory lock while validating all prior
// checksums and applying remaining versions. Failure rolls back the batch.
func (r *Runner) Apply(ctx context.Context) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, r.lockID); err != nil {
			return err
		}
		schema := pgx.Identifier{r.schema}.Sanitize()
		if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS `+schema+`.schema_migrations (version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
			return err
		}
		applied, err := r.validate(ctx, tx)
		if err != nil {
			return err
		}
		if applied == 0 {
			var existingObjects bool
			err := tx.QueryRow(ctx, `SELECT
				EXISTS(SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1 AND c.relname<>'schema_migrations' AND c.relkind IN ('r','p','v','m','S','f','c'))
				OR EXISTS(SELECT 1 FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=$1)
				OR EXISTS(SELECT 1 FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname=$1 AND t.typrelid=0 AND t.typelem=0)`, r.schema).Scan(&existingObjects)
			if err != nil {
				return err
			}
			if existingObjects {
				return fmt.Errorf("%w: schema has objects without recorded migrations", ErrHistoryMismatch)
			}
		}
		for _, migration := range r.migrations[applied:] {
			if _, err := tx.Exec(ctx, migration.SQL); err != nil {
				return fmt.Errorf("migration %d failed: %w", migration.Version, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO `+schema+`.schema_migrations(version,checksum) VALUES($1,$2)`, migration.Version, checksum(migration.SQL)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Check verifies the complete history without running DDL; a database from a
// newer or incomplete migration set is rejected until compatibility is known.
func (r *Runner) Check(ctx context.Context) error {
	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, r.schema+".schema_migrations").Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrHistoryMismatch
		}
		applied, err := r.validate(ctx, tx)
		if err != nil {
			return err
		}
		if applied != len(r.migrations) {
			return ErrHistoryMismatch
		}
		return nil
	})
}

// CheckHistoryAtLeast validates a known migration prefix in the caller's
// transaction. It rejects changed checksums, gaps and versions unknown to this
// binary. The caller must establish a consistent snapshot and decide which
// minimum version its own read-only operation actually understands. This is
// not a general claim that old and new application versions can run together.
func (r *Runner) CheckHistoryAtLeast(ctx context.Context, tx pgx.Tx, minimumVersion int64) error {
	if r == nil || tx == nil {
		return ErrInvalidMigrations
	}
	found := false
	for _, m := range r.migrations {
		if m.Version == minimumVersion {
			found = true
			break
		}
	}
	if !found {
		return ErrInvalidMigrations
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, r.schema+".schema_migrations").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrHistoryMismatch
	}
	applied, err := r.validate(ctx, tx)
	if err != nil {
		return err
	}
	if applied == 0 || r.migrations[applied-1].Version < minimumVersion {
		return ErrHistoryMismatch
	}
	return nil
}

func (r *Runner) validate(ctx context.Context, tx pgx.Tx) (int, error) {
	rows, err := tx.Query(ctx, `SELECT version,checksum FROM `+pgx.Identifier{r.schema}.Sanitize()+`.schema_migrations ORDER BY version`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var version int64
		var hash string
		if err := rows.Scan(&version, &hash); err != nil {
			return 0, err
		}
		if count >= len(r.migrations) {
			return 0, fmt.Errorf("%w: database has unexpected version %d", ErrHistoryMismatch, version)
		}
		if version != r.migrations[count].Version {
			return 0, fmt.Errorf("%w: unexpected version %d, expected %d", ErrHistoryMismatch, version, r.migrations[count].Version)
		}
		if hash != checksum(r.migrations[count].SQL) {
			return 0, fmt.Errorf("%w: checksum differs for version %d", ErrHistoryMismatch, version)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return count, nil
}

func checksum(sql string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(sql))) }
