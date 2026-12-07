package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
	orgpg "github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

const memberAccount = "00000000-0000-4000-8000-000000000098"
const noMembershipAccount = "00000000-0000-4000-8000-000000000099"

func TestMembershipsTransactionalHistoryAndPrimary(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := identity.MigrateIdentity(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := organization.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := audit.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,'member','hash')`, memberAccount); err != nil {
		t.Fatal(err)
	}
	store, err := orgpg.New(pool)
	if err != nil {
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
	selection := func(primary string, ids ...string) domain.MembershipSelection {
		t.Helper()
		s, err := domain.NewMembershipSelection(primary, ids)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Test-only composition: a real management adapter must also authenticate
	// and authorize the actor and target, not just lock the target account.
	replace := func(expected int64, s domain.MembershipSelection) (int64, bool, error) {
		var version int64
		var changed bool
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var id string
			if err := tx.QueryRow(ctx, `SELECT id::text FROM identity.accounts WHERE id=$1 FOR SHARE`, memberAccount).Scan(&id); err != nil {
				return err
			}
			return orgpg.WithTree(ctx, tx, func(tree *orgpg.TreeTx) error {
				var err error
				version, changed, err = tree.ReplaceMemberships(ctx, memberAccount, expected, s)
				if err != nil {
					return err
				}
				if !changed {
					return nil
				}
				event, err := audit.Success(memberAccount, "user.membership_update", "user", memberAccount)
				if err != nil {
					return err
				}
				return audit.Record(ctx, tx, event)
			})
		})
		if err != nil {
			return 0, false, err
		}
		return version, changed, nil
	}
	version, changed, err := replace(0, selection(first, first, second))
	if err != nil || !changed || version != 1 {
		t.Fatalf("create selection: %d %v %v", version, changed, err)
	}
	var oldID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM organization.memberships WHERE account_id=$1 AND organization_id=$2 AND ended_at IS NULL`, memberAccount, first).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	version, changed, err = replace(1, selection(second, first, second))
	if err != nil || !changed || version != 2 {
		t.Fatalf("change primary: %d %v %v", version, changed, err)
	}
	var retained string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM organization.memberships WHERE account_id=$1 AND organization_id=$2 AND ended_at IS NULL`, memberAccount, first).Scan(&retained); err != nil || retained != oldID {
		t.Fatalf("membership ID changed: %v", err)
	}
	version, changed, err = replace(2, selection(second, second, first))
	if err != nil || changed || version != 2 {
		t.Fatalf("no-op: %d %v %v", version, changed, err)
	}
	if _, _, err := replace(1, selection(first, first)); !errors.Is(err, domain.ErrVersion) {
		t.Fatalf("stale selection accepted: %v", err)
	}
	if _, _, err := replace(2, selection(third, third)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing organization accepted: %v", err)
	}

	reader, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback(context.Background())
	tree, err := organization.NewHierarchy(ctx, reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tree.PrimaryOrganization(ctx, memberAccount); err != nil || got != second {
		t.Fatalf("primary=%q: %v", got, err)
	}
	if got, err := tree.PrimaryOrganization(ctx, noMembershipAccount); err != nil || got != "" {
		t.Fatalf("empty membership=%q: %v", got, err)
	}
	other, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, `SET LOCAL lock_timeout='150ms'`); err != nil {
		t.Fatal(err)
	}
	_, err = other.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, orgpg.TreeLockID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		_ = other.Rollback(ctx)
		t.Fatalf("membership/tree lock not held: %v", err)
	}
	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reader.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Both competing replacements use version 2; only one may commit.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, s := range []domain.MembershipSelection{selection(first, first), selection(second, second)} {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, _, err := replace(2, s); results <- err }()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrVersion) {
			conflicts++
		} else {
			t.Fatalf("concurrent replacement: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent changes success=%d conflicts=%d", successes, conflicts)
	}
	var active, ended, auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE ended_at IS NULL),count(*) FILTER(WHERE ended_at IS NOT NULL) FROM organization.memberships WHERE account_id=$1`, memberAccount).Scan(&active, &ended); err != nil || active != 1 || ended != 1 {
		t.Fatalf("membership history active=%d ended=%d: %v", active, ended, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE action='user.membership_update'`).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatalf("audit count=%d: %v", auditCount, err)
	}
	// Corrupted data without a primary must not silently expand or select a scope.
	if _, err := pool.Exec(ctx, `UPDATE organization.memberships SET is_primary=false WHERE account_id=$1 AND ended_at IS NULL`, memberAccount); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tree, err := organization.NewHierarchy(ctx, tx)
		if err != nil {
			return err
		}
		_, err = tree.PrimaryOrganization(ctx, memberAccount)
		return err
	}); !errors.Is(err, domain.ErrInvalidMembership) {
		t.Fatalf("missing primary accepted: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE organization.memberships SET is_primary=true WHERE account_id=$1 AND ended_at IS NULL`, memberAccount); err != nil {
		t.Fatal(err)
	}
	// Returning to an organization creates a new appointment; the ended
	// appointment remains in history with its original ID.
	var removedOrg, removedID, activePrimary string
	if err := pool.QueryRow(ctx, `SELECT organization_id::text,id::text FROM organization.memberships WHERE account_id=$1 AND ended_at IS NOT NULL`, memberAccount).Scan(&removedOrg, &removedID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT organization_id::text FROM organization.memberships WHERE account_id=$1 AND ended_at IS NULL AND is_primary`, memberAccount).Scan(&activePrimary); err != nil {
		t.Fatal(err)
	}
	version, changed, err = replace(3, selection(activePrimary, first, second))
	if err != nil || !changed || version != 4 {
		t.Fatalf("restore membership: %d %v %v", version, changed, err)
	}
	var newID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM organization.memberships WHERE account_id=$1 AND organization_id=$2 AND ended_at IS NULL`, memberAccount, removedOrg).Scan(&newID); err != nil || newID == removedID {
		t.Fatalf("historical membership ID reused: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE action='user.membership_update'`).Scan(&auditCount); err != nil || auditCount != 4 {
		t.Fatalf("restore audit count=%d: %v", auditCount, err)
	}
	// The durable membership change must roll back when audit cannot be saved.
	if _, err := pool.Exec(ctx, `DROP TABLE audit.events`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := replace(4, selection(first, first)); err == nil {
		t.Fatal("audit failure accepted")
	}
	if err := pool.QueryRow(ctx, `SELECT version FROM organization.membership_sets WHERE account_id=$1`, memberAccount).Scan(&version); err != nil || version != 4 {
		t.Fatalf("failed audit changed version: %d %v", version, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM organization.memberships WHERE account_id=$1 AND ended_at IS NULL`, memberAccount).Scan(&active); err != nil || active != 2 {
		t.Fatalf("failed audit changed memberships: %v", err)
	}
}
