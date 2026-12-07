// Package application coordinates organization management using narrow ports.
package application

import (
	"context"
	"errors"
)

var ErrInvalidQuery = errors.New("invalid organization query")
var ErrQueryTooBroad = errors.New("organization query exceeds scan limit")

type Unit struct {
	ID, ParentID, Name, Kind, Description string
	Version                               int64
	ParentHidden                          bool
	CanCreateChild, CanUpdate, CanMove    bool
}
type Input struct{ ParentID, Name, Kind, Description string }
type UpdateInput struct {
	Name, Kind, Description string
	ParentID                *string
	Version                 int64
}
type UpdateResult struct {
	ID      string
	Version int64
}
type Query struct {
	Search, After string
	Limit         int
}
type Page struct {
	Units     []Unit
	NextAfter string
}
type Transaction interface {
	AuthorizeParent(context.Context, string) error
	Create(context.Context, Input) (Unit, error)
	AuditCreate(context.Context, string) error
	BeginList(context.Context) error
	Candidates(context.Context, Query) ([]Unit, error)
	CanRead(context.Context, string) (bool, error)
	Actions(context.Context, Unit) (bool, bool, bool, error)
	AuditList(context.Context) error
	AuthorizeUpdate(context.Context, string) error
	LoadUnit(context.Context, string) (Unit, error)
	AuthorizeMove(context.Context) error
	CheckMoveImpact(context.Context, string, string, string) error
	ReviseUnit(context.Context, string, UpdateInput) (Unit, error)
	AuditUpdate(context.Context, string, bool) error
}
type Runner interface {
	Within(context.Context, func(Transaction) error) error
}
type Service struct{ runner Runner }

func New(r Runner) (*Service, error) {
	if r == nil {
		return nil, errors.New("organization runner is required")
	}
	return &Service{runner: r}, nil
}
func (s *Service) Create(ctx context.Context, in Input) (Unit, error) {
	var created Unit
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.AuthorizeParent(ctx, in.ParentID); err != nil {
			return err
		}
		var err error
		created, err = tx.Create(ctx, in)
		if err != nil {
			return err
		}
		return tx.AuditCreate(ctx, created.ID)
	})
	if err != nil {
		return Unit{}, err
	}
	return created, nil
}
func (s *Service) List(ctx context.Context, q Query) (Page, error) {
	if q.Limit < 1 || q.Limit > 100 {
		return Page{}, ErrInvalidQuery
	}
	page := Page{Units: []Unit{}}
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.BeginList(ctx); err != nil {
			return err
		}
		finish := func() error {
			for i := range page.Units {
				u := &page.Units[i]
				var err error
				u.CanCreateChild, u.CanUpdate, u.CanMove, err = tx.Actions(ctx, *u)
				if err != nil {
					return err
				}
			}
			return tx.AuditList(ctx)
		}
		after := q.After
		scanned := 0
		for {
			size := min(100, 5000-scanned)
			if size == 0 {
				return ErrQueryTooBroad
			}
			batch, err := tx.Candidates(ctx, Query{Search: q.Search, After: after, Limit: size})
			if err != nil {
				return err
			}
			scanned += len(batch)
			for _, unit := range batch {
				allowed, err := tx.CanRead(ctx, unit.ID)
				if err != nil {
					return err
				}
				if allowed {
					if unit.ParentID != "" {
						parentAllowed, err := tx.CanRead(ctx, unit.ParentID)
						if err != nil {
							return err
						}
						if !parentAllowed {
							unit.ParentID = ""
							unit.ParentHidden = true
						}
					}
					page.Units = append(page.Units, unit)
				}
				if len(page.Units) > q.Limit {
					page.Units = page.Units[:q.Limit]
					page.NextAfter = page.Units[len(page.Units)-1].ID
					return finish()
				}
			}
			if len(batch) < size {
				break
			}
			after = batch[len(batch)-1].ID
		}
		return finish()
	})
	if err != nil {
		return Page{}, err
	}
	return page, nil
}

func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (UpdateResult, error) {
	if in.Version < 1 {
		return UpdateResult{}, ErrInvalidQuery
	}
	var result UpdateResult
	err := s.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.AuthorizeUpdate(ctx, id); err != nil {
			return err
		}
		current, err := tx.LoadUnit(ctx, id)
		if err != nil {
			return err
		}
		parent := current.ParentID
		parentSpecified := in.ParentID != nil
		if parentSpecified {
			parent = *in.ParentID
		}
		// Even an unchanged guess must require move permission; otherwise a
		// caller could probe a hidden parent by observing success or denial.
		if parentSpecified {
			if err = tx.AuthorizeMove(ctx); err != nil {
				return err
			}
			if err = tx.CheckMoveImpact(ctx, id, current.ParentID, parent); err != nil {
				return err
			}
		}
		in.ParentID = &parent
		updated, err := tx.ReviseUnit(ctx, id, in)
		if err != nil {
			return err
		}
		if err = tx.AuditUpdate(ctx, id, parentSpecified); err != nil {
			return err
		}
		result = UpdateResult{ID: updated.ID, Version: updated.Version}
		return nil
	})
	if err != nil {
		return UpdateResult{}, err
	}
	return result, nil
}
