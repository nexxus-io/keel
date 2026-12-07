package domain_test

import (
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

const roleID = "00000000-0000-4000-8000-000000000010"
const orgA = "00000000-0000-4000-8000-000000000001"
const orgB = "00000000-0000-4000-8000-000000000002"

func TestPermissionCodesAndScopes(t *testing.T) {
	for _, value := range []string{"resource.read", "definition.categories", "test-module.config_read"} {
		if _, err := domain.NewPermissionCode(value); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
	for _, value := range []string{"resource", "Resource.read", "resource.", "resource.read!", "资源.读取"} {
		if _, err := domain.NewPermissionCode(value); !errors.Is(err, domain.ErrInvalidPermission) {
			t.Errorf("%q accepted", value)
		}
	}
	if _, err := domain.NewScope(domain.ScopeCustom, nil, false); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatal("empty custom scope accepted")
	}
	if _, err := domain.NewScope(domain.ScopeCustom, []string{orgA, orgA}, false); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatal("duplicate organization accepted")
	}
	if _, err := domain.NewScope(domain.ScopeAll, []string{orgA}, false); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatal("organizations accepted for all scope")
	}
	ids := []string{orgB, orgA}
	scope, err := domain.NewScope(domain.ScopeCustom, ids, true)
	if err != nil {
		t.Fatal(err)
	}
	ids[0] = "tampered"
	got := scope.Organizations()
	if len(got) != 2 || got[0] != orgA || got[1] != orgB || !scope.IncludesDescendants() {
		t.Fatal("scope was not canonicalized")
	}
	got[0] = "tampered"
	if scope.Organizations()[0] != orgA {
		t.Fatal("scope exposes mutable internal organization IDs")
	}
}

func TestRoleVersionAndProtection(t *testing.T) {
	permission, err := domain.NewPermissionCode("resource.read")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewScope(domain.ScopeOrganization, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	role, err := domain.NewRole(roleID, " 网络管理员 ", []domain.PermissionCode{permission}, scope)
	if err != nil {
		t.Fatal(err)
	}
	if role.Name() != "网络管理员" || role.Version() != 1 || !role.Enabled() {
		t.Fatal("unexpected initial role")
	}
	perms := role.Permissions()
	perms[0] = "tampered"
	if role.Permissions()[0] != permission {
		t.Fatal("role exposes mutable permission collection")
	}
	if _, err := role.Revise(2, "其他", []domain.PermissionCode{permission}, scope); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal("stale update accepted")
	}
	updated, err := role.Revise(1, "网络运维", []domain.PermissionCode{permission}, scope)
	if err != nil || updated.Version() != 2 || role.Name() != "网络管理员" {
		t.Fatal("role revision did not preserve original aggregate")
	}
	if err := updated.CheckDelete(2, 1); !errors.Is(err, domain.ErrRoleAssigned) {
		t.Fatal("assigned role can be deleted")
	}
	if err := updated.CheckDelete(1, 0); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatal("stale role can be deleted")
	}
	builtIn, err := domain.RestoreRole(roleID, "管理员", []domain.PermissionCode{permission}, scope, true, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := builtIn.SetEnabled(1, false); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatal("built-in role can be disabled")
	}
	if err := builtIn.CheckDelete(1, 0); !errors.Is(err, domain.ErrProtectedRole) {
		t.Fatal("built-in role can be deleted")
	}
}
