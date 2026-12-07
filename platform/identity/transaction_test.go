package identity

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	identityjwt "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/jwt"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestAccountInTransactionRechecksAndLocksIdentity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := MigrateIdentity(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const accountID = "00000000-0000-4000-8000-000000000010"
	const sessionID = "test-session"
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash,super_admin,must_change_password) VALUES($1,'test','hash',true,true)`, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.sessions(id,account_id,account_version,refresh_hash,expires_at) VALUES($1,$2,1,decode('010203','hex'),statement_timestamp()+interval '1 hour')`, sessionID, accountID); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{'x'}, 32)
	runtime, err := New(pool, Options{JWTKey: key, Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := identityjwt.New(key, "test", "test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.Issue(domain.Principal{AccountID: accountID, SessionID: sessionID, AccountVersion: 1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	principal, err := runtime.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	otherRuntime, err := New(pool, Options{JWTKey: key, Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherRuntime.Account(ctx, principal); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("principal from another runtime accepted: %v", err)
	}
	otherPrincipal, err := otherRuntime.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherRuntime.Account(ctx, otherPrincipal); err != nil {
		t.Fatalf("independently authenticated principal rejected: %v", err)
	}
	if _, err := runtime.AccountInTransaction(ctx, nil, principal); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("nil tx: %v", err)
	}
	expired := principal
	expired.expiresAt = time.Now().Add(-time.Second)
	if _, err := runtime.Account(ctx, expired); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expired principal accepted: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := otherRuntime.AccountInTransaction(ctx, tx, principal); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("principal from another runtime accepted in transaction: %v", err)
	}
	if _, _, err := otherRuntime.AccountPairInTransaction(ctx, tx, principal, accountID); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("principal from another runtime accepted in account pair: %v", err)
	}
	account, err := runtime.AccountInTransaction(ctx, tx, principal)
	if err != nil || !account.SuperAdmin || !account.MustChangePassword {
		t.Fatalf("identity state: %v", err)
	}
	if _, err := runtime.AccountInTransaction(ctx, tx, expired); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expired principal in tx: %v", err)
	}
	// A concurrent account change or session revocation cannot commit while
	// the authorized write holds its identity locks.
	for _, query := range []string{`UPDATE identity.accounts SET enabled=false WHERE id=$1`, `UPDATE identity.sessions SET revoked_at=now() WHERE account_id=$1`} {
		other, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := other.Exec(ctx, `SET LOCAL lock_timeout='150ms'`); err != nil {
			t.Fatal(err)
		}
		_, err = other.Exec(ctx, query, accountID)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			_ = other.Rollback(ctx)
			t.Fatalf("identity update was not blocked: %v", err)
		}
		if err := other.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// The token can expire while waiting for a lock. Revalidation must check
	// expiry after the database returns, not just before waiting.
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	if _, err := blocker.Exec(ctx, `SELECT id FROM identity.accounts WHERE id=$1 FOR UPDATE`, accountID); err != nil {
		t.Fatal(err)
	}
	short := principal
	short.expiresAt = time.Now().Add(500 * time.Millisecond)
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(started)
		result <- pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := runtime.AccountInTransaction(ctx, tx, short); return err })
	}()
	<-started
	select {
	case err := <-result:
		t.Fatalf("identity check did not wait for lock: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expired while waiting accepted: %v", err)
	}

	// Session expiry uses the database clock after waiting for its row lock.
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '500 milliseconds' WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	blockSession, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blockSession.Rollback(context.Background())
	if _, err := blockSession.Exec(ctx, `SELECT id FROM identity.sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		t.Fatal(err)
	}
	startedSession := make(chan struct{})
	sessionResult := make(chan error, 1)
	go func() {
		close(startedSession)
		sessionResult <- pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := runtime.AccountInTransaction(ctx, tx, principal); return err })
	}()
	<-startedSession
	select {
	case err := <-sessionResult:
		t.Fatalf("session check did not wait for lock: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	if err := blockSession.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-sessionResult; !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("session expired while waiting accepted: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := runtime.AccountInTransaction(ctx, tx, principal); return err })
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("revoked session accepted: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET revoked_at=NULL WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.accounts SET enabled=false WHERE id=$1`, accountID); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := runtime.AccountInTransaction(ctx, tx, principal); return err })
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("disabled account accepted: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.accounts SET enabled=true,version=version+1 WHERE id=$1`, accountID); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := runtime.AccountInTransaction(ctx, tx, principal); return err })
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("old account version accepted: %v", err)
	}
}

func TestPrincipalExpiryBoundary(t *testing.T) {
	now := time.Now()
	p := Principal{accountID: "a", sessionID: "s", accountVersion: 1, expiresAt: now}
	if p.validAt(now) {
		t.Fatal("principal valid at expiration")
	}
	p.expiresAt = now.Add(time.Second)
	if !p.validAt(now) {
		t.Fatal("unexpired principal rejected")
	}
}
