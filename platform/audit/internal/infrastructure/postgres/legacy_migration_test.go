package postgres_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"testing"
)

//go:embed 001_audit.sql
var legacy string

func TestAuditQueryMigrationPreservesEvents(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA audit; CREATE TABLE audit.schema_migrations(version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	const originalChecksum = "217e96201fdd97d7f033b7361541150bbf9af26ffdc697c1f35f6d23cc98b424"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(legacy)))
	if sum != originalChecksum {
		t.Fatalf("original audit migration changed: %s", sum)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit.schema_migrations VALUES(1,$1)`, sum); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit.events(actor_id,action,target_kind,target_id) VALUES('00000000-0000-4000-8000-000000000001','user.create','user','legacy')`); err != nil {
		t.Fatal(err)
	}
	if err := audit.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := audit.Check(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var n int
	var version int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE target_id='legacy'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("event missing: %d %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT max(version) FROM audit.schema_migrations`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("migration version: %d %v", version, err)
	}
}
