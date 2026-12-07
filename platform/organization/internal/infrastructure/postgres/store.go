// Package postgres stores the organization tree. It is not a management API.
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
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
)

//go:embed 001_organization.sql
var initialMigration string

//go:embed 002_memberships.sql
var membershipMigration string

// TreeLockID serializes every tree mutation, including moves, to prevent two
// individually valid concurrent operations from creating a cycle. Future
// organization mutation adapters must acquire the same lock before reading.
const TreeLockID int64 = pglocks.OrganizationTree
const migrationLockID int64 = pglocks.OrganizationMigration

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("organization PostgreSQL pool is required")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Migrate(ctx context.Context) error {
	r, err := s.migrations()
	if err != nil {
		return err
	}
	return r.Apply(ctx)
}

func (s *Store) Check(ctx context.Context) error {
	r, err := s.migrations()
	if err != nil {
		return err
	}
	if err := r.Check(ctx); err != nil {
		return err
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('organization.units') IS NOT NULL AND to_regclass('organization.memberships') IS NOT NULL AND to_regclass('organization.membership_sets') IS NOT NULL`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("organization tables are missing")
	}
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM organization.units WHERE id='00000000-0000-4000-8000-000000000001' AND parent_id IS NULL AND NOT archived)`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("organization root is missing or inactive")
	}
	return nil
}

func (s *Store) migrations() (*migrate.Runner, error) {
	return migrate.New(s.pool, "organization", migrationLockID, []migrate.Migration{{Version: 1, SQL: initialMigration}, {Version: 2, SQL: membershipMigration}})
}

// Create and Revise are internal building blocks. They must not be exposed
// until authorization, scope checks and audit share the write transaction.
func (s *Store) Create(ctx context.Context, unit domain.Unit) error {
	return s.withTree(ctx, func(tx *TreeTx) error { return tx.Create(ctx, unit) })
}

// TreeTx operates within a caller-owned transaction after acquiring the tree
// lock. It is infrastructure-only; domain/application ports must not leak pgx.
type treeExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}
type TreeTx struct{ tx treeExecutor }

func (t *TreeTx) Create(ctx context.Context, unit domain.Unit) error {
	if unit.IsRoot() || unit.Version() != 1 {
		return domain.ErrInvalid
	}
	if err := requireParent(ctx, t.tx, unit.Parent(), unit.ID()); err != nil {
		return err
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO organization.units(id,parent_id,name,kind,description) VALUES($1,$2,$3,$4,$5)`, unit.ID(), unit.Parent(), unit.Name(), unit.Kind(), unit.Description())
	return mapError(err)
}

func (s *Store) Get(ctx context.Context, id string) (domain.Unit, error) {
	return load(ctx, s.pool, id, false)
}

func (s *Store) Revise(ctx context.Context, id string, expected int64, parent, name string, kind domain.Kind, description string) (domain.Unit, error) {
	var updated domain.Unit
	err := s.withTree(ctx, func(tx *TreeTx) error {
		var err error
		updated, err = tx.Revise(ctx, id, expected, parent, name, kind, description)
		return err
	})
	if err != nil {
		return domain.Unit{}, err
	}
	return updated, nil
}

// Get returns the current active unit under the caller's tree lock.
func (t *TreeTx) Get(ctx context.Context, id string) (domain.Unit, error) {
	if !domain.ValidAccountID(id) {
		return domain.Unit{}, domain.ErrInvalid
	}
	return load(ctx, t.tx, id, false)
}

func (t *TreeTx) Revise(ctx context.Context, id string, expected int64, parent, name string, kind domain.Kind, description string) (domain.Unit, error) {
	current, err := load(ctx, t.tx, id, true)
	if err != nil {
		return domain.Unit{}, err
	}
	updated, err := current.Revise(expected, parent, name, kind, description)
	if err != nil {
		return domain.Unit{}, err
	}
	if !updated.IsRoot() {
		if err := requireParent(ctx, t.tx, updated.Parent(), id); err != nil {
			return domain.Unit{}, err
		}
	}
	tag, err := t.tx.Exec(ctx, `UPDATE organization.units SET parent_id=NULLIF($2,'')::uuid,name=$3,kind=$4,description=$5,version=$6 WHERE id=$1 AND version=$7 AND NOT archived`, id, updated.Parent(), updated.Name(), updated.Kind(), updated.Description(), updated.Version(), expected)
	if err != nil {
		return domain.Unit{}, mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return domain.Unit{}, domain.ErrVersion
	}
	return updated, nil
}

// WithTree joins an existing database transaction. Its caller owns commit or
// rollback and must hold the lock through commit; a returned error must abort
// the transaction. Cross-context lock ordering remains to be designed.
func WithTree(ctx context.Context, tx treeExecutor, fn func(*TreeTx) error) error {
	if tx == nil || fn == nil {
		return errors.New("organization transaction and callback are required")
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, TreeLockID); err != nil {
		return err
	}
	return fn(&TreeTx{tx: tx})
}

func (s *Store) withTree(ctx context.Context, fn func(*TreeTx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return WithTree(ctx, tx, fn)
	})
}

type queryRower interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func load(ctx context.Context, db queryRower, id string, lock bool) (domain.Unit, error) {
	var storedID, parent, name, kind, description string
	var version int64
	query := `SELECT id::text,COALESCE(parent_id::text,''),name,kind,description,version FROM organization.units WHERE id=$1 AND NOT archived`
	if lock {
		query += ` FOR UPDATE`
	}
	err := db.QueryRow(ctx, query, id).Scan(&storedID, &parent, &name, &kind, &description, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Unit{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Unit{}, err
	}
	return domain.Restore(storedID, parent, name, domain.Kind(kind), description, version)
}

// Tree mutations are serialized by TreeLockID. UNION prevents an endless
// recursive scan even if imported or manually modified data is already cyclic.
func requireParent(ctx context.Context, tx treeExecutor, parent, child string) error {
	var found, cycle, reachesRoot bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE chain AS (
		SELECT id,parent_id FROM organization.units WHERE id=$1 AND NOT archived
		UNION SELECT u.id,u.parent_id FROM organization.units u JOIN chain c ON u.id=c.parent_id WHERE NOT u.archived
	) SELECT EXISTS(SELECT FROM chain), EXISTS(SELECT FROM chain WHERE id=$2), EXISTS(SELECT FROM chain WHERE parent_id IS NULL)`, parent, child).Scan(&found, &cycle, &reachesRoot)
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrNotFound
	}
	if cycle {
		return domain.ErrCycle
	}
	if !reachesRoot {
		return domain.ErrInvalid
	}
	return nil
}

func mapError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "organization_units_sibling_name" {
		return domain.ErrDuplicate
	}
	return err
}
