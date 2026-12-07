package postgres_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nexxus-io/keel/platform/identity/internal/application"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	identityjwt "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/jwt"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitypg "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestIdentityLifecyclePostgres(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	store, err := identitypg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migration should be repeatable: %v", err)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:])
	nonce[0] ^= 0x80
	bootstrapID := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:])
	verifier := password.Bcrypt{}
	hash, err := verifier.Hash("test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.CreateInitialAccount(ctx, bootstrapID, "admin", hash)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), `DELETE FROM identity.sessions WHERE account_id=$1`, bootstrapID); err != nil {
				t.Error(err)
			}
			if _, err := pool.Exec(context.Background(), `DELETE FROM identity.accounts WHERE id=$1`, bootstrapID); err != nil {
				t.Error(err)
			}
		})
		admin, err := store.FindAccount(ctx, "admin")
		if err != nil || !admin.SuperAdmin || !admin.MustChangePassword {
			t.Fatalf("bootstrap account flags are incorrect: %v", err)
		}
		if again, err := store.CreateInitialAccount(ctx, id, "other-admin", hash); err != nil || again {
			t.Fatalf("repeat bootstrap = %v, %v", again, err)
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,$2,$3)`, id, id, hash)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM identity.sessions WHERE account_id=$1`, id); err != nil {
			t.Error(err)
		}
		if _, err := pool.Exec(context.Background(), `DELETE FROM identity.accounts WHERE id=$1`, id); err != nil {
			t.Error(err)
		}
	})
	signer, err := identityjwt.New(bytes.Repeat([]byte{'x'}, 32), "test", "test", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	service, err := application.New(store, verifier, signer, hash, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		adminLogin, err := service.Login(ctx, "admin", "test-password-01")
		if err != nil {
			t.Fatalf("initial admin cannot log in: %v", err)
		}
		admin, err := service.Authenticate(ctx, adminLogin.AccessToken)
		if err != nil {
			t.Fatal(err)
		}
		info, err := service.AccountInfo(ctx, admin)
		if err != nil || !info.SuperAdmin || !info.MustChangePassword {
			t.Fatal("initial admin flags are incorrect")
		}
		if err := service.ChangePassword(ctx, admin, "test-password-01", "test-password-02"); err != nil {
			t.Fatalf("admin password change: %v", err)
		}
		if _, err := service.Login(ctx, "admin", "test-password-02"); err != nil {
			t.Fatalf("admin login after password change: %v", err)
		}
	}
	if _, err := service.Login(ctx, id, "wrong"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	login, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, login.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ChangePassword(ctx, principal, "test-password-01", "test-password-01"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("unchanged password accepted: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	results := make(chan struct {
		result application.LoginResult
		err    error
	}, 2)
	for range 2 {
		go func() {
			defer wg.Done()
			result, err := service.Refresh(ctx, login.RefreshToken)
			results <- struct {
				result application.LoginResult
				err    error
			}{result, err}
		}()
	}
	wg.Wait()
	close(results)
	var rotated application.LoginResult
	success, rejected := 0, 0
	for r := range results {
		if r.err == nil {
			success++
			rotated = r.result
		} else if errors.Is(r.err, domain.ErrInvalidSession) {
			rejected++
		} else {
			t.Fatalf("refresh: %v", r.err)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatalf("concurrent refresh successes=%d rejected=%d", success, rejected)
	}
	if rotated.RefreshToken == login.RefreshToken {
		t.Fatal("refresh token not rotated")
	}
	// Concurrent reuse is indistinguishable from theft: the winner's session
	// is revoked too. Independent sessions for the same account remain active.
	if _, err := service.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("replayed session remained active: %v", err)
	}
	if _, err := service.Refresh(ctx, rotated.RefreshToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("replayed session refreshed: %v", err)
	}
	unrelated, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	victim, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Refresh(ctx, victim.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	third, err := service.Refresh(ctx, second.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Refresh(ctx, victim.RefreshToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("old historical token: %v", err)
	}
	if _, err = service.Authenticate(ctx, third.AccessToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("descendant token still active: %v", err)
	}
	if _, err = service.Authenticate(ctx, unrelated.AccessToken); err != nil {
		t.Fatalf("unrelated session was revoked: %v", err)
	}
	// The refresh deadline is checked after waiting for the session lock.
	waitingLogin, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	waitingPrincipal, err := service.Authenticate(ctx, waitingLogin.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.Background()) }()
	if _, err = hold.Exec(ctx, `SELECT id FROM identity.sessions WHERE id=$1 FOR UPDATE`, waitingPrincipal.SessionID); err != nil {
		t.Fatal(err)
	}
	waitCtx, stopWait := context.WithTimeout(ctx, 5*time.Second)
	defer stopWait()
	waitResult := make(chan error, 1)
	go func() { _, err := service.Refresh(waitCtx, waitingLogin.RefreshToken); waitResult <- err }()
	deadline := time.Now().Add(3 * time.Second)
	var waiting bool
	for time.Now().Before(deadline) {
		if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%account_version,expires_at,revoked_at,refresh_hash%')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("refresh did not wait for session lock")
	}
	if _, err = hold.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, waitingPrincipal.SessionID); err != nil {
		t.Fatal(err)
	}
	if err = hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-waitResult; !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("refresh accepted expired session after lock wait: %v", err)
	}
	// A principal authenticated before logout cannot change the password after
	// its session has been revoked, even though account version is unchanged.
	stale, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	stalePrincipal, err := service.Authenticate(ctx, stale.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, stalePrincipal); err != nil {
		t.Fatal(err)
	}
	if err = service.ChangePassword(ctx, stalePrincipal, "test-password-01", "test-password-02"); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("revoked session changed password: %v", err)
	}
	// A token that expires during the write must not authorize the password change.
	expiring, err := service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	expiredPrincipal, err := service.Authenticate(ctx, expiring.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	expiredPrincipal.AccessExpiresAt = time.Now().Add(-time.Second)
	if err = service.ChangePassword(ctx, expiredPrincipal, "test-password-01", "test-password-02"); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("expired access changed password: %v", err)
	}
	rotated, err = service.Login(ctx, id, "test-password-01")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = service.Authenticate(ctx, rotated.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	concurrentCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	changed := make(chan error, 1)
	concurrentRefresh := make(chan error, 1)
	go func() {
		changed <- service.ChangePassword(concurrentCtx, principal, "test-password-01", "test-password-02")
	}()
	go func() { _, err := service.Refresh(concurrentCtx, rotated.RefreshToken); concurrentRefresh <- err }()
	if err := <-changed; err != nil {
		t.Fatalf("concurrent password change: %v", err)
	}
	if err := <-concurrentRefresh; err != nil && !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("concurrent refresh: %v", err)
	}
	if _, err := service.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("old access remains valid: %v", err)
	}
	if _, err := service.Refresh(ctx, rotated.RefreshToken); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("old refresh remains valid: %v", err)
	}
	if _, err := service.Login(ctx, id, "test-password-02"); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
	for range 5 {
		if _, err := service.Login(ctx, id, "wrong"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("failed login: %v", err)
		}
	}
	if _, err := service.Login(ctx, id, "test-password-02"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("locked account login: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.accounts SET locked_until=statement_timestamp()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login(ctx, id, "test-password-02"); err != nil {
		t.Fatalf("login after lock expiry: %v", err)
	}
}
