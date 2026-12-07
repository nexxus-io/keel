package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nexxus-io/keel/platform/identity/internal/application"
)

type bootstrapStore struct {
	created         bool
	id, login, hash string
}

func (s *bootstrapStore) CreateInitialAccount(_ context.Context, id, login, hash string) (bool, error) {
	if s.created {
		return false, nil
	}
	s.created, s.id, s.login, s.hash = true, id, login, hash
	return true, nil
}

type bootstrapHasher struct{}

func (bootstrapHasher) Hash(string) (string, error) { return "only-a-hash", nil }

type bootstrapIDs struct{}

func (bootstrapIDs) NewID() (string, error) { return "generated-id", nil }

func TestBootstrapUseCase(t *testing.T) {
	store := &bootstrapStore{}
	service, err := application.NewBootstrap(store, bootstrapHasher{}, bootstrapIDs{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.InitializeAdmin(context.Background(), "short"); err == nil || store.created {
		t.Fatal("short initial password accepted")
	}
	if err := service.InitializeAdmin(context.Background(), "example-password"); err != nil {
		t.Fatal(err)
	}
	if store.id != "generated-id" || store.login != "admin" || store.hash != "only-a-hash" {
		t.Fatal("unexpected bootstrap input")
	}
	if err := service.InitializeAdmin(context.Background(), "different-password"); !errors.Is(err, application.ErrAlreadyInitialized) {
		t.Fatalf("second bootstrap: %v", err)
	}
}
