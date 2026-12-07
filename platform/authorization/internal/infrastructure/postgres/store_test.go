package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

const roleID = "00000000-0000-4000-8000-000000000010"
const secondRoleID = "00000000-0000-4000-8000-000000000011"
const orgID = "00000000-0000-4000-8000-000000000020"

type fixedID string

func (id fixedID) NewID() (string, error) { return string(id), nil }

var errAuditUnavailable = errors.New("test audit unavailable")

// testGuard revalidates real identity and writes real audit, but its role and
// organization authorization decisions are deliberately test doubles.
type testGuard struct {
	runtime                                    *identity.Runtime
	principal                                  identity.Principal
	allow, grant, manage, orgExists, failAudit bool
}

func (g *testGuard) Prepare(ctx context.Context, tx pgx.Tx) error {
	account, err := g.runtime.AccountInTransaction(ctx, tx, g.principal)
	if err != nil {
		return err
	}
	if !account.SuperAdmin || account.MustChangePassword {
		return application.ErrForbidden
	}
	return nil
}
func (g *testGuard) Revalidate(ctx context.Context, tx pgx.Tx) error { return g.Prepare(ctx, tx) }
func (g *testGuard) Authorize(_ context.Context, _ pgx.Tx, a application.Actor, _ domain.PermissionCode) (bool, error) {
	return g.allow && a.AccountID == g.principal.AccountID() && a.SessionID == g.principal.SessionID() && a.AccountVersion == g.principal.AccountVersion(), nil
}
func (g *testGuard) CanGrant(context.Context, pgx.Tx, application.Actor, []domain.PermissionCode, domain.Scope) (bool, error) {
	return g.grant, nil
}
func (g *testGuard) CanManageRole(context.Context, pgx.Tx, application.Actor, domain.Role) (bool, error) {
	return g.manage, nil
}
func (g *testGuard) OrganizationsExist(context.Context, pgx.Tx, []string) (bool, error) {
	return g.orgExists, nil
}
func (g *testGuard) RecordAudit(ctx context.Context, tx pgx.Tx, e application.AuditEvent) error {
	if g.failAudit {
		return errAuditUnavailable
	}
	event, err := audit.Success(e.ActorID, e.Action, "role", e.RoleID)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, event)
}

func TestRoleTransactionsWithIdentityAndAudit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := authpg.Migrate(ctx, pool); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	if err := authpg.Check(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := authpg.New(pool, nil); err == nil {
		t.Fatal("missing guard accepted")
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
	request := func(method, path, body, token string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Keel-Request", "1")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.Handler().ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s status %d", method, path, w.Code)
		}
		return w.Body.Bytes()
	}
	login := func(password string) (string, identity.Principal) {
		t.Helper()
		b, err := json.Marshal(map[string]string{"login": "admin", "password": password})
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Access string `json:"access_token"`
		}
		if err := json.Unmarshal(request(http.MethodPost, "/api/v1/auth/login", string(b), "", 200), &result); err != nil || result.Access == "" {
			t.Fatal("login failed")
		}
		p, err := runtime.Authenticate(ctx, result.Access)
		if err != nil {
			t.Fatal(err)
		}
		return result.Access, p
	}
	token, _ := login("example-password-01")
	request(http.MethodPut, "/api/v1/auth/password", `{"current_password":"example-password-01","new_password":"example-password-02"}`, token, 204)
	_, principal := login("example-password-02")
	actor := application.Actor{AccountID: principal.AccountID(), SessionID: principal.SessionID(), AccountVersion: principal.AccountVersion()}
	guard := &testGuard{runtime: runtime, principal: principal, allow: true, grant: true, manage: true, orgExists: true}
	uow, err := authpg.New(pool, guard)
	if err != nil {
		t.Fatal(err)
	}
	catalogue, err := domain.NewCatalogue([]domain.PermissionDefinition{{Code: "resource.read"}, {Code: "resource.update", Requires: []domain.PermissionCode{"resource.read"}}})
	if err != nil {
		t.Fatal(err)
	}
	service, err := application.NewRoles(uow, fixedID(roleID), catalogue)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewScope(domain.ScopeAll, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	input := application.RoleInput{Name: "network admin", Permissions: []domain.PermissionCode{"resource.update"}, Scope: scope}
	forged := actor
	forged.AccountID = "00000000-0000-4000-8000-000000000099"
	if _, err := service.Create(ctx, forged, input); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("forged actor: %v", err)
	}
	guard.grant = false
	if _, err := service.Create(ctx, actor, input); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("unauthorized grant: %v", err)
	}
	guard.grant = true
	guard.failAudit = true
	if _, err := service.Create(ctx, actor, input); !errors.Is(err, errAuditUnavailable) {
		t.Fatalf("audit failure: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "authorization".roles`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("role committed without audit: %v", err)
	}
	guard.failAudit = false
	created, err := service.Create(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(created.Permissions(), []domain.PermissionCode{"resource.read", "resource.update"}) {
		t.Fatal("permission dependencies missing")
	}
	var loaded domain.Role
	if err := uow.Within(ctx, func(tx application.Transaction) error {
		var err error
		loaded, err = tx.FindRoleForUpdate(ctx, roleID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if loaded.Name() != created.Name() || !slices.Equal(loaded.Permissions(), created.Permissions()) || loaded.Version() != 1 {
		t.Fatal("role round-trip mismatch")
	}
	second, err := application.NewRoles(uow, fixedID(secondRoleID), catalogue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Create(ctx, actor, input); !errors.Is(err, domain.ErrRoleNameTaken) {
		t.Fatalf("duplicate name: %v", err)
	}
	custom, err := domain.NewScope(domain.ScopeCustom, []string{orgID}, true)
	if err != nil {
		t.Fatal(err)
	}
	guard.orgExists = false
	if _, err := service.Revise(ctx, actor, roleID, 1, application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: custom}); !errors.Is(err, application.ErrInvalidOrganizations) {
		t.Fatalf("missing org: %v", err)
	}
	guard.orgExists = true
	updated, err := service.Revise(ctx, actor, roleID, 1, application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: custom})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version() != 2 || !slices.Equal(updated.Scope().Organizations(), []string{orgID}) {
		t.Fatal("custom scope lost")
	}
	if err := uow.Within(ctx, func(tx application.Transaction) error {
		var err error
		loaded, err = tx.FindRoleForUpdate(ctx, roleID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if loaded.Scope().Kind() != domain.ScopeCustom || !loaded.Scope().IncludesDescendants() || !slices.Equal(loaded.Scope().Organizations(), []string{orgID}) {
		t.Fatal("custom scope round-trip mismatch")
	}
	if _, err := service.SetEnabled(ctx, actor, roleID, 1, false); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("stale update: %v", err)
	}

	// The shared authorization lock serializes concurrent role revisions.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, name := range []string{"concurrent-a", "concurrent-b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := service.Revise(ctx, actor, roleID, 2, application.RoleInput{Name: name, Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope})
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrVersionConflict) {
			conflicts++
		} else {
			t.Fatalf("concurrent revision: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent revisions success=%d conflicts=%d", successes, conflicts)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, roleID, actor.AccountID); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, actor, roleID, 3); !errors.Is(err, domain.ErrRoleAssigned) {
		t.Fatalf("assigned role deletion: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM "authorization".role_assignments WHERE role_id=$1`, roleID); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, actor, roleID, 3); err != nil {
		t.Fatal(err)
	}
	// Built-in roles can be provisioned by a future trusted migration, but
	// ordinary role use cases must not modify or delete them.
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind,built_in) VALUES($1,'built-in','all',true)`, secondRoleID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,'resource.read')`, secondRoleID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetEnabled(ctx, actor, secondRoleID, 1, false); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatalf("built-in status changed: %v", err)
	}
	if err := service.Delete(ctx, actor, secondRoleID, 1); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatalf("built-in role deleted: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE target_id=$1`, roleID).Scan(&count); err != nil || count != 4 {
		t.Fatalf("audit count=%d: %v", count, err)
	}
	// The session may expire while waiting for the role lock. Guard must
	// revalidate after that wait before any new role or audit is written.
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '500 milliseconds' WHERE id=$1`, principal.SessionID()); err != nil {
		t.Fatal(err)
	}
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	if _, err := blocker.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, authpg.RoleLockID); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	waiting := make(chan error, 1)
	go func() { close(started); _, err := service.Create(ctx, actor, input); waiting <- err }()
	<-started
	select {
	case err := <-waiting:
		t.Fatalf("role operation did not wait: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-waiting; !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("expired session accepted after role lock wait: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "authorization".roles WHERE id=$1`, roleID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("role created after session expiry: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, principal.SessionID()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE id=$1`, principal.SessionID()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, actor, input); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("revoked session: %v", err)
	}
}
