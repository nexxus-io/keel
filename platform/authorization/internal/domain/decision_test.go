package domain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

const subjectID = "00000000-0000-4000-8000-000000000099"
const otherID = "00000000-0000-4000-8000-000000000098"
const orgC = "00000000-0000-4000-8000-000000000003"

type testTree struct {
	parent   map[string]string
	inactive map[string]bool
	err      error
}

func (t testTree) Active(_ context.Context, id string) (bool, error) {
	if t.err != nil {
		return false, t.err
	}
	_, ok := t.parent[id]
	return ok && !t.inactive[id], nil
}
func (t testTree) Descendant(_ context.Context, ancestor, id string) (bool, error) {
	if t.err != nil {
		return false, t.err
	}
	seen := map[string]bool{}
	for id != "" && !seen[id] && !t.inactive[id] {
		seen[id] = true
		id = t.parent[id]
		if id == ancestor {
			return true, nil
		}
	}
	return false, nil
}

func scopeFor(t *testing.T, kind domain.ScopeKind, ids []string, descendants bool) domain.Scope {
	t.Helper()
	s, err := domain.NewScope(kind, ids, descendants)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func roleFor(t *testing.T, id string, perms []domain.PermissionCode, s domain.Scope, enabled bool) domain.Role {
	t.Helper()
	r, err := domain.RestoreRole(id, "role", perms, s, enabled, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestActionAndScopeStayTogether(t *testing.T) {
	tree := testTree{parent: map[string]string{orgA: "", orgB: orgA, orgC: ""}}
	roles := []domain.Role{
		roleFor(t, roleID, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgA}, true), true),
		roleFor(t, orgB, []domain.PermissionCode{"resource.update"}, scopeFor(t, domain.ScopeAll, nil, false), true),
		roleFor(t, orgC, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeAll, nil, false), false),
	}
	e, err := domain.NewEvaluator(subjectID, orgA, roles, tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action domain.PermissionCode
		target domain.Target
		want   bool
	}{
		{"resource.read", domain.Target{OrganizationID: orgB}, true},
		{"resource.read", domain.Target{OrganizationID: orgC}, false},
		{"resource.update", domain.Target{OrganizationID: orgC}, true},
		{"resource.delete", domain.Target{OrganizationID: orgB}, false},
	} {
		got, err := e.Allows(context.Background(), tc.action, tc.target)
		if err != nil || got != tc.want {
			t.Errorf("%s %+v got %v: %v", tc.action, tc.target, got, err)
		}
	}
	if _, err := e.Allows(context.Background(), "resource.read", domain.Target{}); !errors.Is(err, domain.ErrInvalidTarget) {
		t.Fatalf("empty target: %v", err)
	}
	if _, err := e.Allows(context.Background(), "bad", domain.Target{OrganizationID: orgA}); !errors.Is(err, domain.ErrInvalidPermission) {
		t.Fatalf("invalid action: %v", err)
	}
	self := roleFor(t, roleID, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeSelf, nil, false), true)
	e, err = domain.NewEvaluator(subjectID, "", []domain.Role{self}, tree)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Allows(context.Background(), "resource.read", domain.Target{OwnerID: subjectID, OrganizationID: orgC}); err != nil || !ok {
		t.Fatalf("own resource: %v", err)
	}
	if ok, err := e.Allows(context.Background(), "resource.read", domain.Target{OwnerID: otherID, OrganizationID: orgA}); err != nil || ok {
		t.Fatalf("other owner: %v", err)
	}
	tree.inactive = map[string]bool{orgC: true}
	e, err = domain.NewEvaluator(subjectID, "", []domain.Role{self}, tree)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Allows(context.Background(), "resource.read", domain.Target{OwnerID: subjectID, OrganizationID: orgC}); err != nil || ok {
		t.Fatalf("inactive target: %v", err)
	}
}

func TestGrantScopeCannotEscalate(t *testing.T) {
	tree := testTree{parent: map[string]string{orgA: "", orgB: orgA, orgC: ""}}
	readSubtree := roleFor(t, roleID, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgA}, true), true)
	writeAll := roleFor(t, orgB, []domain.PermissionCode{"resource.update"}, scopeFor(t, domain.ScopeAll, nil, false), true)
	e, err := domain.NewEvaluator(subjectID, orgA, []domain.Role{readSubtree, writeAll}, tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		actions []domain.PermissionCode
		scope   domain.Scope
		want    bool
	}{
		{[]domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgB}, true), true},
		{[]domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgC}, false), false},
		{[]domain.PermissionCode{"resource.read", "resource.update"}, scopeFor(t, domain.ScopeCustom, []string{orgC}, false), false},
		{[]domain.PermissionCode{"resource.update"}, scopeFor(t, domain.ScopeAll, nil, false), true},
		{[]domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeSelf, nil, false), false},
		{[]domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeOrganization, nil, false), false},
		{[]domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeSubtree, nil, false), false},
	} {
		ok, err := e.CanGrant(ctx, tc.actions, tc.scope)
		if err != nil || ok != tc.want {
			t.Errorf("actions=%v scope=%s got %v: %v", tc.actions, tc.scope.Kind(), ok, err)
		}
	}
	exact := roleFor(t, roleID, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgB}, false), true)
	e, err = domain.NewEvaluator(subjectID, "", []domain.Role{exact}, tree)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.CanGrant(ctx, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgB}, true)); err != nil || ok {
		t.Fatalf("exact scope granted subtree: %v", err)
	}
	if _, err := e.CanGrant(ctx, []domain.PermissionCode{"resource.read", "resource.read"}, scopeFor(t, domain.ScopeAll, nil, false)); !errors.Is(err, domain.ErrDuplicatePermission) {
		t.Fatalf("duplicate actions: %v", err)
	}
	failure := errors.New("tree unavailable")
	e, err = domain.NewEvaluator(subjectID, "", []domain.Role{exact}, testTree{err: failure})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.CanGrant(ctx, []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgB}, false)); ok || !errors.Is(err, failure) {
		t.Fatalf("hierarchy error allowed: %v", err)
	}
}

func TestPrimaryOrganizationScopes(t *testing.T) {
	tree := testTree{parent: map[string]string{orgA: "", orgB: orgA, orgC: ""}}
	ctx := context.Background()
	for _, tc := range []struct {
		kind            domain.ScopeKind
		primary, target string
		want            bool
	}{
		{domain.ScopeOrganization, orgA, orgA, true},
		{domain.ScopeOrganization, orgA, orgB, false},
		{domain.ScopeSubtree, orgA, orgB, true},
		{domain.ScopeSubtree, orgA, orgC, false},
		{domain.ScopeSubtree, "", orgB, false},
	} {
		r := roleFor(t, roleID, []domain.PermissionCode{"resource.read"}, scopeFor(t, tc.kind, nil, false), true)
		e, err := domain.NewEvaluator(subjectID, tc.primary, []domain.Role{r}, tree)
		if err != nil {
			t.Fatal(err)
		}
		got, err := e.Allows(ctx, "resource.read", domain.Target{OrganizationID: tc.target})
		if err != nil || got != tc.want {
			t.Errorf("%s primary=%q target=%q got=%v err=%v", tc.kind, tc.primary, tc.target, got, err)
		}
	}
}

func TestCandidateScopePreservesActionAndRoleBoundaries(t *testing.T) {
	tree := testTree{parent: map[string]string{orgA: "", orgB: orgA, orgC: orgA}}
	roles := []domain.Role{
		roleFor(t, "00000000-0000-4000-8000-000000000011", []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeSelf, nil, false), true),
		roleFor(t, "00000000-0000-4000-8000-000000000012", []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeCustom, []string{orgB}, true), true),
		roleFor(t, "00000000-0000-4000-8000-000000000013", []domain.PermissionCode{"resource.restore"}, scopeFor(t, domain.ScopeAll, nil, false), true),
		roleFor(t, "00000000-0000-4000-8000-000000000014", []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeAll, nil, false), false),
		roleFor(t, "00000000-0000-4000-8000-000000000015", []domain.PermissionCode{"resource.read"}, scopeFor(t, domain.ScopeOrganization, nil, false), true),
	}
	e, err := domain.NewEvaluator(subjectID, orgA, roles, tree)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.CandidateScope("resource.read")
	if err != nil || p.All || !p.Self || len(p.ExactOrganizations) != 1 || p.ExactOrganizations[0] != orgA || len(p.Subtrees) != 1 || p.Subtrees[0] != orgB {
		t.Fatalf("read projection %+v: %v", p, err)
	}
	p, err = e.CandidateScope("resource.restore")
	if err != nil || !p.All || p.Self || len(p.Subtrees) != 0 {
		t.Fatalf("restore projection %+v: %v", p, err)
	}
	p, err = e.CandidateScope("resource.update")
	if err != nil || p.All || p.Self || len(p.ExactOrganizations) != 0 || len(p.Subtrees) != 0 {
		t.Fatalf("ungranted action %+v: %v", p, err)
	}
}

type strictScopeTree struct{ testTree }

func (t strictScopeTree) Active(_ context.Context, id string) (bool, error) {
	seen := map[string]bool{}
	for id != "" {
		if seen[id] || t.inactive[id] {
			return false, nil
		}
		seen[id] = true
		parent, ok := t.parent[id]
		if !ok {
			return false, nil
		}
		id = parent
	}
	return len(seen) > 0, nil
}

func TestCandidateScopeMatchesPerResourceDecisions(t *testing.T) {
	tree := strictScopeTree{testTree{parent: map[string]string{orgA: "", orgB: orgA, orgC: orgB}}}
	scopes := []domain.Scope{
		scopeFor(t, domain.ScopeSelf, nil, false),
		scopeFor(t, domain.ScopeAll, nil, false),
		scopeFor(t, domain.ScopeOrganization, nil, false),
		scopeFor(t, domain.ScopeSubtree, nil, false),
		scopeFor(t, domain.ScopeCustom, []string{orgB}, false),
		scopeFor(t, domain.ScopeCustom, []string{orgB}, true),
	}
	for _, primary := range []string{"", orgA, orgB} {
		for _, scope := range scopes {
			for _, inactive := range []map[string]bool{nil, {orgB: true}} {
				tree.inactive = inactive
				roles := []domain.Role{
					roleFor(t, "00000000-0000-4000-8000-000000000021", []domain.PermissionCode{"resource.read"}, scope, true),
					roleFor(t, "00000000-0000-4000-8000-000000000022", []domain.PermissionCode{"resource.update"}, scopeFor(t, domain.ScopeAll, nil, false), true),
				}
				e, err := domain.NewEvaluator(subjectID, primary, roles, tree)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := e.CandidateScope("resource.read")
				if err != nil {
					t.Fatal(err)
				}
				for _, org := range []string{orgA, orgB, orgC} {
					for _, owner := range []string{subjectID, otherID} {
						active, _ := tree.Active(context.Background(), org)
						projected := active && (plan.All || plan.Self && owner == subjectID)
						for _, exact := range plan.ExactOrganizations {
							rootActive, _ := tree.Active(context.Background(), exact)
							projected = projected || (active && rootActive && org == exact)
						}
						for _, root := range plan.Subtrees {
							rootActive, _ := tree.Active(context.Background(), root)
							descendant, _ := tree.Descendant(context.Background(), root, org)
							projected = projected || (active && rootActive && (org == root || descendant))
						}
						actual, err := e.Allows(context.Background(), "resource.read", domain.Target{OwnerID: owner, OrganizationID: org})
						if err != nil || projected != actual {
							t.Fatalf("scope=%s primary=%s org=%s owner=%s plan=%+v projected=%v actual=%v err=%v", scope.Kind(), primary, org, owner, plan, projected, actual, err)
						}
					}
				}
			}
		}
	}
}
