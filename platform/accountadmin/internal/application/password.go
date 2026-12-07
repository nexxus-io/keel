package application

import (
	"context"
	"errors"
)

var ErrInvalidPasswordInput = errors.New("invalid password reset input")

// PasswordToken is an opaque application port; implementations must not log it.
type PasswordToken interface{ Valid() bool }
type PasswordPreparer interface {
	PreparePassword(string) (PasswordToken, error)
}
type PasswordTransaction interface {
	AuthorizePasswordReset(context.Context) error
	ResetPassword(context.Context, string, int64, PasswordToken) error
	AuditPasswordReset(context.Context) error
}
type PasswordRunner interface {
	WithinPasswordReset(context.Context, string, func(PasswordTransaction, TargetStatus) error) error
}
type PasswordService struct {
	preparer PasswordPreparer
	runner   PasswordRunner
}

func NewPasswordService(p PasswordPreparer, r PasswordRunner) (*PasswordService, error) {
	if p == nil || r == nil {
		return nil, errors.New("password reset dependencies are required")
	}
	return &PasswordService{preparer: p, runner: r}, nil
}

// Reset authorizes before hashing to avoid expensive work for denied requests.
func (s *PasswordService) Reset(ctx context.Context, targetID string, version int64, secret string) error {
	if targetID == "" || version < 0 {
		return ErrInvalidPasswordInput
	}
	return s.runner.WithinPasswordReset(ctx, targetID, func(tx PasswordTransaction, target TargetStatus) error {
		if err := tx.AuthorizePasswordReset(ctx); err != nil {
			return err
		}
		if target.ID != targetID || target.Version < 0 {
			return ErrInvalidPasswordInput
		}
		if target.Version != version {
			return ErrAccountVersionConflict
		}
		prepared, err := s.preparer.PreparePassword(secret)
		if err != nil {
			return err
		}
		if prepared == nil || !prepared.Valid() {
			return errors.New("password preparation failed")
		}
		if err := tx.ResetPassword(ctx, target.ID, target.Version, prepared); err != nil {
			return err
		}
		return tx.AuditPasswordReset(ctx)
	})
}
