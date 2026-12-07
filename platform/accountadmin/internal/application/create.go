// Package application coordinates ordinary-account creation via narrow ports.
package application

import (
	"context"
	"errors"
)

type Prepared interface {
	ID() string
	Login() string
}
type Preparer interface {
	Prepare(string, string) (Prepared, error)
}
type Transaction interface {
	AuthorizeCreate(context.Context) error
	Insert(context.Context, Prepared) error
	AuditCreate(context.Context, string) error
}
type Runner interface {
	Within(context.Context, func(Transaction) error) error
}
type Account struct{ ID, Login string }
type Creator struct {
	preparer Preparer
	runner   Runner
}

func NewCreator(preparer Preparer, runner Runner) (*Creator, error) {
	if preparer == nil || runner == nil {
		return nil, errors.New("account creation dependencies are required")
	}
	return &Creator{preparer: preparer, runner: runner}, nil
}
func (c *Creator) Create(ctx context.Context, login, secret string) (Account, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}
	var prepared Prepared
	if err := c.runner.Within(ctx, func(tx Transaction) error {
		if err := tx.AuthorizeCreate(ctx); err != nil {
			return err
		}
		var err error
		prepared, err = c.preparer.Prepare(login, secret)
		if err != nil {
			return err
		}
		if prepared == nil || prepared.ID() == "" || prepared.Login() == "" {
			return errors.New("invalid prepared account")
		}
		if err := tx.Insert(ctx, prepared); err != nil {
			return err
		}
		return tx.AuditCreate(ctx, prepared.ID())
	}); err != nil {
		return Account{}, err
	}
	return Account{ID: prepared.ID(), Login: prepared.Login()}, nil
}
