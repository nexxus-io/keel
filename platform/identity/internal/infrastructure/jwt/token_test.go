package jwt_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/jwt"
)

func TestTokenValidation(t *testing.T) {
	key := bytes.Repeat([]byte{'a'}, 32)
	signer, err := jwt.New(key, "issuer", "browser", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	principal := domain.Principal{AccountID: "user-1", SessionID: "session-1", AccountVersion: 1}
	token, err := signer.Issue(principal, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := signer.Parse(token, now.Add(time.Minute))
	if err != nil || got.AccountID != principal.AccountID || got.SessionID != principal.SessionID || got.AccountVersion != principal.AccountVersion || !got.AccessExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := signer.Parse(token, now.Add(11*time.Minute)); err == nil {
		t.Fatal("expired token accepted")
	}
	other, err := jwt.New(bytes.Repeat([]byte{'b'}, 32), "issuer", "browser", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Parse(token, now); err == nil {
		t.Fatal("wrong key accepted")
	}
	wrongAudience, _ := jwt.New(key, "issuer", "other", 10*time.Minute)
	if _, err := wrongAudience.Parse(token, now); err == nil {
		t.Fatal("wrong audience accepted")
	}
}
