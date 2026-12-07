package application

import (
	"context"
	"errors"
	"time"
)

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
type Page struct {
	Entries    []Entry
	NextBefore int64
}
type Transaction interface {
	Authorize(context.Context) error
	List(context.Context, Query) ([]Entry, error)
	Audit(context.Context) error
}
type Runner interface {
	Within(context.Context, func(Transaction) error) error
}
type Service struct{ runner Runner }

func New(r Runner) (*Service, error) {
	if r == nil {
		return nil, errors.New("audit query runner required")
	}
	return &Service{runner: r}, nil
}
func (s *Service) List(ctx context.Context, q Query) (Page, error) {
	var result Page
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.Authorize(ctx); err != nil {
			return err
		}
		entries, err := tx.List(ctx, q)
		if err != nil {
			return err
		}
		result.Entries = entries
		if len(entries) > q.Limit {
			result.Entries = entries[:q.Limit]
			result.NextBefore = result.Entries[len(result.Entries)-1].ID
		}
		return tx.Audit(ctx)
	})
	if err != nil {
		return Page{}, err
	}
	return result, nil
}
