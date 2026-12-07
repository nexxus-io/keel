package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization"
)

const grantActor = "00000000-0000-4000-8000-000000000090"
const otherActor = "00000000-0000-4000-8000-000000000091"
const orgFirst = "00000000-0000-4000-8000-000000000081"
const orgOther = "00000000-0000-4000-8000-000000000082"
const orgChild = "00000000-0000-4000-8000-000000000083"
const orgArchived = "00000000-0000-4000-8000-000000000084"
const orgBehindArchived = "00000000-0000-4000-8000-000000000085"
const orgRoot = "00000000-0000-4000-8000-000000000001"
const roleOther = "00000000-0000-4000-8000-000000000012"
const roleDisabled = "00000000-0000-4000-8000-000000000013"
const roleDynamic = "00000000-0000-4000-8000-000000000014"

func TestLoadAssignedRolesAndLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := organization.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, o := range []struct {
		id, parent, name string
		archived         bool
	}{
		{orgFirst, orgRoot, "first", false}, {orgOther, orgRoot, "other", false}, {orgChild, orgFirst, "child", false},
		{orgArchived, orgFirst, "archived", true}, {orgBehindArchived, orgArchived, "behind archived", false},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO organization.units(id,parent_id,name,kind,archived) VALUES($1,$2,$3,'department',$4)`, o.id, o.parent, o.name, o.archived); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization.membership_sets(account_id,version) VALUES($1,1)`, grantActor); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization.memberships(id,account_id,organization_id,is_primary) VALUES($1,$2,$3,true)`, "00000000-0000-4000-8000-000000000095", grantActor, orgFirst); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		id, name, scope, permission string
		enabled                     bool
		actor                       string
	}{
		{roleID, "reader", "custom", "resource.read", true, grantActor},
		{secondRoleID, "writer", "all", "resource.update", true, grantActor},
		{roleDisabled, "disabled", "all", "resource.read", false, grantActor},
		{roleOther, "other user", "all", "resource.delete", true, otherActor},
		{roleDynamic, "dynamic", "subtree", "resource.inspect", true, grantActor},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind,enabled) VALUES($1,$2,$3,$4)`, r.id, r.name, r.scope, r.enabled); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,$2)`, r.id, r.permission); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, r.id, r.actor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".assignment_versions(account_id,version) VALUES($1,1),($2,1)`, grantActor, otherActor); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_scope_organizations(role_id,organization_id) VALUES($1,$2)`, roleID, orgFirst); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE "authorization".roles SET scope_descendants=true WHERE id=$1`, roleID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	tree, err := organization.NewHierarchy(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := authpg.LoadRolesForAccount(ctx, tx, grantActor)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 3 {
		t.Fatalf("loaded %d roles, want 3 enabled assignments", len(roles))
	}
	primary, err := tree.PrimaryOrganization(ctx, grantActor)
	if err != nil || primary != orgFirst {
		t.Fatalf("real primary organization: %s %v", primary, err)
	}
	e, err := domain.NewEvaluator(grantActor, primary, roles, tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action domain.PermissionCode
		org    string
		want   bool
	}{
		{"resource.read", orgFirst, true}, {"resource.read", orgChild, true}, {"resource.read", orgBehindArchived, false}, {"resource.read", orgOther, false}, {"resource.update", orgOther, true}, {"resource.delete", orgFirst, false}, {"resource.inspect", orgChild, true}, {"resource.inspect", orgOther, false},
	} {
		ok, err := e.Allows(ctx, tc.action, domain.Target{OrganizationID: tc.org})
		if err != nil || ok != tc.want {
			t.Fatalf("%s %s: %v, %v", tc.action, tc.org, ok, err)
		}
	}
	other, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, `SET LOCAL lock_timeout='150ms'`); err != nil {
		t.Fatal(err)
	}
	_, err = other.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		_ = other.Rollback(ctx)
		t.Fatalf("role lock not held: %v", err)
	}
	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	other, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.Exec(ctx, `SET LOCAL lock_timeout='150ms'`); err != nil {
		t.Fatal(err)
	}
	_, err = organization.NewHierarchy(ctx, other)
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		_ = other.Rollback(ctx)
		t.Fatalf("organization lock not held: %v", err)
	}
	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM "authorization".role_assignments WHERE role_id=$1 AND account_id=$2`, roleID, grantActor)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		roles, err := authpg.LoadRolesForAccount(ctx, tx, grantActor)
		if err != nil {
			return err
		}
		if len(roles) != 2 || roles[0].ID() != secondRoleID || roles[1].ID() != roleDynamic {
			t.Fatalf("revocation not reflected: %+v", roles)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
