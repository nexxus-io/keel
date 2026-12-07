package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestPermissionPreviewUsesOneSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const first = "00000000-0000-4000-8000-000000000031"
	const second = "00000000-0000-4000-8000-000000000032"
	for _, role := range []struct{ id, name string }{{first, "first"}, {second, "second"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind) VALUES($1,$2,'all')`, role.id, role.name); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,'asset.read')`, role.id); err != nil {
			t.Fatal(err)
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		seen := 0
		err := authpg.VisitPermissionSnapshots(ctx, pool, func(role authpg.RolePermissionSnapshot) error {
			seen++
			if seen == 1 {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if len(role.Permissions) != 1 || role.Permissions[0] != "asset.read" {
				return fmt.Errorf("mixed snapshots for role %s: %v", role.ID, role.Permissions)
			}
			return nil
		})
		if err == nil && seen != 2 {
			err = fmt.Errorf("got %d roles", seen)
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("preview did not start")
	}
	if _, err := pool.Exec(ctx, `UPDATE "authorization".role_permissions SET permission='asset.update' WHERE role_id=$1`, second); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("preview did not finish")
	}
	var current string
	if err := pool.QueryRow(ctx, `SELECT permission FROM "authorization".role_permissions WHERE role_id=$1`, second).Scan(&current); err != nil || current != "asset.update" {
		t.Fatalf("concurrent update missing: %q %v", current, err)
	}
}
