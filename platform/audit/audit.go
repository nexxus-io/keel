// Package audit provides an explicit in-process audit contract for platform adapters.
package audit

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/audit/internal/domain"
	"github.com/nexxus-io/keel/platform/audit/internal/infrastructure/postgres"
)

var ErrInvalid = domain.ErrInvalid

// Event is opaque and cannot be constructed from arbitrary fields without validation.
type Event struct{ value domain.Event }

// Success constructs an event for a successfully authorized operation. The
// actor must come from a verified session, never from request data.
func Success(actor, action, kind, id string) (Event, error) {
	e, err := domain.Success(actor, action, kind, id)
	return Event{value: e}, err
}

func Migrate(ctx context.Context, pool *pgxpool.Pool) error { return postgres.Migrate(ctx, pool) }
func Check(ctx context.Context, pool *pgxpool.Pool) error   { return postgres.Check(ctx, pool) }

// Record joins the provided PostgreSQL transaction. It does not authenticate,
// authorize or commit; those responsibilities belong to the use case adapter.
func Record(ctx context.Context, tx pgx.Tx, event Event) error {
	return postgres.Record(ctx, tx, event.value)
}
