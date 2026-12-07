package domain_test

import (
	"errors"
	"fmt"
	"github.com/nexxus-io/keel/platform/navigation/internal/domain"
	"testing"
)

func TestCatalogueValidationAndIsolation(t *testing.T) {
	valid := func(s string) error {
		if s != "user.read" && s != "role.read" {
			return errors.New("unknown permission")
		}
		return nil
	}
	contributions := []domain.Contribution{{Owner: "account-http", Entries: []domain.Entry{{ID: "system", Title: "系统", Children: []domain.Entry{{ID: "users", Title: "用户", Path: "/system/users", Permission: "user.read", Order: 10}, {ID: "roles", Title: "角色", Path: "/system/roles", Permission: "role.read", Order: 5}}}}}}
	catalog, err := domain.New(contributions, map[string]bool{"account-http": true}, valid)
	if err != nil {
		t.Fatal(err)
	}
	contributions[0].Entries[0].Children[0].Title = "mutated"
	entries := catalog.Entries()
	if entries[0].Children[0].ID != "roles" || entries[0].Children[1].Title != "用户" {
		t.Fatalf("order or copy: %+v", entries)
	}
	entries[0].Children[0].Title = "mutated"
	if catalog.Entries()[0].Children[0].Title != "角色" {
		t.Fatal("catalogue mutable")
	}
	for _, bad := range []domain.Contribution{
		{Owner: "disabled", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "/a", Permission: "user.read"}}},
		{Owner: "account-http", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "//evil", Permission: "user.read"}}},
		{Owner: "account-http", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "/a", Permission: "unknown"}}},
		{Owner: "account-http", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "/a", Permission: "user.read"}, {ID: "a", Title: "B", Path: "/b", Permission: "role.read"}}},
		{Owner: "account-http", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "/a", Permission: "user.read"}, {ID: "b", Title: "B", Path: "/a", Permission: "role.read"}}},
		{Owner: "account-http", Entries: []domain.Entry{{ID: "a", Title: "A", Path: "/a", Permission: "user.read", Children: []domain.Entry{{ID: "b", Title: "B", Path: "/b", Permission: "role.read"}}}}},
	} {
		if _, err := domain.New([]domain.Contribution{bad}, map[string]bool{"account-http": true}, valid); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("accepted %+v: %v", bad, err)
		}
	}
	deep := domain.Entry{ID: "leaf", Title: "Leaf", Path: "/leaf", Permission: "user.read"}
	for i := 0; i < 9; i++ {
		deep = domain.Entry{ID: fmt.Sprintf("group-%d", i), Title: "Group", Children: []domain.Entry{deep}}
	}
	if _, err := domain.New([]domain.Contribution{{Owner: "account-http", Entries: []domain.Entry{deep}}}, map[string]bool{"account-http": true}, valid); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("too deep accepted")
	}
}
