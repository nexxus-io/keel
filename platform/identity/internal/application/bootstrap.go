package application

import (
	"context"
	"errors"
)

var ErrAlreadyInitialized = errors.New("identity accounts already exist; bootstrap did not modify them")

type BootstrapStore interface {
	CreateInitialAccount(context.Context, string, string, string) (bool, error)
}
type PasswordHasher interface{ Hash(string) (string, error) }
type IDGenerator interface{ NewID() (string, error) }

type Bootstrap struct {
	store  BootstrapStore
	hasher PasswordHasher
	ids    IDGenerator
}

func NewBootstrap(store BootstrapStore, hasher PasswordHasher, ids IDGenerator) (*Bootstrap, error) {
	if store == nil || hasher == nil || ids == nil {
		return nil, errors.New("bootstrap dependencies are required")
	}
	return &Bootstrap{store: store, hasher: hasher, ids: ids}, nil
}

// InitializeAdmin creates the initial account only when none exists. The store
// must enforce that condition atomically across concurrent instances.
func (s *Bootstrap) InitializeAdmin(ctx context.Context, secret string) error {
	if len(secret) < 10 || len(secret) > 72 {
		return errors.New("admin password must be 10–72 bytes")
	}
	hash, err := s.hasher.Hash(secret)
	if err != nil {
		return err
	}
	id, err := s.ids.NewID()
	if err != nil {
		return err
	}
	created, err := s.store.CreateInitialAccount(ctx, id, "admin", hash)
	if err != nil {
		return err
	}
	if !created {
		return ErrAlreadyInitialized
	}
	return nil
}
