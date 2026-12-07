package host_test

import (
	"context"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

type boundTestModule struct {
	*testModule
	bindings []module.Module
}

func (m *boundTestModule) DependencyBindings() []module.Module { return m.bindings }

type emptyProvider struct{}

func (*emptyProvider) Name() string                       { return "empty" }
func (*emptyProvider) HTTPPrefix() string                 { return "" }
func (*emptyProvider) Requires() []string                 { return nil }
func (*emptyProvider) RegisterRoutes(module.Router) error { return nil }
func (*emptyProvider) Start(context.Context) error        { return nil }
func (*emptyProvider) Stop(context.Context) error         { return nil }

func TestDependencyBindingsEnforceActualInstances(t *testing.T) {
	var log []string
	provider := &testModule{name: "provider", background: true, log: &log}
	other := &testModule{name: "provider", background: true, log: &log}
	base := &testModule{name: "consumer", background: true, deps: []string{"provider"}, log: &log}
	for _, tc := range []struct {
		name     string
		bindings []module.Module
		want     string
	}{
		{"different instance", []module.Module{other}, "not the assembled instance"},
		{"missing binding", nil, "incomplete"},
		{"nil binding", []module.Module{(*testModule)(nil)}, "nil dependency"},
		{"duplicate binding", []module.Module{provider, provider}, "duplicate"},
		{"unexpected binding", []module.Module{base}, "unexpected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consumer := &boundTestModule{testModule: base, bindings: tc.bindings}
			for _, makeHost := range []func(...module.Module) (*host.Host, error){host.New, host.NewStrict} {
				if _, err := makeHost(provider, consumer); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %v, expected %q", err, tc.want)
				}
			}
		})
	}
	empty := &emptyProvider{}
	emptyConsumer := &boundTestModule{testModule: &testModule{name: "empty-consumer", background: true, deps: []string{"empty"}, log: &log}, bindings: []module.Module{empty}}
	if _, err := host.NewStrict(empty, emptyConsumer); err == nil || !strings.Contains(err.Error(), "zero-sized identity") {
		t.Fatalf("zero-sized provider accepted as unique instance: %v", err)
	}
	duplicateNames := &testModule{name: "legacy", background: true, deps: []string{"provider", "provider"}, log: &log}
	if _, err := host.New(provider, duplicateNames); err != nil {
		t.Fatalf("legacy name-only module changed behavior: %v", err)
	}
	if _, err := host.NewStrict(provider, duplicateNames); err == nil || !strings.Contains(err.Error(), "duplicate dependency") {
		t.Fatalf("strict mode accepted duplicate dependency: %v", err)
	}
	if _, err := host.New(provider, base); err != nil {
		t.Fatalf("legacy assembly should remain supported: %v", err)
	}
	if _, err := host.NewStrict(provider, base); err == nil || !strings.Contains(err.Error(), "lacks dependency instance bindings") {
		t.Fatalf("strict host accepted legacy module: %v", err)
	}
	consumer := &boundTestModule{testModule: base, bindings: []module.Module{provider}}
	h, err := host.NewStrict(provider, consumer)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
