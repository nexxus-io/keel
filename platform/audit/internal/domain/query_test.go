package domain_test

import (
	"github.com/nexxus-io/keel/platform/audit/internal/domain"
	"testing"
	"time"
)

func TestQueryValidation(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	valid := domain.Query{ActorID: "00000000-0000-4000-8000-000000000001", Action: "user.update", Limit: 100, Since: &start, Until: &end}
	if err := domain.ValidateQuery(valid); err != nil {
		t.Fatal(err)
	}
	invalid := []domain.Query{{Limit: 0}, {Limit: 101}, {Limit: 1, Before: -1}, {Limit: 1, ActorID: "invalid"}, {Limit: 1, Action: "USER.READ"}, {Limit: 1, Since: &end, Until: &start}}
	for _, q := range invalid {
		if err := domain.ValidateQuery(q); err == nil {
			t.Fatalf("invalid query accepted: %+v", q)
		}
	}
}
