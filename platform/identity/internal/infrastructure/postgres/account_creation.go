package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

type accountExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func InsertOrdinaryAccount(ctx context.Context, tx accountExecutor, id, login, hash string) error {
	_, err := tx.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash,enabled,super_admin,must_change_password) VALUES($1,$2,$3,true,false,true)`, id, login, hash)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "identity_accounts_login" {
		return domain.ErrLoginTaken
	}
	return err
}
