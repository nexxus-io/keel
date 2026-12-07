package postgres_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"testing"

	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization"
)

//go:embed 001_organization.sql
var oldOrganizationMigration string

func TestUpgradeOrganizationV1WithoutChangingExistingRows(t *testing.T) {
	const checksum = "2f5bc12858517ef99780bab7295ca44c05d40314298b0bfd586561c0447131b4"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(oldOrganizationMigration))); got != checksum {
		t.Fatalf("historical migration changed: %s", got)
	}
	ctx := context.Background()
	pool := pgtest.Open(t)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA organization; CREATE TABLE organization.schema_migrations(version integer PRIMARY KEY,checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, oldOrganizationMigration); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization.schema_migrations VALUES(1,$1)`, checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE organization.units SET name='preserved root' WHERE id=$1`, root); err != nil {
		t.Fatal(err)
	}
	if err := organization.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var name string
	var version int
	if err := pool.QueryRow(ctx, `SELECT name FROM organization.units WHERE id=$1`, root).Scan(&name); err != nil || name != "preserved root" {
		t.Fatalf("root not preserved: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT max(version) FROM organization.schema_migrations`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("membership migration missing: %v", err)
	}
}
