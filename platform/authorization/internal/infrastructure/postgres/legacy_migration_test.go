package postgres_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"testing"

	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

//go:embed 001_authorization.sql
var initialAuthorizationMigration string

func TestUpgradeAssignmentVersionsPreservesAssignments(t *testing.T) {
	const checksum = "fd1a81899d36562410d6a353db837c56ebd1de85c4e9aeb773db015892108e4f"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(initialAuthorizationMigration))); got != checksum {
		t.Fatalf("historical migration changed: %s", got)
	}
	ctx := context.Background()
	pool := pgtest.Open(t)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA "authorization"; CREATE TABLE "authorization".schema_migrations(version integer PRIMARY KEY,checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, initialAuthorizationMigration); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".schema_migrations VALUES(1,$1)`, checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind) VALUES($1,'old role','all')`, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,'resource.read')`, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, roleID, grantActor); err != nil {
		t.Fatal(err)
	}
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var version int
	var count int
	if err := pool.QueryRow(ctx, `SELECT version FROM "authorization".assignment_versions WHERE account_id=$1`, grantActor).Scan(&version); err != nil || version != 1 {
		t.Fatalf("version not backfilled: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "authorization".role_assignments WHERE role_id=$1 AND account_id=$2`, roleID, grantActor).Scan(&count); err != nil || count != 1 {
		t.Fatalf("assignment not preserved: %v", err)
	}
}
