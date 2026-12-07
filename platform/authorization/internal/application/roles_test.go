package application_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

const testRoleID = "00000000-0000-4000-8000-000000000010"
const testOrgID = "00000000-0000-4000-8000-000000000020"

var errAudit = errors.New("audit unavailable")
var errNotFound = errors.New("role not found")
var testActor = application.Actor{AccountID: "actor", SessionID: "session", AccountVersion: 1}

type fixedID struct{}

func (fixedID) NewID() (string, error) { return testRoleID, nil }

type fakeUnit struct{ state fakeTx }
type fakeTx struct {
	roles              map[string]domain.Role
	audits             []application.AuditEvent
	allowed            map[domain.PermissionCode]bool
	organizationsExist bool
	grantAllowed       bool
	manageAllowed      bool
	manageableIDs      map[string]bool
	assignments        int
	auditFailure       bool
}

func (u *fakeUnit) Within(_ context.Context, f func(application.Transaction) error) error {
	copy := u.state
	copy.roles = maps.Clone(u.state.roles)
	copy.audits = slices.Clone(u.state.audits)
	if err := f(&copy); err != nil {
		return err
	}
	u.state = copy
	return nil
}
func (x *fakeTx) Authorize(_ context.Context, _ application.Actor, action domain.PermissionCode) (bool, error) {
	return x.allowed[action], nil
}
func (x *fakeTx) CanGrant(context.Context, application.Actor, []domain.PermissionCode, domain.Scope) (bool, error) {
	return x.grantAllowed, nil
}
func (x *fakeTx) CanManageRole(_ context.Context, _ application.Actor, role domain.Role) (bool, error) {
	if x.manageableIDs != nil {
		return x.manageableIDs[role.ID()], nil
	}
	return x.manageAllowed, nil
}
func (x *fakeTx) OrganizationsExist(context.Context, []string) (bool, error) {
	return x.organizationsExist, nil
}
func (x *fakeTx) InsertRole(_ context.Context, role domain.Role) error {
	x.roles[role.ID()] = role
	return nil
}
func (x *fakeTx) FindRoleForUpdate(_ context.Context, id string) (domain.Role, error) {
	role, ok := x.roles[id]
	if !ok {
		return domain.Role{}, errNotFound
	}
	return role, nil
}
func (x *fakeTx) ListRolesPage(_ context.Context, search, after string, limit int) ([]domain.Role, error) {
	roles := []domain.Role{}
	for _, role := range x.roles {
		if role.ID() > after && strings.Contains(strings.ToLower(role.Name()), strings.ToLower(search)) {
			roles = append(roles, role)
		}
	}
	slices.SortFunc(roles, func(a, b domain.Role) int { return strings.Compare(a.ID(), b.ID()) })
	if len(roles) > limit {
		roles = roles[:limit]
	}
	return roles, nil
}
func (x *fakeTx) UpdateRole(_ context.Context, role domain.Role, expected int64) error {
	if x.roles[role.ID()].Version() != expected {
		return domain.ErrVersionConflict
	}
	x.roles[role.ID()] = role
	return nil
}
func (x *fakeTx) CountAssignments(context.Context, string) (int, error) { return x.assignments, nil }
func (x *fakeTx) DeleteRole(_ context.Context, id string, expected int64) error {
	if x.roles[id].Version() != expected {
		return domain.ErrVersionConflict
	}
	delete(x.roles, id)
	return nil
}
func (x *fakeTx) RecordAudit(_ context.Context, event application.AuditEvent) error {
	if x.auditFailure {
		return errAudit
	}
	x.audits = append(x.audits, event)
	return nil
}

func newService(t *testing.T) (*application.Roles, *fakeUnit, domain.Scope) {
	t.Helper()
	catalogue, err := domain.NewCatalogue([]domain.PermissionDefinition{{Code: "resource.read"}, {Code: "resource.update", Requires: []domain.PermissionCode{"resource.read"}}})
	if err != nil {
		t.Fatal(err)
	}
	u := &fakeUnit{state: fakeTx{roles: map[string]domain.Role{}, allowed: map[domain.PermissionCode]bool{}, organizationsExist: true, grantAllowed: true, manageAllowed: true}}
	service, err := application.NewRoles(u, fixedID{}, catalogue)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewScope(domain.ScopeAll, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return service, u, scope
}

func TestAuthorizationBeforeValidationAndAuditRollback(t *testing.T) {
	svc, unit, scope := newService(t)
	ctx := context.Background()
	if _, err := svc.Create(ctx, application.Actor{AccountID: "actor"}, application.RoleInput{Name: "role", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, application.ErrForbidden) {
		t.Fatal("unbound actor accepted")
	}
	if _, err := svc.Create(ctx, testActor, application.RoleInput{Name: "role", Permissions: []domain.PermissionCode{"unknown.read"}, Scope: scope}); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("got %v", err)
	}
	unit.state.allowed["role.create"] = true
	unit.state.grantAllowed = false
	if _, err := svc.Create(ctx, testActor, application.RoleInput{Name: "role", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, application.ErrForbidden) {
		t.Fatal("privilege escalation accepted")
	}
	if len(unit.state.roles) != 0 {
		t.Fatal("unauthorized grant persisted")
	}
	unit.state.grantAllowed = true
	unit.state.auditFailure = true
	if _, err := svc.Create(ctx, testActor, application.RoleInput{Name: "role", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, errAudit) {
		t.Fatalf("got %v", err)
	}
	if len(unit.state.roles) != 0 || len(unit.state.audits) != 0 {
		t.Fatal("role or audit committed after audit failure")
	}
}

func TestRoleListSkipsHiddenRolesAcrossBatches(t *testing.T) {
	svc, unit, scope := newService(t)
	unit.state.allowed["role.read"] = true
	unit.state.manageableIDs = map[string]bool{}
	for i := 1; i <= 205; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
		role, err := domain.NewRole(id, fmt.Sprintf("role-%03d", i), []domain.PermissionCode{"resource.read"}, scope)
		if err != nil {
			t.Fatal(err)
		}
		unit.state.roles[id] = role
		if i > 150 {
			unit.state.manageableIDs[id] = true
		}
	}
	page, err := svc.List(context.Background(), testActor, application.RoleQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Roles) != 10 || page.NextAfter == "" || page.Roles[0].Name() != "role-151" || page.Roles[9].Name() != "role-160" {
		t.Fatalf("first visible page: %+v", page)
	}
	second, err := svc.List(context.Background(), testActor, application.RoleQuery{Limit: 10, After: page.NextAfter})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Roles) != 10 || second.Roles[0].Name() != "role-161" {
		t.Fatalf("second visible page: %+v", second)
	}
	unit.state.allowed["role.read"] = false
	if _, err := svc.List(context.Background(), testActor, application.RoleQuery{Limit: 10}); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("unauthorized list: %v", err)
	}
	if _, err := svc.List(context.Background(), testActor, application.RoleQuery{Limit: 10, Search: "bad\x00value"}); !errors.Is(err, application.ErrInvalidRoleQuery) {
		t.Fatalf("NUL search accepted: %v", err)
	}
}

func TestRoleListMetadataRequiresReadAndReflectsActor(t *testing.T) {
	svc, unit, _ := newService(t)
	ctx := context.Background()
	unit.state.allowed["role.create"] = true
	if _, err := svc.List(ctx, testActor, application.RoleQuery{Limit: 20}); !errors.Is(err, application.ErrForbidden) {
		t.Fatalf("catalogue leaked without read permission: %v", err)
	}
	unit.state.allowed["role.read"] = true
	unit.state.allowed["role.status"] = true
	page, err := svc.List(ctx, testActor, application.RoleQuery{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !page.CanCreate || page.CanUpdate || !page.CanStatus || page.CanDelete {
		t.Fatalf("unexpected hints: %+v", page)
	}
	if len(page.Permissions) != 2 || page.Permissions[1].Code != "resource.update" || !slices.Equal(page.Permissions[1].Requires, []domain.PermissionCode{"resource.read"}) {
		t.Fatalf("unexpected definitions: %+v", page.Permissions)
	}
	page.Permissions[1].Requires[0] = "tampered.read"
	again, err := svc.List(ctx, testActor, application.RoleQuery{Limit: 20})
	if err != nil || again.Permissions[1].Requires[0] != "resource.read" {
		t.Fatalf("caller mutated catalogue: %+v %v", again.Permissions, err)
	}
	unit.state.auditFailure = true
	if _, err := svc.List(ctx, testActor, application.RoleQuery{Limit: 20}); !errors.Is(err, errAudit) {
		t.Fatalf("metadata returned despite audit failure: %v", err)
	}
}

func TestRoleListStopsAtScanLimit(t *testing.T) {
	svc, unit, scope := newService(t)
	unit.state.allowed["role.read"] = true
	unit.state.manageableIDs = map[string]bool{}
	for i := 1; i <= 5000; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
		role, err := domain.NewRole(id, "hidden", []domain.PermissionCode{"resource.read"}, scope)
		if err != nil {
			t.Fatal(err)
		}
		unit.state.roles[id] = role
	}
	if _, err := svc.List(context.Background(), testActor, application.RoleQuery{Limit: 10}); !errors.Is(err, application.ErrRoleQueryTooBroad) {
		t.Fatalf("scan cap not enforced: %v", err)
	}
}

func TestRoleUseCasesAndPermissionBoundaries(t *testing.T) {
	svc, unit, scope := newService(t)
	ctx := context.Background()
	unit.state.allowed["role.create"] = true
	role, err := svc.Create(ctx, testActor, application.RoleInput{Name: "role", Permissions: []domain.PermissionCode{"resource.update"}, Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(role.Permissions(), []domain.PermissionCode{"resource.read", "resource.update"}) || len(unit.state.audits) != 1 {
		t.Fatal("missing permission dependency or creation audit")
	}
	if _, err := svc.SetEnabled(ctx, testActor, role.ID(), role.Version(), false); !errors.Is(err, application.ErrForbidden) {
		t.Fatal("role status permission not enforced")
	}
	unit.state.allowed["role.update"] = true
	unit.state.manageAllowed = false
	if _, err := svc.Revise(ctx, testActor, role.ID(), role.Version(), application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, application.ErrForbidden) {
		t.Fatal("out-of-scope role changed")
	}
	unit.state.manageAllowed = true
	custom, err := domain.NewScope(domain.ScopeCustom, []string{testOrgID}, true)
	if err != nil {
		t.Fatal(err)
	}
	unit.state.organizationsExist = false
	if _, err := svc.Revise(ctx, testActor, role.ID(), role.Version(), application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: custom}); !errors.Is(err, application.ErrInvalidOrganizations) {
		t.Fatal("invalid organization accepted")
	}
	if unit.state.roles[role.ID()].Name() != "role" {
		t.Fatal("invalid revision persisted")
	}
	unit.state.organizationsExist = true
	updated, err := svc.Revise(ctx, testActor, role.ID(), role.Version(), application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: custom})
	if err != nil || updated.Version() != 2 {
		t.Fatalf("revision failed: %v", err)
	}
	if _, err := svc.Revise(ctx, testActor, role.ID(), 1, application.RoleInput{Name: "stale", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal("stale revision accepted")
	}
	unit.state.allowed["role.status"] = true
	disabled, err := svc.SetEnabled(ctx, testActor, role.ID(), 2, false)
	if err != nil || disabled.Enabled() || disabled.Version() != 3 {
		t.Fatalf("disable failed: %v", err)
	}
	unit.state.allowed["role.delete"] = true
	unit.state.assignments = 1
	if err := svc.Delete(ctx, testActor, role.ID(), 3); !errors.Is(err, domain.ErrRoleAssigned) {
		t.Fatal("assigned role deleted")
	}
	unit.state.assignments = 0
	if err := svc.Delete(ctx, testActor, role.ID(), 3); err != nil {
		t.Fatal(err)
	}
	if len(unit.state.roles) != 0 || len(unit.state.audits) != 4 {
		t.Fatal("role deletion or audits incorrect")
	}
}

func TestBuiltInRoleCannotBeChanged(t *testing.T) {
	svc, unit, scope := newService(t)
	role, err := domain.RestoreRole(testRoleID, "admin", []domain.PermissionCode{"resource.read"}, scope, true, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	unit.state.roles[role.ID()] = role
	unit.state.allowed["role.update"] = true
	unit.state.allowed["role.status"] = true
	unit.state.allowed["role.delete"] = true
	if _, err := svc.Revise(context.Background(), testActor, role.ID(), 1, application.RoleInput{Name: "changed", Permissions: []domain.PermissionCode{"resource.read"}, Scope: scope}); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatal("built-in role modified")
	}
	if _, err := svc.SetEnabled(context.Background(), testActor, role.ID(), 1, false); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatal("built-in role disabled")
	}
	if err := svc.Delete(context.Background(), testActor, role.ID(), 1); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatal("built-in role deleted")
	}
}

func TestRoleListRequiresSuccessfulAudit(t *testing.T) {
	service, unit, _ := newService(t)
	unit.state.allowed["role.read"] = true
	unit.state.auditFailure = true
	page, err := service.List(context.Background(), testActor, application.RoleQuery{Limit: 10, Search: "sensitive search"})
	if !errors.Is(err, errAudit) || len(page.Roles) != 0 || len(unit.state.audits) != 0 {
		t.Fatalf("audit failure returned a page or committed audit: %+v %v", page, err)
	}
	unit.state.auditFailure = false
	if _, err := service.List(context.Background(), testActor, application.RoleQuery{Limit: 10, Search: "sensitive search"}); err != nil {
		t.Fatal(err)
	}
	if len(unit.state.audits) != 1 || unit.state.audits[0].Action != "role.list" || unit.state.audits[0].RoleID != "all" || unit.state.audits[0].RoleName != "" {
		t.Fatalf("unexpected audit event: %+v", unit.state.audits)
	}
}

func TestReviseRetainsOnlyExistingInactivePermissionsWithoutScopeChange(t *testing.T) {
	svc, unit, scope := newService(t)
	ctx := context.Background()
	unit.state.allowed["role.update"] = true
	original, err := domain.NewRole(testRoleID, "old", []domain.PermissionCode{"resource.read", "disabled.read"}, scope)
	if err != nil {
		t.Fatal(err)
	}
	unit.state.roles[testRoleID] = original
	input := application.RoleInput{Name: "renamed", Permissions: []domain.PermissionCode{"resource.read", "disabled.read"}, Scope: scope}
	updated, err := svc.Revise(ctx, testActor, testRoleID, 1, input)
	if err != nil || !slices.Equal(updated.Permissions(), []domain.PermissionCode{"disabled.read", "resource.read"}) {
		t.Fatalf("retention failed: %+v %v", updated, err)
	}
	custom, err := domain.NewScope(domain.ScopeCustom, []string{testOrgID}, false)
	if err != nil {
		t.Fatal(err)
	}
	input.Scope = custom
	if _, err := svc.Revise(ctx, testActor, testRoleID, 2, input); !errors.Is(err, application.ErrInactivePermissionScope) {
		t.Fatalf("inactive scope changed: %v", err)
	}
	input.Scope = scope
	input.Permissions = append(input.Permissions, "disabled.write")
	if _, err := svc.Revise(ctx, testActor, testRoleID, 2, input); !errors.Is(err, domain.ErrUnknownPermission) {
		t.Fatalf("new inactive code accepted: %v", err)
	}
	input.Permissions = []domain.PermissionCode{"resource.update"}
	input.Scope = custom
	updated, err = svc.Revise(ctx, testActor, testRoleID, 2, input)
	if err != nil || !slices.Equal(updated.Permissions(), []domain.PermissionCode{"resource.read", "resource.update"}) {
		t.Fatalf("removal and scope change failed: %+v %v", updated, err)
	}
}

func TestDisabledRoleCannotBeEnabledWithInactiveOrStalePermissions(t *testing.T) {
	svc, unit, scope := newService(t)
	unit.state.allowed["role.status"] = true
	for _, tc := range []struct {
		name  string
		perms []domain.PermissionCode
		want  error
	}{
		{"inactive", []domain.PermissionCode{"resource.read", "disabled.read"}, domain.ErrInactiveRolePermissions},
		{"missing prerequisite", []domain.PermissionCode{"resource.update"}, domain.ErrRolePermissionState},
		{"valid", []domain.PermissionCode{"resource.read", "resource.update"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			role, err := domain.RestoreRole(testRoleID, tc.name, tc.perms, scope, false, false, 1)
			if err != nil {
				t.Fatal(err)
			}
			unit.state.roles[testRoleID] = role
			_, err = svc.SetEnabled(context.Background(), testActor, testRoleID, 1, true)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if tc.want != nil && unit.state.roles[testRoleID].Enabled() {
				t.Fatal("failed activation changed role")
			}
		})
	}
}
