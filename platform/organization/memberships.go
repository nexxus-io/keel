package organization

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
	"github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

var ErrInvalidMembership = domain.ErrInvalidMembership
var ErrMembershipVersion = domain.ErrVersion
var ErrMembershipState = errors.New("invalid stored membership state")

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

func NormalizeMembershipSelection(primary string, ids []string) (MembershipSelection, error) {
	selection, err := domain.NewMembershipSelection(primary, ids)
	if err != nil {
		return MembershipSelection{}, err
	}
	return MembershipSelection{Primary: selection.Primary(), Organizations: selection.Organizations()}, nil
}

// ReadMembershipsInTransaction is an unfiltered infrastructure port; its
// caller must lock the account, authorize the whole selection and audit.
func ReadMembershipsInTransaction(ctx context.Context, tx TreeExecutor, accountID string) (MembershipSet, error) {
	if tx == nil {
		return MembershipSet{}, errors.New("organization transaction required")
	}
	var version int64
	var selection domain.MembershipSelection
	err := postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error {
		var err error
		version, selection, err = tree.LoadMemberships(ctx, accountID)
		return err
	})
	if errors.Is(err, domain.ErrInvalidMembership) {
		return MembershipSet{}, ErrMembershipState
	}
	if err != nil {
		return MembershipSet{}, err
	}
	return MembershipSet{Version: version, Primary: selection.Primary(), Organizations: selection.Organizations()}, nil
}

// ReplaceMembershipsInTransaction is an infrastructure port. The caller must
// protect the account, current and new scopes, assigned roles and audit.
func ReplaceMembershipsInTransaction(ctx context.Context, tx TreeExecutor, accountID string, expected int64, selection MembershipSelection) (MembershipSet, error) {
	if tx == nil {
		return MembershipSet{}, errors.New("organization transaction required")
	}
	valid, err := domain.NewMembershipSelection(selection.Primary, selection.Organizations)
	if err != nil {
		return MembershipSet{}, err
	}
	var version int64
	var changed bool
	err = postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error {
		var err error
		version, changed, err = tree.ReplaceMemberships(ctx, accountID, expected, valid)
		return err
	})
	if err != nil {
		return MembershipSet{}, err
	}
	return MembershipSet{Version: version, Primary: valid.Primary(), Organizations: valid.Organizations(), Changed: changed}, nil
}
