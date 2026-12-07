package postgres_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"testing"

	identitypg "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

//go:embed 002_refresh_history.sql
var v2Migration string

//go:embed 003_account_profiles.sql
var v3Migration string

func TestSessionCleanupMigrationPreservesExistingData(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA identity; CREATE TABLE identity.schema_migrations(version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, sql := range []string{legacyMigration, v2Migration, v3Migration} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(sql)))
		if _, err := pool.Exec(ctx, `INSERT INTO identity.schema_migrations(version,checksum) VALUES($1,$2)`, i+1, checksum); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES('00000000-0000-4000-8000-000000000001','old','hash'); INSERT INTO identity.sessions(id,account_id,account_version,refresh_hash,expires_at) VALUES('old-session','00000000-0000-4000-8000-000000000001',1,decode('01','hex'),statement_timestamp()+interval '1 hour'); INSERT INTO identity.used_refresh_tokens(token_hash,session_id) VALUES(decode(repeat('02',32),'hex'),'old-session')`); err != nil {
		t.Fatal(err)
	}
	store, err := identitypg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Check(ctx); err == nil {
		t.Fatal("version 3 accepted without required migration")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("upgrade to version 4: %v", err)
	}
	if err := store.Check(ctx); err != nil {
		t.Fatal(err)
	}
	var intact bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.accounts WHERE login='old') AND EXISTS(SELECT 1 FROM identity.sessions WHERE id='old-session') AND EXISTS(SELECT 1 FROM identity.used_refresh_tokens WHERE session_id='old-session') AND to_regclass('identity.identity_sessions_expiry') IS NOT NULL`).Scan(&intact); err != nil || !intact {
		t.Fatalf("upgrade changed existing session data or missed index: %v", err)
	}
}
