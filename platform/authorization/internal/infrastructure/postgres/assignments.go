package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/authorization/internal/application"
	"github.com/nexxus-io/keel/platform/authorization/internal/domain"
)

type AssignmentGuard interface {
	Prepare(context.Context, pgx.Tx) error
	Revalidate(context.Context, pgx.Tx) error
	AuthorizeAssignment(context.Context, pgx.Tx, application.Actor, string) (bool, error)
	CanGrant(context.Context, pgx.Tx, application.Actor, []domain.PermissionCode, domain.Scope) (bool, error)
	RecordAssignmentAudit(context.Context, pgx.Tx, application.Actor, string, string, bool) error
	RecordAssignmentReadAudit(context.Context, pgx.Tx, application.Actor, string) error
	RecordAssignmentNoopAudit(context.Context, pgx.Tx, application.Actor, string) error
}

type AssignmentUnitOfWork struct {
	Policy PolicyHooks
	pool   *pgxpool.Pool
	guard  AssignmentGuard
}

func NewAssignmentUnitOfWork(pool *pgxpool.Pool, guard AssignmentGuard) (*AssignmentUnitOfWork, error) {
	if pool == nil || guard == nil {
		return nil, errors.New("assignment pool and guard are required")
	}
	return &AssignmentUnitOfWork{pool: pool, guard: guard}, nil
}
func (u *AssignmentUnitOfWork) WithinAssignments(ctx context.Context, fn func(application.AssignmentTransaction) error) error {
	if fn == nil {
		return errors.New("assignment callback is required")
	}
	return u.Policy.Within(ctx, u.pool, func(tx pgx.Tx, invalidate func() error) error {
		if err := u.guard.Prepare(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, RoleLockID); err != nil {
			return err
		}
		if err := u.guard.Revalidate(ctx, tx); err != nil {
			return err
		}
		if err := fn(&assignmentTransaction{tx: tx, guard: u.guard}); err != nil {
			return err
		}
		return invalidate()
	})
}

type assignmentTransaction struct {
	tx    pgx.Tx
	guard AssignmentGuard
}

func (t *assignmentTransaction) AuthorizeAssignment(ctx context.Context, a application.Actor, target string) (bool, error) {
	return t.guard.AuthorizeAssignment(ctx, t.tx, a, target)
}
func (t *assignmentTransaction) FindRoleForUpdate(ctx context.Context, id string) (domain.Role, error) {
	return (&transaction{tx: t.tx}).FindRoleForUpdate(ctx, id)
}
func (t *assignmentTransaction) CanGrant(ctx context.Context, a application.Actor, p []domain.PermissionCode, s domain.Scope) (bool, error) {
	return t.guard.CanGrant(ctx, t.tx, a, p, s)
}
func (t *assignmentTransaction) RecordAssignmentAudit(ctx context.Context, a application.Actor, target, role string, added bool) error {
	return t.guard.RecordAssignmentAudit(ctx, t.tx, a, target, role, added)
}
func (t *assignmentTransaction) RecordAssignmentReadAudit(ctx context.Context, a application.Actor, target string) error {
	return t.guard.RecordAssignmentReadAudit(ctx, t.tx, a, target)
}
func (t *assignmentTransaction) RecordAssignmentNoopAudit(ctx context.Context, a application.Actor, target string) error {
	return t.guard.RecordAssignmentNoopAudit(ctx, t.tx, a, target)
}

func (t *assignmentTransaction) LoadAssignments(ctx context.Context, account string) (int64, []string, error) {
	var version int64
	err := t.tx.QueryRow(ctx, `SELECT version FROM "authorization".assignment_versions WHERE account_id=$1 FOR UPDATE`, account).Scan(&version)
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return 0, nil, err
	}
	rows, err := t.tx.Query(ctx, `SELECT role_id::text FROM "authorization".role_assignments WHERE account_id=$1 ORDER BY role_id`, account)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	if len(ids) > 1000 {
		return 0, nil, application.ErrAssignmentState
	}
	if missing && len(ids) > 0 {
		return 0, nil, application.ErrAssignmentState
	}
	return version, ids, nil
}

func (t *assignmentTransaction) SaveAssignments(ctx context.Context, account string, expected int64, added, removed []string) (int64, error) {
	var version int64
	if expected == 0 {
		if _, err := t.tx.Exec(ctx, `INSERT INTO "authorization".assignment_versions(account_id,version) VALUES($1,1)`, account); err != nil {
			return 0, err
		}
		version = 1
	} else {
		tag, err := t.tx.Exec(ctx, `UPDATE "authorization".assignment_versions SET version=version+1 WHERE account_id=$1 AND version=$2`, account, expected)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != 1 {
			return 0, domain.ErrVersionConflict
		}
		version = expected + 1
	}
	for _, id := range removed {
		tag, err := t.tx.Exec(ctx, `DELETE FROM "authorization".role_assignments WHERE account_id=$1 AND role_id=$2`, account, id)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != 1 {
			return 0, application.ErrAssignmentState
		}
	}
	for _, id := range added {
		if _, err := t.tx.Exec(ctx, `INSERT INTO "authorization".role_assignments(account_id,role_id) VALUES($1,$2)`, account, id); err != nil {
			return 0, err
		}
	}
	return version, nil
}
