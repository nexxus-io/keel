package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
	orgpg "github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

const root = "00000000-0000-4000-8000-000000000001"
const first = "00000000-0000-4000-8000-000000000002"
const second = "00000000-0000-4000-8000-000000000003"
const third = "00000000-0000-4000-8000-000000000004"
const fourth = "00000000-0000-4000-8000-000000000006"

func TestTreePostgres(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	store, err := orgpg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	if err := store.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if err := audit.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ id, name string }{{first, "A"}, {second, "B"}} {
		u, err := domain.New(v.id, root, v.name, domain.Department, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	duplicate, err := domain.New(third, root, "a", domain.Team, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, duplicate); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate name: %v", err)
	}
	missingParent, err := domain.New(third, "00000000-0000-4000-8000-000000000099", "C", domain.Team, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, missingParent); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing parent accepted: %v", err)
	}
	if _, err := store.Revise(ctx, second, 1, root, "a", domain.Department, ""); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate rename: %v", err)
	}
	if unchanged, err := store.Get(ctx, second); err != nil || unchanged.Name() != "B" || unchanged.Version() != 1 {
		t.Fatalf("failed rename changed row: %v", err)
	}
	if _, err := store.Revise(ctx, root, 1, first, "组织", domain.Company, ""); !errors.Is(err, domain.ErrRoot) {
		t.Fatalf("root move: %v", err)
	}
	if renamed, err := store.Revise(ctx, root, 1, "", "平台", domain.Company, ""); err != nil || renamed.Version() != 2 {
		t.Fatalf("root rename: %v", err)
	}
	if _, err := store.Revise(ctx, first, 2, root, "A", domain.Department, ""); !errors.Is(err, domain.ErrVersion) {
		t.Fatalf("stale write: %v", err)
	}
	// Real organization and audit writes join the caller-owned transaction.
	thirdUnit, err := domain.New(third, root, "C", domain.Team, "")
	if err != nil {
		t.Fatal(err)
	}
	event, err := audit.Success("00000000-0000-4000-8000-000000000005", "organization.create", "organization", third)
	if err != nil {
		t.Fatal(err)
	}
	aborted := errors.New("abort transaction")
	err = pgx.BeginFunc(ctx, pool, func(raw pgx.Tx) error {
		return orgpg.WithTree(ctx, raw, func(tree *orgpg.TreeTx) error {
			if err := tree.Create(ctx, thirdUnit); err != nil {
				return err
			}
			if err := audit.Record(ctx, raw, event); err != nil {
				return err
			}
			return aborted
		})
	})
	if !errors.Is(err, aborted) {
		t.Fatalf("caller transaction: %v", err)
	}
	if _, err := store.Get(ctx, third); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("organization not rolled back: %v", err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events`).Scan(&auditCount); err != nil || auditCount != 0 {
		t.Fatalf("audit event not rolled back: %v", err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(raw pgx.Tx) error {
		return orgpg.WithTree(ctx, raw, func(tree *orgpg.TreeTx) error {
			if err := tree.Create(ctx, thirdUnit); err != nil {
				return err
			}
			return audit.Record(ctx, raw, event)
		})
	}); err != nil {
		t.Fatalf("commit organization and audit: %v", err)
	}
	if _, err := store.Get(ctx, third); err != nil {
		t.Fatalf("committed organization missing: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE action='organization.create' AND target_id=$1`, third).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("committed audit missing: %v", err)
	}

	// Without a shared tree lock, the two transactions can each see the old
	// tree and both commit, creating a cycle. Exactly one move may succeed.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, v := range []struct{ id, parent, name string }{{first, second, "A"}, {second, first, "B"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.Revise(ctx, v.id, 1, v.parent, v.name, domain.Department, "")
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var successes, cycles int
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrCycle) {
			cycles++
		} else {
			t.Fatalf("concurrent move: %v", err)
		}
	}
	if successes != 1 || cycles != 1 {
		t.Fatalf("concurrent moves: successes=%d cycles=%d", successes, cycles)
	}
	a, err := store.Get(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.Get(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if a.Parent() != root && b.Parent() != root {
		t.Fatal("cycle committed")
	}

	// If audit persistence fails, the enclosing use-case transaction must not
	// leave its organization write behind.
	fourthUnit, err := domain.New(fourth, root, "D", domain.Team, "")
	if err != nil {
		t.Fatal(err)
	}
	fourthEvent, err := audit.Success("00000000-0000-4000-8000-000000000005", "organization.create", "organization", fourth)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE audit.events`); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(raw pgx.Tx) error {
		return orgpg.WithTree(ctx, raw, func(tree *orgpg.TreeTx) error {
			if err := tree.Create(ctx, fourthUnit); err != nil {
				return err
			}
			return audit.Record(ctx, raw, fourthEvent)
		})
	})
	if err == nil {
		t.Fatal("audit failure accepted")
	}
	if _, err := store.Get(ctx, fourth); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("organization committed despite audit failure: %v", err)
	}
}
