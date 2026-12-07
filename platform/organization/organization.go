// Package organization exposes narrowly scoped in-process organization ports.
package organization

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

// Migrate is explicitly invoked by trusted setup code; it is not startup DDL.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	store, err := postgres.New(pool)
	if err != nil {
		return err
	}
	return store.Migrate(ctx)
}

// Check verifies migration history and essential organization tables.
func Check(ctx context.Context, pool *pgxpool.Pool) error {
	store, err := postgres.New(pool)
	if err != nil {
		return err
	}
	return store.Check(ctx)
}

// Hierarchy is a read-only view scoped to a caller-owned transaction. Its tree
// lock remains held until transaction end. Acquire it after identity locks and
// before authorization locks. This is infrastructure composition, not an API.
type Hierarchy struct{ view *postgres.Hierarchy }

func NewHierarchy(ctx context.Context, tx pgx.Tx) (*Hierarchy, error) {
	view, err := postgres.NewHierarchy(ctx, tx)
	if err != nil {
		return nil, err
	}
	return &Hierarchy{view: view}, nil
}

func (h *Hierarchy) Active(ctx context.Context, id string) (bool, error) {
	if h == nil || h.view == nil {
		return false, errors.New("organization hierarchy is not initialized")
	}
	return h.view.Active(ctx, id)
}
func (h *Hierarchy) Descendant(ctx context.Context, ancestor, id string) (bool, error) {
	if h == nil || h.view == nil {
		return false, errors.New("organization hierarchy is not initialized")
	}
	return h.view.Descendant(ctx, ancestor, id)
}

// PrimaryOrganization reads a consistent, active primary membership within
// the hierarchy transaction. No membership returns an empty ID.
func (h *Hierarchy) PrimaryOrganization(ctx context.Context, accountID string) (string, error) {
	if h == nil || h.view == nil {
		return "", errors.New("organization hierarchy is not initialized")
	}
	return h.view.PrimaryOrganization(ctx, accountID)
}

// ActiveScope resolves an organization's active roots and descendants while
// holding this transaction's hierarchy lock. It is for trusted same-process
// authorization adapters and must not be exposed directly to request clients.
func (h *Hierarchy) ActiveScope(ctx context.Context, all bool, exact, subtrees []string) ([]string, []string, error) {
	if h == nil || h.view == nil {
		return nil, nil, errors.New("organization hierarchy is not initialized")
	}
	return h.view.ActiveScope(ctx, all, exact, subtrees)
}
