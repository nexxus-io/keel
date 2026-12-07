package postgres

import (
	"context"
	"testing"

	"github.com/nexxus-io/keel/foundation/migrate"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestUpgradePreservesOverridesAndRejectsOldSchema(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	// The preceding development version used authorization's migration lock.
	// This test runs versions sequentially, as required for the lock change.
	old, err := migrate.New(pool, "navigation", 6549132901, []migrate.Migration{{Version: 1, SQL: initialMigration}})
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO navigation.entry_overrides(owner,entry_id,title,icon,sort_order,hidden,version) VALUES('test-owner','users','定制用户','users',7,true,5)`); err != nil {
		t.Fatal(err)
	}
	if err = Check(ctx, pool); err == nil {
		t.Fatal("new code accepted an old schema")
	}
	if err = Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err = Check(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var title, icon string
	var order int
	var hidden, useDefault bool
	var version int64
	if err = pool.QueryRow(ctx, `SELECT title,icon,sort_order,hidden,version,use_default FROM navigation.entry_overrides WHERE owner='test-owner' AND entry_id='users'`).Scan(&title, &icon, &order, &hidden, &version, &useDefault); err != nil {
		t.Fatal(err)
	}
	if title != "定制用户" || icon != "users" || order != 7 || !hidden || version != 5 || useDefault {
		t.Fatalf("override changed: %q %q %d %t %d %t", title, icon, order, hidden, version, useDefault)
	}
	if err = old.Check(ctx); err == nil {
		t.Fatal("old code accepted a newer schema")
	}
}
