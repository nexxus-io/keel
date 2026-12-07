package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/nexxus-io/keel/platform/internal/pglocks"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestNavigationLocksAreIndependentOfAuthorization(t *testing.T) {
	pool := pgtest.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	for _, id := range []int64{pglocks.AuthorizationMigration, pglocks.AuthorizationRoles} {
		if _, err := blocker.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	short, done := context.WithTimeout(ctx, 3*time.Second)
	defer done()
	if err := Migrate(short, pool); err != nil {
		t.Fatalf("navigation migration waited on an authorization lock: %v", err)
	}
	tx, err := pool.Begin(short)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if err := Lock(short, tx); err != nil {
		t.Fatalf("navigation config waited on an authorization lock: %v", err)
	}
	var acquired bool
	if err := blocker.QueryRow(short, `SELECT pg_try_advisory_xact_lock($1)`, pglocks.NavigationConfig).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if acquired {
		t.Fatal("another transaction acquired the held navigation config lock")
	}
}
