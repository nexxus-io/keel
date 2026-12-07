package postgres_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"testing"
	"time"

	identitypg "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

//go:embed 001_identity.sql
var legacyMigration string

// The checksum was recorded before the module split. This reproduces the
// metadata written by that development version, with a preserved account.
func TestExistingIdentityMigrationIsCompatible(t *testing.T) {
	const legacyChecksum = "b15c12fbc65b91d08f65d7d8a35584b1d468c387eaa6dd64980a1f4920d82801"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(legacyMigration))); got != legacyChecksum {
		t.Fatalf("initial migration changed: %s", got)
	}
	ctx := context.Background()
	pool := pgtest.Open(t)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA identity; CREATE TABLE identity.schema_migrations(version integer PRIMARY KEY, checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, legacyMigration); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.schema_migrations VALUES (1,$1)`, legacyChecksum); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES ('00000000-0000-0000-0000-000000000001','existing','hash')`); err != nil {
		t.Fatal(err)
	}
	previous := sha256.Sum256([]byte("legacy refresh"))
	if _, err := pool.Exec(ctx, `INSERT INTO identity.sessions(id,account_id,account_version,refresh_hash,expires_at) VALUES ('legacy-session','00000000-0000-0000-0000-000000000001',1,$1,now()+interval '1 hour')`, previous[:]); err != nil {
		t.Fatal(err)
	}
	store, err := identitypg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("upgrade existing identity schema: %v", err)
	}
	if err := store.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if account, err := store.FindAccount(ctx, "existing"); err != nil || account.Login != "existing" {
		t.Fatalf("existing account was not preserved: %v", err)
	}
	var displayName, email, phone string
	var profileVersion int64
	if err := pool.QueryRow(ctx, `SELECT display_name,email,phone,profile_version FROM identity.accounts WHERE login='existing'`).Scan(&displayName, &email, &phone, &profileVersion); err != nil || displayName != "" || email != "" || phone != "" || profileVersion != 1 {
		t.Fatalf("legacy profile defaults: %q %q %q %d %v", displayName, email, phone, profileVersion, err)
	}
	next := sha256.Sum256([]byte("new refresh"))
	if _, err := store.RotateSession(ctx, previous, next, time.Now()); err != nil {
		t.Fatalf("existing session failed to rotate: %v", err)
	}
	if _, err := store.RotateSession(ctx, previous, next, time.Now()); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("historical token accepted: %v", err)
	}
	active, err := store.SessionActive(ctx, domain.Principal{AccountID: "00000000-0000-0000-0000-000000000001", SessionID: "legacy-session", AccountVersion: 1}, time.Now())
	if err != nil || active {
		t.Fatalf("legacy session replay not revoked: %v %v", active, err)
	}

}
