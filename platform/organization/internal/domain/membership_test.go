package domain_test

import (
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/organization/internal/domain"
)

func TestMembershipSelection(t *testing.T) {
	ids := []string{child, root}
	s, err := domain.NewMembershipSelection(root, ids)
	if err != nil || s.Primary() != root || len(s.Organizations()) != 2 {
		t.Fatalf("valid selection: %v", err)
	}
	ids[0] = "mutated"
	out := s.Organizations()
	out[0] = "mutated"
	if s.Organizations()[0] == "mutated" || s.Organizations()[1] == "mutated" {
		t.Fatal("selection is mutable")
	}
	for _, tc := range []struct {
		primary string
		ids     []string
	}{{root, nil}, {"", []string{root}}, {child, []string{root}}, {root, []string{root, root}}, {root, []string{"invalid", root}}} {
		if _, err := domain.NewMembershipSelection(tc.primary, tc.ids); !errors.Is(err, domain.ErrInvalidMembership) {
			t.Fatalf("invalid selection accepted: %+v", tc)
		}
	}
	if _, err := domain.NewMembershipSelection("", nil); err != nil {
		t.Fatalf("empty selection: %v", err)
	}
}
