package domain_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/platform/organization/internal/domain"
)

const root = "00000000-0000-4000-8000-000000000001"
const child = "00000000-0000-4000-8000-000000000002"

func TestOrganizationRules(t *testing.T) {
	u, err := domain.New(child, root, " 技术部 ", domain.Department, "说明")
	if err != nil || u.Name() != "技术部" || u.Version() != 1 {
		t.Fatalf("new organization: %v", err)
	}
	if _, err := u.Revise(2, root, "新名", domain.Team, ""); !errors.Is(err, domain.ErrVersion) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := u.Revise(1, "", "新名", domain.Team, ""); !errors.Is(err, domain.ErrRoot) {
		t.Fatalf("second root: %v", err)
	}
	rootUnit, err := domain.Restore(root, "", "组织", domain.Company, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rootUnit.Revise(1, child, "组织", domain.Company, ""); !errors.Is(err, domain.ErrRoot) {
		t.Fatalf("root moved: %v", err)
	}
	if _, err := domain.New(child, child, "自指", domain.Team, ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("self parent: %v", err)
	}
	maxUnit, err := domain.Restore(child, root, "满版本", domain.Team, "", math.MaxInt64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = maxUnit.Revise(math.MaxInt64, root, "名称", domain.Team, ""); !errors.Is(err, domain.ErrVersion) {
		t.Fatalf("version overflow: %v", err)
	}
	if _, err := domain.New(child, root, strings.Repeat("a", 121), domain.Team, ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("long name: %v", err)
	}
	if _, err := domain.New(child, root, "名称", domain.Team, strings.Repeat("说", 501)); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("long description: %v", err)
	}
}
