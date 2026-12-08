package postgres_test

import (
	"github.com/nexxus-io/keel/foundation/postgres"
	"testing"
)

func TestSelectOnlyRequiredPools(t *testing.T) {
	input := []postgres.Config{{Name: "main", DSN: "main"}, {Name: "reporting", DSN: "offline"}}
	got, err := postgres.Select(input, "main", "main")
	if err != nil || len(got) != 1 || got[0].Name != "main" {
		t.Fatal("unexpected selection")
	}
	if _, err := postgres.Select(input, "missing"); err == nil {
		t.Fatal("missing pool accepted")
	}
	if _, err := postgres.Select(append(input, input[0]), "main"); err == nil {
		t.Fatal("duplicate pool accepted")
	}
	got, err = postgres.Select(input)
	if err != nil || len(got) != 0 {
		t.Fatal("disabled pool selected")
	}
}
