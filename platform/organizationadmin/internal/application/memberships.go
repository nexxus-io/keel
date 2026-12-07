package application

import (
	"context"
	"errors"
)

var ErrInvalidMembershipInput = errors.New("invalid membership input")
var ErrMembershipVersion = errors.New("membership version conflict")

type MembershipSelection struct {
	Primary       string
	Organizations []string
}
type MembershipSet struct {
	Version       int64
	Primary       string
	Organizations []string
	Changed       bool
}
type MembershipTransaction interface {
	AuthorizeRead(context.Context) (MembershipSet, error)
	AuthorizeReplace(context.Context, MembershipSelection) (MembershipSet, MembershipSelection, error)
	Replace(context.Context, int64, MembershipSelection) (MembershipSet, error)
	AuditRead(context.Context) error
	AuditReplace(context.Context, bool) error
}
type MembershipRunner interface {
	WithinMembership(context.Context, string, func(MembershipTransaction) error) error
}
type MembershipService struct{ runner MembershipRunner }

func NewMembershipService(r MembershipRunner) (*MembershipService, error) {
	if r == nil {
		return nil, errors.New("membership runner required")
	}
	return &MembershipService{runner: r}, nil
}
func (s *MembershipService) Get(ctx context.Context, id string) (MembershipSet, error) {
	if id == "" {
		return MembershipSet{}, ErrInvalidMembershipInput
	}
	var result MembershipSet
	err := s.runner.WithinMembership(ctx, id, func(tx MembershipTransaction) error {
		var err error
		result, err = tx.AuthorizeRead(ctx)
		if err != nil {
			return err
		}
		return tx.AuditRead(ctx)
	})
	if err != nil {
		return MembershipSet{}, err
	}
	return result, nil
}
func (s *MembershipService) Replace(ctx context.Context, id string, version int64, selection MembershipSelection) (MembershipSet, error) {
	if id == "" || version < 0 {
		return MembershipSet{}, ErrInvalidMembershipInput
	}
	var result MembershipSet
	err := s.runner.WithinMembership(ctx, id, func(tx MembershipTransaction) error {
		current, normalized, err := tx.AuthorizeReplace(ctx, selection)
		if err != nil {
			return err
		}
		if current.Version != version {
			return ErrMembershipVersion
		}
		result, err = tx.Replace(ctx, version, normalized)
		if err != nil {
			return err
		}
		return tx.AuditReplace(ctx, result.Changed)
	})
	if err != nil {
		return MembershipSet{}, err
	}
	return result, nil
}
