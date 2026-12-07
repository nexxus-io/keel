package application

import (
	"context"
	"errors"
	"slices"

	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

var (
	ErrInvalidAssignments     = errors.New("invalid role assignments")
	ErrDisabledRoleAssignment = errors.New("disabled role cannot be assigned")
	ErrAssignmentState        = errors.New("invalid role assignment state")
)

type AssignmentTransaction interface {
	AuthorizeAssignment(context.Context, Actor, string) (bool, error)
	FindRoleForUpdate(context.Context, string) (domain.Role, error)
	CanGrant(context.Context, Actor, []domain.PermissionCode, domain.Scope) (bool, error)
	LoadAssignments(context.Context, string) (int64, []string, error)
	SaveAssignments(context.Context, string, int64, []string, []string) (int64, error)
	RecordAssignmentAudit(context.Context, Actor, string, string, bool) error
	RecordAssignmentReadAudit(context.Context, Actor, string) error
	RecordAssignmentNoopAudit(context.Context, Actor, string) error
}
type AssignmentUnitOfWork interface {
	WithinAssignments(context.Context, func(AssignmentTransaction) error) error
}
type Assignments struct {
	tx        AssignmentUnitOfWork
	catalogue *domain.Catalogue
}

func NewAssignments(tx AssignmentUnitOfWork, catalogue *domain.Catalogue) (*Assignments, error) {
	if tx == nil || catalogue == nil {
		return nil, errors.New("assignment transaction is required")
	}
	return &Assignments{tx: tx, catalogue: catalogue}, nil
}

// Get only reveals assignments whose roles the actor can itself grant.
func (s *Assignments) Get(ctx context.Context, actor Actor, target string) (int64, []string, error) {
	if !validActor(actor) {
		return 0, nil, ErrForbidden
	}
	if !domain.ValidRoleID(target) || target == actor.AccountID {
		return 0, nil, ErrInvalidAssignments
	}
	var version int64
	var roles []string
	err := s.tx.WithinAssignments(ctx, func(tx AssignmentTransaction) error {
		allowed, err := tx.AuthorizeAssignment(ctx, actor, target)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		version, roles, err = tx.LoadAssignments(ctx, target)
		if err != nil {
			return err
		}
		for _, id := range roles {
			role, err := tx.FindRoleForUpdate(ctx, id)
			if err != nil {
				return err
			}
			ok, err := tx.CanGrant(ctx, actor, role.Permissions(), role.Scope())
			if err != nil {
				return err
			}
			if !ok {
				return ErrForbidden
			}
		}
		allowed, err = tx.AuthorizeAssignment(ctx, actor, target)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		return tx.RecordAssignmentReadAudit(ctx, actor, target)
	})
	if err != nil {
		return 0, nil, err
	}
	return version, roles, nil
}

// Replace authorizes both the target operation and every changed role. A no-op
// retains the version. A newly initialized nonempty set starts at version 1.
func (s *Assignments) Replace(ctx context.Context, actor Actor, target string, expected int64, roles []string) (int64, bool, error) {
	if !validActor(actor) {
		return 0, false, ErrForbidden
	}
	if !domain.ValidRoleID(target) || target == actor.AccountID || expected < 0 || len(roles) > 1000 {
		return 0, false, ErrInvalidAssignments
	}
	wanted := slices.Clone(roles)
	slices.Sort(wanted)
	for i, id := range wanted {
		if !domain.ValidRoleID(id) || (i > 0 && id == wanted[i-1]) {
			return 0, false, ErrInvalidAssignments
		}
	}
	var version int64
	var changed bool
	err := s.tx.WithinAssignments(ctx, func(tx AssignmentTransaction) error {
		allowed, err := tx.AuthorizeAssignment(ctx, actor, target)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		var current []string
		version, current, err = tx.LoadAssignments(ctx, target)
		if err != nil {
			return err
		}
		if version != expected {
			return domain.ErrVersionConflict
		}
		added, removed := difference(wanted, current), difference(current, wanted)
		// A target holding a role beyond the actor's grant authority cannot be
		// modified, even when that role would remain unchanged.
		for _, id := range append(slices.Clone(current), added...) {
			role, err := tx.FindRoleForUpdate(ctx, id)
			if errors.Is(err, domain.ErrRoleNotFound) {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			ok, err := tx.CanGrant(ctx, actor, role.Permissions(), role.Scope())
			if err != nil {
				return err
			}
			if !ok {
				return ErrForbidden
			}
			if slices.Contains(added, id) {
				if !role.Enabled() {
					return ErrDisabledRoleAssignment
				}
				if err := s.catalogue.ValidateActivatable(role.Permissions()); err != nil {
					return err
				}
			}
		}
		if len(added) == 0 && len(removed) == 0 {
			allowed, err := tx.AuthorizeAssignment(ctx, actor, target)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrForbidden
			}
			return tx.RecordAssignmentNoopAudit(ctx, actor, target)
		}
		version, err = tx.SaveAssignments(ctx, target, expected, added, removed)
		if err != nil {
			return err
		}
		for _, id := range added {
			if err := tx.RecordAssignmentAudit(ctx, actor, target, id, true); err != nil {
				return err
			}
		}
		for _, id := range removed {
			if err := tx.RecordAssignmentAudit(ctx, actor, target, id, false); err != nil {
				return err
			}
		}
		changed = true
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return version, changed, nil
}

func difference(left, right []string) []string {
	result := []string{}
	for _, id := range left {
		if _, ok := slices.BinarySearch(right, id); !ok {
			result = append(result, id)
		}
	}
	return result
}
