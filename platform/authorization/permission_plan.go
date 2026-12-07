package authorization

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/nexxus-io/keel/foundation/module"
)

var ErrPermissionPlan = errors.New("invalid module permission plan")

var permissionOwnerName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,127}$`)

// PermissionContribution is trusted configuration selected by the
// composition root before providers and dependent modules are constructed.
type PermissionContribution struct {
	Owner       string
	Definitions []PermissionDefinition
}

// PermissionContributor declares the same owned actions on the constructed
// business module. Declarations are static and must not do I/O. This is an
// assembly consistency check, not permission registration at runtime.
type PermissionContributor interface {
	module.Module
	PermissionDefinitions() []PermissionDefinition
}

// PermissionPlan is an immutable snapshot. Only enabled modules should be
// included. It does not create or discover modules and is not a sandbox.
type PermissionPlan struct{ contributions []PermissionContribution }

// NewPermissionPlan rejects owner collisions and invalid combined permission
// graphs (including conflicts with builtins) before any server is started.
func NewPermissionPlan(contributions []PermissionContribution) (*PermissionPlan, error) {
	owners := map[string]bool{}
	plan := &PermissionPlan{contributions: make([]PermissionContribution, 0, len(contributions))}
	for _, c := range contributions {
		if !permissionOwnerName.MatchString(c.Owner) || owners[c.Owner] || len(c.Definitions) == 0 {
			return nil, fmt.Errorf("%w: invalid or duplicate owner", ErrPermissionPlan)
		}
		owners[c.Owner] = true
		plan.contributions = append(plan.contributions, PermissionContribution{Owner: c.Owner, Definitions: cloneDefinitions(c.Definitions)})
	}
	slices.SortFunc(plan.contributions, func(a, b PermissionContribution) int { return strings.Compare(a.Owner, b.Owner) })
	if _, err := newCatalogue(plan.Definitions()); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPermissionPlan, err)
	}
	return plan, nil
}

func cloneDefinitions(in []PermissionDefinition) []PermissionDefinition {
	out := make([]PermissionDefinition, len(in))
	for i, d := range in {
		out[i] = PermissionDefinition{Code: d.Code, Requires: slices.Clone(d.Requires)}
	}
	return out
}

// Definitions and Owners return detached data, in deterministic owner order.
func (p *PermissionPlan) Definitions() []PermissionDefinition {
	if p == nil {
		return nil
	}
	var out []PermissionDefinition
	for _, c := range p.contributions {
		out = append(out, cloneDefinitions(c.Definitions)...)
	}
	return out
}
func (p *PermissionPlan) Owners() []string {
	if p == nil {
		return nil
	}
	out := make([]string, 0, len(p.contributions))
	for _, c := range p.contributions {
		out = append(out, c.Owner)
	}
	return out
}

// ValidateModules verifies a one-to-one match between planned owners and
// constructed contributors, including exact direct prerequisites. It should
// be called before host startup. Modules and composition code are trusted;
// a module concealing a dependency or declaration cannot be detected here.
func (p *PermissionPlan) ValidateModules(modules []module.Module) error {
	if p == nil {
		return ErrPermissionPlan
	}
	planned := map[string][]PermissionDefinition{}
	for _, c := range p.contributions {
		planned[c.Owner] = c.Definitions
	}
	seen := map[string]bool{}
	for _, m := range modules {
		if m == nil {
			return fmt.Errorf("%w: nil module", ErrPermissionPlan)
		}
		v := reflect.ValueOf(m)
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
			if v.IsNil() {
				return fmt.Errorf("%w: nil module", ErrPermissionPlan)
			}
		}
		name := m.Name()
		if !permissionOwnerName.MatchString(name) || seen[name] {
			return fmt.Errorf("%w: invalid or duplicate module", ErrPermissionPlan)
		}
		seen[name] = true
		c, contributes := m.(PermissionContributor)
		expected, declared := planned[name]
		if contributes != declared {
			return fmt.Errorf("%w: owner %q not matched", ErrPermissionPlan, name)
		}
		if contributes && !sameDefinitions(expected, c.PermissionDefinitions()) {
			return fmt.Errorf("%w: owner %q definitions differ", ErrPermissionPlan, name)
		}
	}
	for owner := range planned {
		if !seen[owner] {
			return fmt.Errorf("%w: owner %q missing", ErrPermissionPlan, owner)
		}
	}
	return nil
}

// ValidateAssembly additionally proves that the exact authorization provider
// assembled in the host uses the same complete catalogue as this plan. Callers
// remain responsible for constructing modules honestly and using this provider.
func (p *PermissionPlan) ValidateAssembly(provider *Module, modules []module.Module) error {
	if p == nil || provider == nil || provider.roles == nil || provider.roles.catalogue == nil {
		return ErrPermissionPlan
	}
	expected, err := newCatalogue(p.Definitions())
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPermissionPlan, err)
	}
	if !provider.roles.catalogue.Equal(expected) {
		return fmt.Errorf("%w: authorization catalogue differs", ErrPermissionPlan)
	}
	found := false
	for _, m := range modules {
		if actual, ok := m.(*Module); ok && actual == provider {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("%w: authorization provider missing or different", ErrPermissionPlan)
	}
	return p.ValidateModules(modules)
}

func sameDefinitions(a, b []PermissionDefinition) bool {
	if len(a) != len(b) {
		return false
	}
	left, right := cloneDefinitions(a), cloneDefinitions(b)
	for i := range left {
		slices.Sort(left[i].Requires)
		slices.Sort(right[i].Requires)
	}
	slices.SortFunc(left, func(x, y PermissionDefinition) int { return strings.Compare(x.Code, y.Code) })
	slices.SortFunc(right, func(x, y PermissionDefinition) int { return strings.Compare(x.Code, y.Code) })
	for i := range left {
		if left[i].Code != right[i].Code || !slices.Equal(left[i].Requires, right[i].Requires) {
			return false
		}
	}
	return true
}
