package authorization_test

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

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization"
	authpg "github.com/nexxus-io/keel/platform/authorization/internal/infrastructure/postgres"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization"
)

func TestRolesWithRealGuard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := pgtest.Open(t)
	if err := identity.MigrateIdentity(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := identity.BootstrapAdmin(ctx, pool, strings.NewReader("example-password-01")); err != nil {
		t.Fatal(err)
	}
	if err := organization.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := authorization.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := audit.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const operatorID = "00000000-0000-4000-8000-000000000080"
	const orgID = "00000000-0000-4000-8000-000000000001"
	hash, err := bcrypt.GenerateFromPassword([]byte("example-operator-01"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,'operator',$2)`, operatorID, string(hash)); err != nil {
		t.Fatal(err)
	}
	runtime, err := identity.New(pool, identity.Options{JWTKey: bytes.Repeat([]byte{'x'}, 32), Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authorization.NewRoles(nil, runtime, nil); err == nil {
		t.Fatal("missing pool accepted")
	}
	otherPool, err := pgxpool.NewWithConfig(ctx, pool.Config().Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer otherPool.Close()
	if _, err := authorization.NewRoles(otherPool, runtime, nil); err == nil {
		t.Fatal("different pool accepted")
	}
	svc, err := authorization.NewRoles(pool, runtime, []authorization.PermissionDefinition{{Code: "resource.read"}, {Code: "resource.update", Requires: []string{"resource.read"}}})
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
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Keel-Request", "1")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.Handler().ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: status=%d expected=%d", method, path, w.Code, status)
		}
		return w.Body.Bytes()
	}
	login := func(name, password string) (string, identity.Principal) {
		t.Helper()
		b, err := json.Marshal(map[string]string{"login": name, "password": password})
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Access string `json:"access_token"`
		}
		if err := json.Unmarshal(request(http.MethodPost, "/api/v1/auth/login", string(b), "", 200), &out); err != nil || out.Access == "" {
			t.Fatal("login failed")
		}
		p, err := runtime.Authenticate(ctx, out.Access)
		if err != nil {
			t.Fatal(err)
		}
		return out.Access, p
	}
	all := authorization.Scope{Kind: "all"}
	operatorInput := authorization.RoleInput{Name: "operator-admin", Permissions: []string{"role.create", "role.update", "role.status", "role.delete", "resource.read"}, Scope: all}
	if _, err := svc.Create(ctx, identity.Principal{}, operatorInput); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("empty principal accepted: %v", err)
	}
	initialToken, initial := login("admin", "example-password-01")
	if _, err := svc.Create(ctx, initial, operatorInput); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("initial password not enforced: %v", err)
	}
	request(http.MethodPut, "/api/v1/auth/password", `{"current_password":"example-password-01","new_password":"example-password-02"}`, initialToken, 204)
	if _, err := svc.Create(ctx, initial, operatorInput); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("old session accepted: %v", err)
	}
	_, admin := login("admin", "example-password-02")
	// A broken optional assignment must not lock the bootstrap super-admin out
	// of role recovery. It remains invalid for ordinary role evaluation.
	const badRole = "00000000-0000-4000-8000-000000000081"
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".roles(id,name,scope_kind) VALUES($1,'broken fixture','custom')`, badRole); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_permissions(role_id,permission) VALUES($1,'resource.read')`, badRole); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, badRole, admin.AccountID()); err != nil {
		t.Fatal(err)
	}
	operatorRole, err := svc.Create(ctx, admin, operatorInput)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "stronger", Permissions: []string{"resource.update"}, Scope: all})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, operatorRole.ID, operatorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".assignment_versions(account_id,version) VALUES($1,1)`, operatorID); err != nil {
		t.Fatal(err)
	}
	_, operator := login("operator", "example-operator-01")
	custom := authorization.Scope{Kind: "custom", Organizations: []string{orgID}}
	created, err := svc.Create(ctx, operator, authorization.RoleInput{Name: "reader", Permissions: []string{"resource.read"}, Scope: custom})
	if err != nil {
		t.Fatalf("permitted role: %v", err)
	}
	if created.Name != "reader" || created.Scope.Kind != "custom" {
		t.Fatal("incorrect role")
	}
	// Remove the deliberately malformed test fixture before listing; restoring
	// malformed persisted aggregates correctly fails closed.
	if _, err := pool.Exec(ctx, `DELETE FROM "authorization".role_assignments WHERE role_id=$1`, badRole); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM "authorization".roles WHERE id=$1`, badRole); err != nil {
		t.Fatal(err)
	}
	firstPage, err := svc.List(ctx, admin, authorization.RoleQuery{Limit: 2})
	if err != nil || len(firstPage.Roles) != 2 || firstPage.NextAfter == "" {
		t.Fatalf("first page: %+v %v", firstPage, err)
	}
	if !firstPage.CanCreate || !firstPage.CanUpdate || !firstPage.CanStatus || !firstPage.CanDelete {
		t.Fatalf("admin hints incorrect: %+v", firstPage)
	}
	foundUpdate := false
	for _, definition := range firstPage.Permissions {
		if definition.Code == "resource.update" {
			foundUpdate = len(definition.Requires) == 1 && definition.Requires[0] == "resource.read"
		}
	}
	if !foundUpdate {
		t.Fatal("module permission definition missing")
	}
	secondPage, err := svc.List(ctx, admin, authorization.RoleQuery{Limit: 2, After: firstPage.NextAfter})
	if err != nil || len(secondPage.Roles) != 1 || secondPage.NextAfter != "" {
		t.Fatalf("second page: %+v %v", secondPage, err)
	}
	if firstPage.Roles[0].ID == firstPage.Roles[1].ID || firstPage.Roles[1].ID == secondPage.Roles[0].ID {
		t.Fatal("duplicate role in pages")
	}
	searchPage, err := svc.List(ctx, admin, authorization.RoleQuery{Search: "READER", Limit: 10})
	if err != nil || len(searchPage.Roles) != 1 || searchPage.Roles[0].ID != created.ID {
		t.Fatalf("case-insensitive search: %+v %v", searchPage, err)
	}
	visible, err := svc.List(ctx, operator, authorization.RoleQuery{Limit: 10})
	if err != nil || len(visible.Roles) != 2 {
		t.Fatalf("scoped role visibility: %+v %v", visible, err)
	}
	if !visible.CanCreate || !visible.CanUpdate || !visible.CanStatus || !visible.CanDelete {
		t.Fatalf("operator global permissions missing from hints: %+v", visible)
	}
	for _, role := range visible.Roles {
		if role.ID == protected.ID {
			t.Fatal("role beyond actor authority leaked")
		}
	}
	// A real read-only principal can inspect the catalogue, but receives no
	// write hints and cannot turn that catalogue into a delegated grant.
	readonlyRole, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "role-read-only", Permissions: []string{"role.read"}, Scope: all})
	if err != nil {
		t.Fatal(err)
	}
	const readonlyID = "00000000-0000-4000-8000-000000000082"
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,'role-reader',$2)`, readonlyID, string(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, readonlyID, 0, []string{readonlyRole.ID}); err != nil {
		t.Fatal(err)
	}
	_, readonly := login("role-reader", "example-operator-01")
	readonlyPage, err := svc.List(ctx, readonly, authorization.RoleQuery{Limit: 20})
	if err != nil || readonlyPage.CanCreate || readonlyPage.CanUpdate || readonlyPage.CanStatus || readonlyPage.CanDelete || len(readonlyPage.Permissions) == 0 {
		t.Fatalf("read-only metadata: %+v %v", readonlyPage, err)
	}
	if _, err := svc.Create(ctx, readonly, authorization.RoleInput{Name: "forbidden-grant", Permissions: []string{"resource.read"}, Scope: all}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("catalogue permitted an unauthorized grant: %v", err)
	}
	if _, err := svc.List(ctx, admin, authorization.RoleQuery{Limit: 10, After: "not-a-uuid"}); !errors.Is(err, authorization.ErrInvalidRoleQuery) {
		t.Fatalf("invalid cursor: %v", err)
	}
	if _, err := svc.Create(ctx, operator, authorization.RoleInput{Name: "escalation", Permissions: []string{"resource.update"}, Scope: all}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("grant escalation accepted: %v", err)
	}
	if _, err := svc.Revise(ctx, operator, protected.ID, protected.Version, authorization.RoleInput{Name: "weaken", Permissions: []string{"resource.read"}, Scope: all}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("stronger role changed: %v", err)
	}
	if _, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "unknown", Permissions: []string{"unregistered.action"}, Scope: all}); !errors.Is(err, authorization.ErrUnknownPermission) {
		t.Fatalf("unknown action accepted: %v", err)
	}
	missingOrg := authorization.Scope{Kind: "custom", Organizations: []string{"00000000-0000-4000-8000-000000000099"}}
	if _, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "missing-org", Permissions: []string{"resource.read"}, Scope: missingOrg}); !errors.Is(err, authorization.ErrInvalidOrganizations) {
		t.Fatalf("unknown organization accepted: %v", err)
	}
	disabled, err := svc.SetEnabled(ctx, admin, operatorRole.ID, operatorRole.Version, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, operator, authorization.RoleInput{Name: "after-disabled", Permissions: []string{"resource.read"}, Scope: custom}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("disabled role still authorizes: %v", err)
	}
	if _, err := svc.List(ctx, operator, authorization.RoleQuery{Limit: 10}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("disabled role can list: %v", err)
	}
	if _, err := svc.SetEnabled(ctx, admin, operatorRole.ID, disabled.Version, true); err != nil {
		t.Fatal(err)
	}
	limited, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "scoped-role-manager", Permissions: []string{"role.create", "resource.read"}, Scope: custom})
	if err != nil {
		t.Fatal(err)
	}
	// Test fixture only: assignment use cases and their audits remain to be built.
	if _, err := pool.Exec(ctx, `DELETE FROM "authorization".role_assignments WHERE role_id=$1 AND account_id=$2`, operatorRole.ID, operatorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, limited.ID, operatorID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, operator, authorization.RoleInput{Name: "scoped-manager-denied", Permissions: []string{"resource.read"}, Scope: custom}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("scoped role managed global configuration: %v", err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE action='role.create' AND target_id=$1`, created.ID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("role audit missing: %v", err)
	}
	// Production guard must recheck session expiry after waiting for the role lock.
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '2 seconds' WHERE id=$1`, admin.SessionID()); err != nil {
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
	result := make(chan error, 1)
	go func() {
		close(started)
		_, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "expired-while-waiting", Permissions: []string{"resource.read"}, Scope: all})
		result <- err
	}()
	<-started
	select {
	case err := <-result:
		t.Fatalf("role write did not wait: %v", err)
	case <-time.After(2300 * time.Millisecond):
	}
	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("expired session accepted after lock wait: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET expires_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, admin.SessionID()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE audit.events`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "must-rollback", Permissions: []string{"resource.read"}, Scope: all}); err == nil {
		t.Fatal("missing audit table accepted")
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM "authorization".roles WHERE name='must-rollback'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("role persisted without audit: %v", err)
	}
}
