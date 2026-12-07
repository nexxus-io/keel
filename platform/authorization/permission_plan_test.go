package authorization_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/authorization"
)

type planModule struct{ name string }

func (m *planModule) Name() string                     { return m.name }
func (*planModule) HTTPPrefix() string                 { return "" }
func (*planModule) Requires() []string                 { return nil }
func (*planModule) RegisterRoutes(module.Router) error { return nil }
func (*planModule) Start(context.Context) error        { return nil }
func (*planModule) Stop(context.Context) error         { return nil }

type planContributor struct {
	*planModule
	definitions []authorization.PermissionDefinition
}

func (m *planContributor) PermissionDefinitions() []authorization.PermissionDefinition {
	return m.definitions
}

func TestPermissionPlanIsDetachedAndValidatesActualModules(t *testing.T) {
	in := []authorization.PermissionContribution{
		{Owner: "zeta", Definitions: []authorization.PermissionDefinition{{Code: "zeta.write", Requires: []string{"alpha.read", "role.read"}}}},
		{Owner: "alpha", Definitions: []authorization.PermissionDefinition{{Code: "alpha.read"}}},
	}
	plan, err := authorization.NewPermissionPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	in[0].Definitions[0].Requires[0] = "changed.read"
	in[1].Owner = "other"
	if !reflect.DeepEqual(plan.Owners(), []string{"alpha", "zeta"}) {
		t.Fatalf("owners mutated: %v", plan.Owners())
	}
	defs := plan.Definitions()
	defs[1].Requires[0] = "changed.read"
	if plan.Definitions()[1].Requires[0] != "alpha.read" {
		t.Fatal("mutable definition escaped")
	}
	owners := plan.Owners()
	owners[0] = "changed"
	if plan.Owners()[0] != "alpha" {
		t.Fatal("mutable owners escaped")
	}
	alpha := &planContributor{&planModule{name: "alpha"}, []authorization.PermissionDefinition{{Code: "alpha.read"}}}
	zeta := &planContributor{&planModule{name: "zeta"}, []authorization.PermissionDefinition{{Code: "zeta.write", Requires: []string{"role.read", "alpha.read"}}}}
	plain := &planModule{name: "identity"}
	if err := plan.ValidateModules([]module.Module{zeta, plain, alpha}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		modules []module.Module
	}{
		{"planned owner missing", []module.Module{alpha}},
		{"undeclared owner", []module.Module{alpha, zeta, &planContributor{&planModule{name: "extra"}, []authorization.PermissionDefinition{{Code: "extra.read"}}}}},
		{"wrong prerequisites", []module.Module{alpha, &planContributor{&planModule{name: "zeta"}, []authorization.PermissionDefinition{{Code: "zeta.write", Requires: []string{"alpha.read"}}}}}},
		{"owner does not declare", []module.Module{alpha, &planModule{name: "zeta"}}},
		{"duplicate module", []module.Module{alpha, zeta, plain, plain}},
		{"nil module", []module.Module{alpha, zeta, nil}},
		{"typed nil", []module.Module{alpha, zeta, (*planModule)(nil)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := plan.ValidateModules(tc.modules); !errors.Is(err, authorization.ErrPermissionPlan) {
				t.Fatalf("mismatch accepted: %v", err)
			}
		})
	}
}

func TestPermissionPlanRejectsInvalidContributions(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []authorization.PermissionContribution
		want error
	}{
		{"empty owner", []authorization.PermissionContribution{{Owner: "", Definitions: []authorization.PermissionDefinition{{Code: "one.read"}}}}, authorization.ErrPermissionPlan},
		{"empty definitions", []authorization.PermissionContribution{{Owner: "one"}}, authorization.ErrPermissionPlan},
		{"duplicate owner", []authorization.PermissionContribution{{Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "one.read"}}}, {Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "two.read"}}}}, authorization.ErrPermissionPlan},
		{"duplicate action", []authorization.PermissionContribution{{Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "one.read"}}}, {Owner: "two", Definitions: []authorization.PermissionDefinition{{Code: "one.read"}}}}, authorization.ErrDuplicatePermission},
		{"builtin collision", []authorization.PermissionContribution{{Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "role.read"}}}}, authorization.ErrDuplicatePermission},
		{"unknown prerequisite", []authorization.PermissionContribution{{Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "one.write", Requires: []string{"missing.read"}}}}}, authorization.ErrUnknownPermission},
		{"cycle", []authorization.PermissionContribution{{Owner: "one", Definitions: []authorization.PermissionDefinition{{Code: "one.read", Requires: []string{"one.write"}}, {Code: "one.write", Requires: []string{"one.read"}}}}}, authorization.ErrPermissionPlan},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := authorization.NewPermissionPlan(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("invalid plan accepted: %v", err)
			}
		})
	}
	empty, err := authorization.NewPermissionPlan(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := empty.ValidateModules([]module.Module{&planModule{name: "identity"}}); err != nil {
		t.Fatal(err)
	}
}
