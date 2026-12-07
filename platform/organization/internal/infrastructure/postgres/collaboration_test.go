package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
	orgpg "github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

// This test composes actual contexts with a test-only super-admin policy. It
// does not claim that production role authorization or an org API exists.
func TestIdentityOrganizationAuditTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := identity.MigrateIdentity(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := identity.BootstrapAdmin(ctx, pool, strings.NewReader("example-password-01")); err != nil {
		t.Fatal(err)
	}
	if err := audit.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	store, err := orgpg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	runtime, err := identity.New(pool, identity.Options{JWTKey: bytes.Repeat([]byte{'x'}, 32), Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	h, err := host.New(runtime.Module())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	handler := h.Handler()
	request := func(method, path, body, token string, expected int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Keel-Request", "1")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != expected {
			t.Fatalf("%s %s: status %d expected %d", method, path, w.Code, expected)
		}
		return w.Body.Bytes()
	}
	login := func(password string) (string, identity.Principal) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"login": "admin", "password": password})
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(request(http.MethodPost, "/api/v1/auth/login", string(body), "", 200), &response); err != nil || response.AccessToken == "" {
			t.Fatal("missing access token")
		}
		p, err := runtime.Authenticate(ctx, response.AccessToken)
		if err != nil {
			t.Fatal(err)
		}
		return response.AccessToken, p
	}
	errDenied := errors.New("test policy denies write")
	create := func(p identity.Principal, id, name string) error {
		unit, err := domain.New(id, root, name, domain.Department, "")
		if err != nil {
			return err
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			account, err := runtime.AccountInTransaction(ctx, tx, p)
			if err != nil {
				return err
			}
			if !account.SuperAdmin || account.MustChangePassword {
				return errDenied
			}
			return orgpg.WithTree(ctx, tx, func(tree *orgpg.TreeTx) error {
				if err := tree.Create(ctx, unit); err != nil {
					return err
				}
				event, err := audit.Success(account.ID, "organization.create", "organization", id)
				if err != nil {
					return err
				}
				return audit.Record(ctx, tx, event)
			})
		})
	}
	initialToken, initial := login("example-password-01")
	if err := create(initial, first, "A"); !errors.Is(err, errDenied) {
		t.Fatalf("initial password policy: %v", err)
	}
	request(http.MethodPut, "/api/v1/auth/password", `{"current_password":"example-password-01","new_password":"example-password-02"}`, initialToken, 204)
	if err := create(initial, first, "A"); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("old session accepted: %v", err)
	}
	_, principal := login("example-password-02")
	if err := create(principal, first, "A"); err != nil {
		t.Fatalf("create and audit: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE actor_id=$1 AND action='organization.create' AND target_id=$2`, principal.AccountID(), first).Scan(&count); err != nil || count != 1 {
		t.Fatalf("audit event: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE id=$1`, principal.SessionID()); err != nil {
		t.Fatal(err)
	}
	if err := create(principal, second, "B"); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("revoked session accepted: %v", err)
	}
	if _, err := store.Get(ctx, second); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked session wrote organization: %v", err)
	}
}
