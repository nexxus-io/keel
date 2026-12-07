package audit

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/audit/internal/domain"
	"github.com/nexxus-io/keel/platform/audit/internal/infrastructure/postgres"
	"time"
)

var ErrInvalidQuery = domain.ErrInvalidQuery

type Query struct {
	ActorID, Action string
	Before          int64
	Since, Until    *time.Time
	Limit           int
}
type Entry struct {
	ID                                    int64
	ActorID, Action, TargetKind, TargetID string
	OccurredAt                            time.Time
}
type QueryExecutor interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// ListInTransaction is a trusted, unfiltered same-database port. The caller
// must authorize the entire audit scope and record access in the same transaction.
func ListInTransaction(ctx context.Context, tx QueryExecutor, q Query) ([]Entry, error) {
	if tx == nil {
		return nil, errors.New("audit transaction required")
	}
	entries, err := postgres.List(ctx, tx, domain.Query{ActorID: q.ActorID, Action: q.Action, Before: q.Before, Since: q.Since, Until: q.Until, Limit: q.Limit})
	if err != nil {
		return nil, err
	}
	result := make([]Entry, 0, len(entries))
	for _, e := range entries {
		result = append(result, Entry{ID: e.ID, ActorID: e.ActorID, Action: e.Action, TargetKind: e.TargetKind, TargetID: e.TargetID, OccurredAt: e.OccurredAt})
	}
	return result, nil
}
