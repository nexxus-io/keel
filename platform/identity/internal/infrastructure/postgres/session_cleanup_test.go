package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	identitypg "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestPruneExpiredSessionsPreservesLiveSessionsAndSkipsLocks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	store, err := identitypg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES('00000000-0000-4000-8000-000000000001','cleanup-user','hash')`); err != nil {
		t.Fatal(err)
	}
	for i, hours := range []int{-72, -60, -48, -1, 24} {
		id := fmt.Sprintf("session-%d", i)
		if _, err := pool.Exec(ctx, `INSERT INTO identity.sessions(id,account_id,account_version,refresh_hash,expires_at,revoked_at) VALUES($1,'00000000-0000-4000-8000-000000000001',1,$2,statement_timestamp()+make_interval(hours=>$3),CASE WHEN $3 > 0 THEN statement_timestamp() ELSE NULL END)`, id, []byte{byte(i)}, hours); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO identity.used_refresh_tokens(token_hash,session_id) VALUES(decode(lpad(to_hex($1::int),64,'0'),'hex'),$2)`, i+1, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range []int{0, -1, 1001} {
		if _, err := store.PruneExpiredSessions(ctx, limit); err == nil {
			t.Fatalf("accepted cleanup limit %d", limit)
		}
	}
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.Background()) }()
	if _, err := hold.Exec(ctx, `SELECT id FROM identity.sessions WHERE id='session-0' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	if n, err := store.PruneExpiredSessions(ctx, 1); err != nil || n != 1 {
		t.Fatalf("first batch: %d, %v", n, err)
	}
	var present bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.sessions WHERE id='session-0') AND NOT EXISTS(SELECT 1 FROM identity.sessions WHERE id='session-1') AND NOT EXISTS(SELECT 1 FROM identity.used_refresh_tokens WHERE session_id='session-1')`).Scan(&present); err != nil || !present {
		t.Fatalf("locked session or cascade incorrect: %v %v", present, err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := store.PruneExpiredSessions(ctx, 1000); err != nil || n != 2 {
		t.Fatalf("second batch: %d, %v", n, err)
	}
	if n, err := store.PruneExpiredSessions(ctx, 1000); err != nil || n != 0 {
		t.Fatalf("repeat batch: %d, %v", n, err)
	}
	var sessions, history int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM identity.sessions),(SELECT count(*) FROM identity.used_refresh_tokens)`).Scan(&sessions, &history); err != nil || sessions != 2 || history != 2 {
		t.Fatalf("valid/grace sessions or history lost: sessions=%d history=%d err=%v", sessions, history, err)
	}
	var expiryIndex bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('identity.identity_sessions_expiry') IS NOT NULL`).Scan(&expiryIndex); err != nil || !expiryIndex {
		t.Fatalf("expiry index missing: %v", err)
	}
}
