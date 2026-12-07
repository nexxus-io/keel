package application

import (
	"context"
	"errors"
)

var ErrInvalidProfileInput = errors.New("invalid profile input")

type Profile struct {
	DisplayName, Email, Phone string
	Version                   int64
}
type ProfileTransaction interface {
	AuthorizeProfile(context.Context) error
	UpdateProfile(context.Context, string, Profile) (int64, error)
	AuditProfile(context.Context) error
}
type ProfileRunner interface {
	WithinProfile(context.Context, string, func(ProfileTransaction) error) error
}
type ProfileService struct{ runner ProfileRunner }

func NewProfileService(r ProfileRunner) (*ProfileService, error) {
	if r == nil {
		return nil, errors.New("profile runner required")
	}
	return &ProfileService{runner: r}, nil
}
func (s *ProfileService) Update(ctx context.Context, id string, p Profile) (int64, error) {
	if p.Version < 1 {
		return 0, ErrInvalidProfileInput
	}
	var version int64
	err := s.runner.WithinProfile(ctx, id, func(tx ProfileTransaction) error {
		if err := tx.AuthorizeProfile(ctx); err != nil {
			return err
		}
		var err error
		version, err = tx.UpdateProfile(ctx, id, p)
		if err != nil {
			return err
		}
		return tx.AuditProfile(ctx)
	})
	if err != nil {
		return 0, err
	}
	return version, nil
}
