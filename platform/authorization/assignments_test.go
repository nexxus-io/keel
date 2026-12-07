package authorization_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/platform/audit"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
	"github.com/nexxus-io/keel/platform/organization"
)

func TestRoleAssignmentsWithRealAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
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
	const targetID = "00000000-0000-4000-8000-000000000081"
	const strongerTarget = "00000000-0000-4000-8000-000000000082"
	const otherSuper = "00000000-0000-4000-8000-000000000083"
	const disabledTarget = "00000000-0000-4000-8000-000000000084"
	const missingTarget = "00000000-0000-4000-8000-000000000085"
	const peerID = "00000000-0000-4000-8000-000000000086"
	const corruptID = "00000000-0000-4000-8000-000000000087"
	const orgID = "00000000-0000-4000-8000-000000000001"
	hash, err := bcrypt.GenerateFromPassword([]byte("example-operator-01"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		id, login      string
		enabled, super bool
	}{{operatorID, "operator", true, false}, {targetID, "target", true, false}, {strongerTarget, "stronger", true, false}, {otherSuper, "super", true, true}, {disabledTarget, "disabled", false, false}, {peerID, "peer", true, false}, {corruptID, "corrupt", true, false}} {
		if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash,enabled,super_admin) VALUES($1,$2,$3,$4,$5)`, v.id, v.login, string(hash), v.enabled, v.super); err != nil {
			t.Fatal(err)
		}
	}
	runtime, err := identity.New(pool, identity.Options{JWTKey: bytes.Repeat([]byte{'x'}, 32), Issuer: "test", Audience: "test", AccessLifetime: time.Minute, RefreshLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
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
			t.Fatalf("%s %s status %d expected %d", method, path, w.Code, status)
		}
		return w.Body.Bytes()
	}
	login := func(name, password string) (string, identity.Principal) {
		t.Helper()
		data, err := json.Marshal(map[string]string{"login": name, "password": password})
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			Access string `json:"access_token"`
		}
		if err := json.Unmarshal(request(http.MethodPost, "/api/v1/auth/login", string(data), "", 200), &response); err != nil || response.Access == "" {
			t.Fatal("login failed")
		}
		p, err := runtime.Authenticate(ctx, response.Access)
		if err != nil {
			t.Fatal(err)
		}
		return response.Access, p
	}
	initialToken, _ := login("admin", "example-password-01")
	request(http.MethodPut, "/api/v1/auth/password", `{"current_password":"example-password-01","new_password":"example-password-02"}`, initialToken, 204)
	_, admin := login("admin", "example-password-02")
	all := authorization.Scope{Kind: "all"}
	manager, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "assigner", Permissions: []string{"user.assign", "resource.read"}, Scope: all})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "reader", Permissions: []string{"resource.read"}, Scope: authorization.Scope{Kind: "custom", Organizations: []string{orgID}}})
	if err != nil {
		t.Fatal(err)
	}
	stronger, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "writer", Permissions: []string{"resource.update"}, Scope: all})
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := svc.Create(ctx, admin, authorization.RoleInput{Name: "disabled role", Permissions: []string{"resource.read"}, Scope: all})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetEnabled(ctx, admin, disabled.ID, disabled.Version, false); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.ReplaceAssignments(ctx, admin, operatorID, 0, []string{manager.ID}); err != nil || got.Version != 1 || !got.Changed {
		t.Fatalf("assign operator role: %+v %v", got, err)
	}
	_, operator := login("operator", "example-operator-01")
	if got, err := svc.GetAssignments(ctx, operator, targetID); err != nil || got.Version != 0 || len(got.RoleIDs) != 0 {
		t.Fatalf("empty assignments: %+v %v", got, err)
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, admin.AccountID(), 0, []string{reader.ID}); !errors.Is(err, authorization.ErrInvalidAssignments) {
		t.Fatalf("self assignment: %v", err)
	}
	for _, id := range []string{otherSuper, disabledTarget, missingTarget} {
		if _, err := svc.ReplaceAssignments(ctx, admin, id, 0, []string{reader.ID}); !errors.Is(err, authorization.ErrForbidden) {
			t.Fatalf("protected or unavailable target %s: %v", id, err)
		}
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, targetID, 0, []string{reader.ID, reader.ID}); !errors.Is(err, authorization.ErrInvalidAssignments) {
		t.Fatalf("duplicate role IDs: %v", err)
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, targetID, 0, []string{disabled.ID}); !errors.Is(err, authorization.ErrDisabledRoleAssignment) {
		t.Fatalf("disabled role assigned: %v", err)
	}
	// Simulate a post-migration manual insert that bypassed the version protocol.
	if _, err := pool.Exec(ctx, `INSERT INTO "authorization".role_assignments(role_id,account_id) VALUES($1,$2)`, reader.ID, corruptID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetAssignments(ctx, admin, corruptID); !errors.Is(err, authorization.ErrAssignmentState) {
		t.Fatalf("unversioned assignment accepted: %v", err)
	}
	_, corrupt := login("corrupt", "example-operator-01")
	if _, err := svc.List(ctx, corrupt, authorization.RoleQuery{Limit: 10}); !errors.Is(err, authorization.ErrAssignmentState) {
		t.Fatalf("unversioned role granted access: %v", err)
	}
	assigned, err := svc.ReplaceAssignments(ctx, operator, targetID, 0, []string{reader.ID})
	if err != nil || assigned.Version != 1 || !assigned.Changed {
		t.Fatalf("assign reader: %+v %v", assigned, err)
	}
	if got, err := svc.GetAssignments(ctx, operator, targetID); err != nil || got.Version != 1 || len(got.RoleIDs) != 1 || got.RoleIDs[0] != reader.ID {
		t.Fatalf("read assignments: %+v %v", got, err)
	}
	if got, err := svc.ReplaceAssignments(ctx, operator, targetID, 1, []string{reader.ID}); err != nil || got.Version != 1 || got.Changed {
		t.Fatalf("assignment no-op: %+v %v", got, err)
	}
	if _, err := svc.ReplaceAssignments(ctx, operator, targetID, 1, []string{stronger.ID}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("escalated assignment: %v", err)
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, strongerTarget, 0, []string{stronger.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetAssignments(ctx, operator, strongerTarget); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("stronger target roles leaked: %v", err)
	}
	if _, err := svc.ReplaceAssignments(ctx, operator, strongerTarget, 1, []string{stronger.ID, reader.ID}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("stronger target modified: %v", err)
	}
	// Two updates using the same version serialize; only one can succeed.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.ReplaceAssignments(ctx, admin, targetID, 1, nil)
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
		} else if errors.Is(err, authorization.ErrVersionConflict) {
			conflicts++
		} else {
			t.Fatalf("concurrent update: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent updates successes=%d conflicts=%d", successes, conflicts)
	}
	got, err := svc.GetAssignments(ctx, admin, targetID)
	if err != nil || got.Version != 2 || len(got.RoleIDs) != 0 {
		t.Fatalf("after removal: %+v %v", got, err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit.events WHERE target_kind='user_role' AND target_id=$1`, targetID+":"+reader.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("assignment audit count=%d: %v", count, err)
	}
	// Opposing operations lock both accounts in the same order. The loser sees
	// its assignment revoked and cannot apply a stale authorization decision.
	if _, err := svc.ReplaceAssignments(ctx, admin, peerID, 0, []string{manager.ID}); err != nil {
		t.Fatal(err)
	}
	_, peer := login("peer", "example-operator-01")
	oppositeStart := make(chan struct{})
	oppositeResults := make(chan error, 2)
	var oppositeWG sync.WaitGroup
	for _, op := range []struct {
		actor  identity.Principal
		target string
	}{{operator, peerID}, {peer, operatorID}} {
		oppositeWG.Add(1)
		go func() {
			defer oppositeWG.Done()
			<-oppositeStart
			_, err := svc.ReplaceAssignments(ctx, op.actor, op.target, 1, nil)
			oppositeResults <- err
		}()
	}
	close(oppositeStart)
	oppositeWG.Wait()
	close(oppositeResults)
	oppositeSuccess, oppositeDenied := 0, 0
	for err := range oppositeResults {
		if err == nil {
			oppositeSuccess++
		} else if errors.Is(err, authorization.ErrForbidden) {
			oppositeDenied++
		} else {
			t.Fatalf("opposite assignment: %v", err)
		}
	}
	if oppositeSuccess != 1 || oppositeDenied != 1 {
		t.Fatalf("opposing assignments successes=%d denied=%d", oppositeSuccess, oppositeDenied)
	}
	if _, err := pool.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE id=$1`, operator.SessionID()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReplaceAssignments(ctx, operator, targetID, 2, []string{reader.ID}); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("revoked session accepted: %v", err)
	}
	if _, err := svc.ReplaceAssignments(ctx, operator, missingTarget, 0, []string{reader.ID}); !errors.Is(err, identity.ErrInvalidSession) {
		t.Fatalf("revoked session probed missing target: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE audit.events`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReplaceAssignments(ctx, admin, targetID, 2, []string{reader.ID, stronger.ID}); err == nil {
		t.Fatal("audit failure accepted")
	}
	if _, err := svc.GetAssignments(ctx, admin, targetID); err == nil {
		t.Fatal("assignment read succeeded without audit")
	}
	var version int64
	var roleCount int
	if err := pool.QueryRow(ctx, `SELECT version, (SELECT count(*) FROM "authorization".role_assignments WHERE account_id=$1) FROM "authorization".assignment_versions WHERE account_id=$1`, targetID).Scan(&version, &roleCount); err != nil || version != 2 || roleCount != 0 {
		t.Fatalf("assignment persisted without audit: version=%d count=%d err=%v", version, roleCount, err)
	}
}
