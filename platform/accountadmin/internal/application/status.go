package application

import (
	"context"
	"errors"
)

var ErrAccountVersionConflict = errors.New("account version conflict")
var ErrInvalidStatusInput = errors.New("invalid account status input")

type TargetStatus struct {
	ID      string
	Enabled bool
	Version int64
}
type StatusResult struct {
	ID      string
	Enabled bool
	Version int64
	Changed bool
}
type StatusTransaction interface {
	AuthorizeStatus(context.Context) error
	UpdateStatus(context.Context, string, int64, bool) error
	AuditStatus(context.Context, bool) error
}
type StatusRunner interface {
	WithinStatus(context.Context, string, func(StatusTransaction, TargetStatus) error) error
}
type StatusService struct{ runner StatusRunner }

func NewStatusService(runner StatusRunner) (*StatusService, error) {
	if runner == nil {
		return nil, errors.New("status runner is required")
	}
	return &StatusService{runner: runner}, nil
}
func (s *StatusService) Set(ctx context.Context, targetID string, version int64, enabled bool) (StatusResult, error) {
	if targetID == "" || version < 0 {
		return StatusResult{}, ErrInvalidStatusInput
	}
	var result StatusResult
	err := s.runner.WithinStatus(ctx, targetID, func(tx StatusTransaction, target TargetStatus) error {
		if err := tx.AuthorizeStatus(ctx); err != nil {
			return err
		}
		if target.ID != targetID || target.Version < 0 {
			return ErrInvalidStatusInput
		}
		if target.Version != version {
			return ErrAccountVersionConflict
		}
		result = StatusResult{ID: target.ID, Enabled: enabled, Version: target.Version, Changed: target.Enabled != enabled}
		if result.Changed {
			if err := tx.UpdateStatus(ctx, target.ID, target.Version, enabled); err != nil {
				return err
			}
			result.Version++
		}
		return tx.AuditStatus(ctx, enabled)
	})
	if err != nil {
		return StatusResult{}, err
	}
	return result, nil
}
