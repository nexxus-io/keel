package organization

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nexxus-io/keel/platform/organization/internal/domain"
	"github.com/nexxus-io/keel/platform/organization/internal/infrastructure/postgres"
)

var ErrInvalidUnit = domain.ErrInvalid
var ErrUnitNotFound = domain.ErrNotFound
var ErrDuplicateUnit = domain.ErrDuplicate
var ErrInvalidQuery = domain.ErrInvalidQuery
var ErrUnitVersion = domain.ErrVersion
var ErrUnitCycle = domain.ErrCycle
var ErrUnitRoot = domain.ErrRoot

type Unit struct {
	ID, ParentID, Name, Kind, Description string
	Version                               int64
}
type UnitInput struct{ ID, ParentID, Name, Kind, Description string }
type UnitQuery struct {
	Search, After string
	Limit         int
}

// TreeExecutor is a trusted same-database infrastructure port. Its caller must
// authorize scope and audit within the same transaction; it is not a sandbox.
type TreeExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func exportUnit(u domain.Unit) Unit {
	return Unit{ID: u.ID(), ParentID: u.Parent(), Name: u.Name(), Kind: string(u.Kind()), Description: u.Description(), Version: u.Version()}
}

// CreateUnitInTransaction never creates a second root. It acquires the tree
// lock, validates the parent, and joins the caller-owned transaction.
func CreateUnitInTransaction(ctx context.Context, tx TreeExecutor, input UnitInput) (Unit, error) {
	if tx == nil {
		return Unit{}, errors.New("organization transaction required")
	}
	unit, err := domain.New(input.ID, input.ParentID, input.Name, domain.Kind(input.Kind), input.Description)
	if err != nil {
		return Unit{}, err
	}
	if err := postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error { return tree.Create(ctx, unit) }); err != nil {
		return Unit{}, err
	}
	return exportUnit(unit), nil
}

// ListUnitsInTransaction returns unfiltered candidates. The trusted caller
// must check every unit against user permissions and audit before returning.
func ListUnitsInTransaction(ctx context.Context, tx TreeExecutor, q UnitQuery) ([]Unit, error) {
	if tx == nil {
		return nil, errors.New("organization transaction required")
	}
	var units []domain.Unit
	if err := postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error {
		var err error
		units, err = tree.List(ctx, domain.Query{Search: q.Search, After: q.After, Limit: q.Limit})
		return err
	}); err != nil {
		return nil, err
	}
	result := make([]Unit, 0, len(units))
	for _, unit := range units {
		result = append(result, exportUnit(unit))
	}
	return result, nil
}

// GetUnitInTransaction reads a trusted target under the shared tree lock.
// Callers must authorize before exposing any information from it.
func GetUnitInTransaction(ctx context.Context, tx TreeExecutor, id string) (Unit, error) {
	if tx == nil {
		return Unit{}, errors.New("organization transaction required")
	}
	var unit domain.Unit
	err := postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error { var err error; unit, err = tree.Get(ctx, id); return err })
	if err != nil {
		return Unit{}, err
	}
	return exportUnit(unit), nil
}

// ReviseUnitInTransaction joins the caller's authorization and audit transaction.
func ReviseUnitInTransaction(ctx context.Context, tx TreeExecutor, id string, version int64, input UnitInput) (Unit, error) {
	if tx == nil || !domain.ValidAccountID(id) {
		return Unit{}, domain.ErrInvalid
	}
	var unit domain.Unit
	err := postgres.WithTree(ctx, tx, func(tree *postgres.TreeTx) error {
		var err error
		unit, err = tree.Revise(ctx, id, version, input.ParentID, input.Name, domain.Kind(input.Kind), input.Description)
		return err
	})
	if err != nil {
		return Unit{}, err
	}
	return exportUnit(unit), nil
}
