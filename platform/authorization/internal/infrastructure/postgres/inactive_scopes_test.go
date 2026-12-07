package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestInactiveScopeQueryFailsClosedAtLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind)
 SELECT md5('scope-bound-'||n::text)::uuid, 'scope-'||n::text, 'subtree' FROM generate_series(1,10001) n`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) SELECT id,'inactive.read' FROM "authorization".roles`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
		t.Fatal(err)
	}
	roles, err := authpg.LoadInactiveSubtreeRoles(ctx, tx, []string{"role.read"})
	if !errors.Is(err, authpg.ErrInactiveScopeScanLimit) || roles != nil {
		t.Fatalf("partial scope candidates accepted: %d %v", len(roles), err)
	}
	roles, err = authpg.LoadInactiveSubtreeRoles(ctx, tx, []string{"role.read", "inactive.read"})
	if err != nil || len(roles) != 0 {
		t.Fatalf("known permissions selected: %d %v", len(roles), err)
	}
}

func TestInactiveScopeQueryRejectsUnversionedAssignments(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const role = "00000000-0000-4000-8000-000000000041"
	const account = "00000000-0000-4000-8000-000000000042"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO "authorization".roles(id,name,scope_kind) VALUES($1,'dormant','subtree')`, []any{role}},
		{`INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,'inactive.read')`, []any{role}},
		{`INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, []any{role, account}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
		t.Fatal(err)
	}
	roles, err := authpg.LoadInactiveSubtreeRoles(ctx, tx, []string{"role.read"})
	if !errors.Is(err, application.ErrAssignmentState) || roles != nil {
		t.Fatalf("unversioned assignment accepted: %v %v", roles, err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO "authorization".assignment_versions(account_id,version) VALUES($1,1)`, account); err != nil {
		t.Fatal(err)
	}
	roles, err = authpg.LoadInactiveSubtreeRoles(ctx, tx, []string{"role.read"})
	if err != nil || len(roles) != 1 || len(roles[0].Accounts) != 1 || roles[0].Accounts[0] != account {
		t.Fatalf("versioned assignment failed: %v %v", roles, err)
	}
}
