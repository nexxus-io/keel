package postgres_test

import (
	"context"
	"testing"

	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	orgpg "github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

func TestActiveScopeExcludesArchivedPathsAndCycles(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	store, err := orgpg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const root = "00000000-0000-4000-8000-000000000001"
	const b = "00000000-0000-4000-8000-000000000002"
	const c = "00000000-0000-4000-8000-000000000003"
	const d = "00000000-0000-4000-8000-000000000004"
	const e = "00000000-0000-4000-8000-000000000005"
	const f = "00000000-0000-4000-8000-000000000006"
	if _, err := pool.Exec(ctx, `INSERT INTO organization.units(id,parent_id,name,kind,archived) VALUES ($1,$2,'B','department',false),($3,$2,'C','department',false),($4,$1,'D','department',true),($5,$4,'E','department',false),($6,$1,'F','department',false)`, b, root, c, d, e, f); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	tree, err := orgpg.NewHierarchy(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	check := func(all bool, exact, roots []string) {
		t.Helper()
		active, allowed, err := tree.ActiveScope(ctx, all, exact, roots)
		if err != nil {
			t.Fatal(err)
		}
		activeSet, allowedSet := map[string]bool{}, map[string]bool{}
		for _, id := range active {
			activeSet[id] = true
		}
		for _, id := range allowed {
			allowedSet[id] = true
		}
		for _, id := range []string{root, b, c, d, e, f} {
			isActive, err := tree.Active(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if activeSet[id] != isActive {
				t.Fatalf("active mismatch %s", id)
			}
			want := all && isActive
			for _, x := range exact {
				if x == id && isActive {
					want = true
				}
			}
			for _, x := range roots {
				rootActive, err := tree.Active(ctx, x)
				if err != nil {
					t.Fatal(err)
				}
				child, err := tree.Descendant(ctx, x, id)
				if err != nil {
					t.Fatal(err)
				}
				if isActive && rootActive && (x == id || child) {
					want = true
				}
			}
			if allowedSet[id] != want {
				t.Fatalf("scope mismatch %s: got %v want %v", id, allowedSet[id], want)
			}
		}
	}
	check(false, []string{c, d}, []string{b, d})
	check(true, nil, nil)
	if _, err := tx.Exec(ctx, `UPDATE organization.units SET parent_id=$1 WHERE id=$2`, f, b); err != nil {
		t.Fatal(err)
	}
	check(false, []string{c}, []string{b})
	check(true, nil, nil)
}

func TestActiveScopeRejectsExcessOrganizationsWithoutPartialResult(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	store, err := orgpg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization.units(id,parent_id,name,kind) SELECT md5('scope-cap-'||n::text)::uuid,'00000000-0000-4000-8000-000000000001'::uuid,'scope-cap-'||n::text,'department' FROM generate_series(1,100000) AS n`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	tree, err := orgpg.NewHierarchy(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	active, allowed, err := tree.ActiveScope(ctx, true, nil, nil)
	if err == nil || active != nil || allowed != nil {
		t.Fatalf("oversized scope did not fail closed: active=%d allowed=%d error=%v", len(active), len(allowed), err)
	}
}
