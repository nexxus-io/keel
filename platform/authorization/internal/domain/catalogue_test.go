package domain_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

func TestPermissionDependencies(t *testing.T) {
	definitions := []domain.PermissionDefinition{
		{Code: "resource.read"},
		{Code: "resource.update", Requires: []domain.PermissionCode{"resource.read"}},
		{Code: "resource.delete", Requires: []domain.PermissionCode{"resource.update"}},
	}
	catalogue, err := domain.NewCatalogue(definitions)
	if err != nil {
		t.Fatal(err)
	}
	definitions[1].Requires[0] = "resource.delete"
	codes := catalogue.Codes()
	if !reflect.DeepEqual(codes, []domain.PermissionCode{"resource.delete", "resource.read", "resource.update"}) {
		t.Fatalf("unexpected registered codes: %v", codes)
	}
	codes[0] = "tampered"
	if catalogue.Codes()[0] != "resource.delete" {
		t.Fatal("registered codes exposed mutable state")
	}
	resolved, err := catalogue.Resolve([]domain.PermissionCode{"resource.delete"})
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.PermissionCode{"resource.delete", "resource.read", "resource.update"}
	if !reflect.DeepEqual(resolved, want) {
		t.Fatalf("got %v", resolved)
	}
	resolved[0] = "tampered"
	again, err := catalogue.Resolve([]domain.PermissionCode{"resource.delete"})
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Fatal("catalogue exposed mutable state")
	}
	if _, err := catalogue.Resolve([]domain.PermissionCode{"other.read"}); !errors.Is(err, domain.ErrUnknownPermission) {
		t.Fatal("unknown permission accepted")
	}
	if _, err := catalogue.Resolve([]domain.PermissionCode{"resource.read", "resource.read"}); !errors.Is(err, domain.ErrDuplicatePermission) {
		t.Fatal("duplicate permission accepted")
	}
}

func TestPermissionCatalogueRejectsInvalidGraphs(t *testing.T) {
	for _, tc := range []struct {
		name        string
		definitions []domain.PermissionDefinition
		want        error
	}{
		{"duplicate", []domain.PermissionDefinition{{Code: "x.read"}, {Code: "x.read"}}, domain.ErrDuplicatePermission},
		{"missing dependency", []domain.PermissionDefinition{{Code: "x.update", Requires: []domain.PermissionCode{"x.read"}}}, domain.ErrUnknownPermission},
		{"cycle", []domain.PermissionDefinition{{Code: "x.read", Requires: []domain.PermissionCode{"x.update"}}, {Code: "x.update", Requires: []domain.PermissionCode{"x.read"}}}, domain.ErrPermissionCycle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := domain.NewCatalogue(tc.definitions); !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestValidateDefinitionRequiresExactDirectDependencies(t *testing.T) {
	catalogue, err := domain.NewCatalogue([]domain.PermissionDefinition{
		{Code: "resource.read"}, {Code: "definition.read"},
		{Code: "resource.update", Requires: []domain.PermissionCode{"resource.read", "definition.read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		definition domain.PermissionDefinition
		want       error
	}{
		{"same in other order", domain.PermissionDefinition{Code: "resource.update", Requires: []domain.PermissionCode{"definition.read", "resource.read"}}, nil},
		{"no dependency", domain.PermissionDefinition{Code: "resource.update"}, domain.ErrPermissionDefinitionMismatch},
		{"missing dependency", domain.PermissionDefinition{Code: "resource.update", Requires: []domain.PermissionCode{"resource.read"}}, domain.ErrPermissionDefinitionMismatch},
		{"additional dependency", domain.PermissionDefinition{Code: "resource.update", Requires: []domain.PermissionCode{"resource.read", "definition.read", "x.read"}}, domain.ErrPermissionDefinitionMismatch},
		{"duplicates", domain.PermissionDefinition{Code: "resource.update", Requires: []domain.PermissionCode{"resource.read", "resource.read"}}, domain.ErrDuplicatePermission},
		{"unknown code", domain.PermissionDefinition{Code: "x.read"}, domain.ErrUnknownPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := catalogue.ValidateDefinition(tc.definition); !errors.Is(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStoredRolePrerequisitesAcrossModuleUpgrade(t *testing.T) {
	catalogue, err := domain.NewCatalogue([]domain.PermissionDefinition{
		{Code: "asset.read"}, {Code: "asset.update", Requires: []domain.PermissionCode{"asset.read"}},
		{Code: "asset.deploy", Requires: []domain.PermissionCode{"asset.update"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		granted []domain.PermissionCode
		want    error
	}{
		{"existing valid role", []domain.PermissionCode{"asset.read", "asset.update"}, nil},
		{"upgrade requires missing read", []domain.PermissionCode{"asset.update"}, domain.ErrRolePermissionState},
		{"transitive prerequisite missing", []domain.PermissionCode{"asset.update", "asset.deploy"}, domain.ErrRolePermissionState},
		{"all prerequisites", []domain.PermissionCode{"asset.read", "asset.update", "asset.deploy"}, nil},
		{"omitted module", []domain.PermissionCode{"unloaded.action", "asset.read"}, nil},
		{"omitted module does not satisfy known dependency", []domain.PermissionCode{"unloaded.action", "asset.update"}, domain.ErrRolePermissionState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := catalogue.ValidateGrantedPrerequisites(tc.granted); !errors.Is(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestInspectGrantedPrerequisitesIsCompleteAndDetached(t *testing.T) {
	c, err := domain.NewCatalogue([]domain.PermissionDefinition{
		{Code: "a.read"}, {Code: "a.update", Requires: []domain.PermissionCode{"a.read"}},
		{Code: "a.deploy", Requires: []domain.PermissionCode{"a.update"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	missing, unknown, err := c.InspectGrantedPrerequisites([]domain.PermissionCode{"x.unknown", "a.deploy", "y.unknown"})
	if err != nil || !reflect.DeepEqual(missing, []domain.PermissionCode{"a.read", "a.update"}) || !reflect.DeepEqual(unknown, []domain.PermissionCode{"x.unknown", "y.unknown"}) {
		t.Fatalf("missing=%v unknown=%v err=%v", missing, unknown, err)
	}
	missing[0] = "tampered"
	unknown[0] = "tampered"
	missing, unknown, err = c.InspectGrantedPrerequisites([]domain.PermissionCode{"x.unknown", "a.deploy"})
	if err != nil || missing[0] != "a.read" || unknown[0] != "x.unknown" {
		t.Fatalf("catalogue mutated: %v %v %v", missing, unknown, err)
	}
	if _, _, err = c.InspectGrantedPrerequisites([]domain.PermissionCode{"a.read", "a.read"}); !errors.Is(err, domain.ErrDuplicatePermission) {
		t.Fatal("duplicate permission accepted")
	}
	if _, _, err = c.InspectGrantedPrerequisites([]domain.PermissionCode{"bad permission"}); !errors.Is(err, domain.ErrInvalidPermission) {
		t.Fatal("invalid permission accepted")
	}
}
