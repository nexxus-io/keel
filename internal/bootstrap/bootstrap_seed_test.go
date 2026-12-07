package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/identity"
	"golang.org/x/crypto/bcrypt"
)

// This password is a fixture only, scoped to an isolated test database.
const initialTestPassword = "example-initial-password-01"

func runAdminSeed(ctx context.Context, pool *pgxpool.Pool) error {
	return identity.BootstrapAdmin(ctx, pool, strings.NewReader(initialTestPassword))
}

func TestAdminCLIBootstrapAndLogin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := runAdminSeed(ctx, pool); err == nil {
		t.Fatal("seed accepted missing migrations")
	}
	if err := identity.MigrateIdentity(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := runAdminSeed(ctx, pool); err != nil {
		t.Fatalf("seed failed: %v", err)
	}
	var hash string
	var super, change, enabled bool
	if err := pool.QueryRow(ctx, `SELECT password_hash,super_admin,must_change_password,enabled FROM identity.accounts WHERE login='admin'`).Scan(&hash, &super, &change, &enabled); err != nil {
		t.Fatal(err)
	}
	if !super || !change || !enabled || bcrypt.CompareHashAndPassword([]byte(hash), []byte(initialTestPassword)) != nil {
		t.Fatal("initial administrator state or password is incorrect")
	}
	if err := runAdminSeed(ctx, pool); err == nil {
		t.Fatal("seed overwrote existing identity")
	}
	var count int
	var after string
	if err := pool.QueryRow(ctx, `SELECT count(*),min(password_hash) FROM identity.accounts`).Scan(&count, &after); err != nil || count != 1 || after != hash {
		t.Fatalf("repeat seed modified users: %d %v", count, err)
	}
	ids, err := identity.New(pool, identity.Options{JWTKey: bytes.Repeat([]byte{'x'}, 32), Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	h, err := host.NewStrict(ids.Module())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer h.Stop(context.Background())
	request := func(method, path, body, token string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Keel-Request", "1")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		out := httptest.NewRecorder()
		h.Handler().ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, out.Code, want)
		}
		return out.Body.Bytes()
	}
	var tokens struct {
		Access string `json:"access_token"`
	}
	if err := json.Unmarshal(request("POST", "/api/v1/auth/login", `{"login":"admin","password":"example-initial-password-01"}`, "", 200), &tokens); err != nil || tokens.Access == "" {
		t.Fatal("specified initial login failed")
	}
	var me struct {
		MustChange bool `json:"must_change_password"`
	}
	if err := json.Unmarshal(request("GET", "/api/v1/auth/me", "", tokens.Access, 200), &me); err != nil || !me.MustChange {
		t.Fatal("initial password change was not required")
	}
	request("PUT", "/api/v1/auth/password", `{"current_password":"example-initial-password-01","new_password":"example-new-password-01"}`, tokens.Access, 204)
	request("POST", "/api/v1/auth/login", `{"login":"admin","password":"example-initial-password-01"}`, "", 401)
	request("POST", "/api/v1/auth/login", `{"login":"admin","password":"example-new-password-01"}`, "", 200)
}

func TestAdminCLIRejectsNonemptyIdentityAndRaces(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Run("existing user", func(t *testing.T) {
		pool := pgtest.Open(t)
		if err := identity.MigrateIdentity(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES('00000000-0000-4000-8000-000000000090','existing','retained')`); err != nil {
			t.Fatal(err)
		}
		if err := runAdminSeed(ctx, pool); err == nil {
			t.Fatal("existing identity accepted")
		}
		var count int
		var retained string
		if err := pool.QueryRow(ctx, `SELECT count(*),min(password_hash) FROM identity.accounts`).Scan(&count, &retained); err != nil || count != 1 || retained != "retained" {
			t.Fatalf("existing identity changed: %d %v", count, err)
		}
	})
	t.Run("concurrent ordinary insert", func(t *testing.T) {
		pool := pgtest.Open(t)
		if err := identity.MigrateIdentity(ctx, pool); err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err = tx.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES('00000000-0000-4000-8000-000000000091','existing','retained')`); err != nil {
			t.Fatal(err)
		}
		pending := make(chan error, 1)
		go func() { pending <- runAdminSeed(ctx, pool) }()
		select {
		case err := <-pending:
			t.Fatalf("seed bypassed concurrent account write: %v", err)
		case <-time.After(150 * time.Millisecond):
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-pending:
			if err == nil {
				t.Fatal("seed accepted newly committed account")
			}
		case <-ctx.Done():
			t.Fatal("seed did not finish")
		}
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity.accounts`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("concurrent insertion changed account count: %d %v", count, err)
		}
	})
	t.Run("concurrent bootstrap", func(t *testing.T) {
		pool := pgtest.Open(t)
		if err := identity.MigrateIdentity(ctx, pool); err != nil {
			t.Fatal(err)
		}
		results := make(chan error, 2)
		go func() { results <- runAdminSeed(ctx, pool) }()
		go func() { results <- identity.BootstrapAdmin(ctx, pool, strings.NewReader("example-password-01")) }()
		a, b := <-results, <-results
		if (a == nil) == (b == nil) {
			t.Fatalf("expected exactly one bootstrap success: %v %v", a, b)
		}
		var count int
		var hash string
		if err := pool.QueryRow(ctx, `SELECT count(*),min(password_hash) FROM identity.accounts`).Scan(&count, &hash); err != nil || count != 1 {
			t.Fatalf("unexpected accounts: %d %v", count, err)
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(initialTestPassword)) != nil && bcrypt.CompareHashAndPassword([]byte(hash), []byte("example-password-01")) != nil {
			t.Fatal("unexpected winning password")
		}
	})
}
