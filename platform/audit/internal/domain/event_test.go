package domain_test

import (
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/audit/internal/domain"
)

func TestSuccessEventRequiresValidatedFields(t *testing.T) {
	actor := "00000000-0000-4000-8000-000000000005"
	event, err := domain.Success(actor, "organization.create", "organization", "resource-1")
	if err != nil || !event.Valid() || event.Actor() != actor {
		t.Fatalf("valid event: %v", err)
	}
	for _, input := range [][4]string{{"", "organization.create", "organization", "1"}, {actor, "CREATE", "organization", "1"}, {actor, "organization.create", "Organization", "1"}, {actor, "organization.create", "organization", "bad\nvalue"}} {
		if _, err := domain.Success(input[0], input[1], input[2], input[3]); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("accepted invalid event: %v", err)
		}
	}
	if (domain.Event{}).Valid() {
		t.Fatal("zero event accepted")
	}
}
