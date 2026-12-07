package migrate_test

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/foundation/migrate"
)

func TestRejectInvalidMigrations(t *testing.T) {
	pool := &pgxpool.Pool{}
	for _, tc := range []struct {
		schema   string
		lock     int64
		versions []migrate.Migration
	}{
		{"Bad-Schema", 1, []migrate.Migration{{Version: 1, SQL: "SELECT 1"}}},
		{"identity", 0, []migrate.Migration{{Version: 1, SQL: "SELECT 1"}}},
		{"identity", 1, []migrate.Migration{{Version: 2, SQL: "SELECT 1"}, {Version: 1, SQL: "SELECT 1"}}},
		{"identity", 1, []migrate.Migration{{Version: math.MaxInt32 + 1, SQL: "SELECT 1"}}},
	} {
		if _, err := migrate.New(pool, tc.schema, tc.lock, tc.versions); !errors.Is(err, migrate.ErrInvalidMigrations) {
			t.Fatalf("invalid configuration accepted: %v", err)
		}
	}
}

func TestMigrationUpgradeRollbackAndConcurrentApply(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set KEEL_TEST_DATABASE_URL to a dedicated PostgreSQL test instance")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "xhd_test_" + hex.EncodeToString(nonce[:])
	lockID := int64(binary.BigEndian.Uint64(nonce[:8]) & math.MaxInt64)
	if lockID == 0 {
		lockID = 1
	}
	qualified := pgx.Identifier{schema}.Sanitize()
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+qualified+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	v1 := []migrate.Migration{{Version: 1, SQL: fmt.Sprintf(`CREATE TABLE %s.items (id integer PRIMARY KEY); INSERT INTO %s.items(id) VALUES (1)`, qualified, qualified)}}
	r1, err := migrate.New(pool, schema, lockID, v1)
	if err != nil {
		t.Fatal(err)
	}
	if err := r1.Check(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("missing history accepted: %v", err)
	}
	if err := r1.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r1.Check(ctx); err != nil {
		t.Fatal(err)
	}
	v2 := append(append([]migrate.Migration{}, v1...), migrate.Migration{Version: 2, SQL: fmt.Sprintf(`ALTER TABLE %s.items ADD COLUMN enabled boolean NOT NULL DEFAULT true`, qualified)})
	r2, err := migrate.New(pool, schema, lockID, v2)
	if err != nil {
		t.Fatal(err)
	}
	if err := r2.Check(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("pending migration accepted: %v", err)
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	if err := r2.CheckHistoryAtLeast(ctx, tx, 1); err != nil {
		t.Fatalf("valid older prefix rejected: %v", err)
	}
	if err := r2.CheckHistoryAtLeast(ctx, tx, 2); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("missing minimum version accepted: %v", err)
	}
	if err := r2.CheckHistoryAtLeast(ctx, tx, 99); !errors.Is(err, migrate.ErrInvalidMigrations) {
		t.Fatalf("unknown minimum accepted: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- r2.Apply(ctx) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migration: %v", err)
		}
	}
	if err := r2.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r1.Check(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("newer schema accepted by old release: %v", err)
	}
	tx, err = pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	if err := r1.CheckHistoryAtLeast(ctx, tx, 1); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("unknown newer migration accepted: %v", err)
	}
	if err := r2.CheckHistoryAtLeast(ctx, tx, 1); err != nil {
		t.Fatalf("valid current history rejected: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM `+qualified+`.items WHERE id=1`).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("existing row not preserved: %v", err)
	}

	tampered := append([]migrate.Migration{}, v2...)
	tampered[0].SQL += " -- changed"
	rTampered, err := migrate.New(pool, schema, lockID, tampered)
	if err != nil {
		t.Fatal(err)
	}
	if err := rTampered.Apply(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("modified historical migration accepted: %v", err)
	}

	failing := append(append([]migrate.Migration{}, v2...), migrate.Migration{Version: 3, SQL: fmt.Sprintf(`ALTER TABLE %s.items ADD COLUMN should_rollback integer; SELECT 1/0`, qualified)})
	rFailing, err := migrate.New(pool, schema, lockID, failing)
	if err != nil {
		t.Fatal(err)
	}
	if err := rFailing.Apply(ctx); err == nil {
		t.Fatal("failing migration succeeded")
	}
	var rolledBack bool
	if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM information_schema.columns WHERE table_schema=$1 AND table_name='items' AND column_name='should_rollback')`, schema).Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("failed migration did not roll back: %v", err)
	}
	if err := r2.Check(ctx); err != nil {
		t.Fatalf("failed migration changed history: %v", err)
	}

	rogue := schema + "_untracked"
	rogueQualified := pgx.Identifier{rogue}.Sanitize()
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+rogueQualified+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	if _, err := pool.Exec(ctx, `CREATE SCHEMA `+rogueQualified+`; CREATE TABLE `+rogueQualified+`.existing(id integer)`); err != nil {
		t.Fatal(err)
	}
	rUntracked, err := migrate.New(pool, rogue, lockID+1, []migrate.Migration{{Version: 1, SQL: fmt.Sprintf(`CREATE TABLE %s.new_table(id integer)`, rogueQualified)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := rUntracked.Apply(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("untracked schema accepted: %v", err)
	}
	var noHistory bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NULL`, rogue+".schema_migrations").Scan(&noHistory); err != nil || !noHistory {
		t.Fatalf("untracked schema migration not rolled back: %v", err)
	}

	functionSchema := schema + "_function"
	functionQualified := pgx.Identifier{functionSchema}.Sanitize()
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+functionQualified+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	if _, err := pool.Exec(ctx, `CREATE SCHEMA `+functionQualified+`; CREATE FUNCTION `+functionQualified+`.existing() RETURNS integer LANGUAGE sql AS 'SELECT 1'`); err != nil {
		t.Fatal(err)
	}
	rFunction, err := migrate.New(pool, functionSchema, lockID+2, []migrate.Migration{{Version: 1, SQL: fmt.Sprintf(`CREATE TABLE %s.new_table(id integer)`, functionQualified)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := rFunction.Apply(ctx); !errors.Is(err, migrate.ErrHistoryMismatch) {
		t.Fatalf("schema with untracked function accepted: %v", err)
	}
}
