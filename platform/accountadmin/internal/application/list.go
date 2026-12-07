package application

import (
	"context"
	"errors"
)

var ErrInvalidQuery = errors.New("invalid account query")
var ErrQueryTooBroad = errors.New("account query exceeds scan limit")

type AccountQuery struct {
	Search, After string
	Limit         int
}
type AccountSummary struct {
	ID, Login, DisplayName, Email, Phone                                              string
	Enabled, SuperAdmin, MustChangePassword                                           bool
	Version, ProfileVersion                                                           int64
	CanUpdate, CanChangeStatus, CanResetPassword, CanAssignRoles, MayManageMembership bool
}
type AccountPage struct {
	Accounts  []AccountSummary
	NextAfter string
	CanCreate bool
}
type ListTransaction interface {
	BeginList(context.Context) error
	CanCreate(context.Context) (bool, error)
	Candidates(context.Context, AccountQuery) ([]AccountSummary, error)
	CanRead(context.Context, string) (bool, error)
	Actions(context.Context, AccountSummary) (bool, bool, bool, bool, bool, error)
	AuditList(context.Context) error
}
type ListRunner interface {
	WithinList(context.Context, func(ListTransaction) error) error
}
type Lister struct{ runner ListRunner }

func NewLister(runner ListRunner) (*Lister, error) {
	if runner == nil {
		return nil, errors.New("account list runner is required")
	}
	return &Lister{runner: runner}, nil
}

// List filters every candidate before returning it. Scans are bounded and do
// not return total counts or expose candidates outside the actor's scope.
func (s *Lister) List(ctx context.Context, q AccountQuery) (AccountPage, error) {
	if q.Limit < 1 || q.Limit > 100 {
		return AccountPage{}, ErrInvalidQuery
	}
	page := AccountPage{Accounts: []AccountSummary{}}
	err := s.runner.WithinList(ctx, func(tx ListTransaction) error {
		if err := tx.BeginList(ctx); err != nil {
			return err
		}
		var err error
		page.CanCreate, err = tx.CanCreate(ctx)
		if err != nil {
			return err
		}
		finish := func() error {
			for i := range page.Accounts {
				a := &page.Accounts[i]
				var err error
				a.CanUpdate, a.CanChangeStatus, a.CanResetPassword, a.CanAssignRoles, a.MayManageMembership, err = tx.Actions(ctx, *a)
				if err != nil {
					return err
				}
			}
			return tx.AuditList(ctx)
		}
		after := q.After
		scanned := 0
		for {
			batchSize := min(100, 5000-scanned)
			if batchSize == 0 {
				return ErrQueryTooBroad
			}
			batch, err := tx.Candidates(ctx, AccountQuery{Search: q.Search, After: after, Limit: batchSize})
			if err != nil {
				return err
			}
			scanned += len(batch)
			for _, candidate := range batch {
				ok, err := tx.CanRead(ctx, candidate.ID)
				if err != nil {
					return err
				}
				if ok {
					page.Accounts = append(page.Accounts, candidate)
				}
				if len(page.Accounts) > q.Limit {
					page.Accounts = page.Accounts[:q.Limit]
					page.NextAfter = page.Accounts[len(page.Accounts)-1].ID
					return finish()
				}
			}
			if len(batch) < batchSize {
				break
			}
			after = batch[len(batch)-1].ID
		}
		return finish()
	})
	if err != nil {
		return AccountPage{}, err
	}
	return page, nil
}
