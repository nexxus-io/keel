package domain_test

import (
	"errors"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"strings"
	"testing"
)

func TestNormalizeProfile(t *testing.T) {
	p, err := domain.NormalizeProfile(domain.Profile{DisplayName: " 张三 ", Email: " person@example.test ", Phone: " +86 123 "})
	if err != nil || p.DisplayName != "张三" || p.Email != "person@example.test" || p.Phone != "+86 123" {
		t.Fatalf("normalized: %+v %v", p, err)
	}
	invalid := []domain.Profile{
		{DisplayName: "bad\nname"}, {DisplayName: strings.Repeat("人", 121)}, {DisplayName: string([]byte{0xff})},
		{Email: "Person <person@example.test>"}, {Email: "missing-domain"}, {Email: "person@example.test\r\n"},
		{Phone: strings.Repeat("1", 33)}, {Phone: "12x3"},
	}
	for _, item := range invalid {
		if _, err := domain.NormalizeProfile(item); !errors.Is(err, domain.ErrInvalidProfile) {
			t.Fatalf("invalid profile accepted: %+v %v", item, err)
		}
	}
}
