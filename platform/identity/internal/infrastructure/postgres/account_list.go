package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
)

type accountQueryExecutor interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func ListAccounts(ctx context.Context, tx accountQueryExecutor, query domain.AccountQuery) ([]domain.AccountSummary, error) {
	query, err := domain.NormalizeAccountQuery(query)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text,login,display_name,email,phone,enabled,super_admin,must_change_password,version,profile_version FROM identity.accounts WHERE (NULLIF($2::text,'') IS NULL OR id>NULLIF($2::text,'')::uuid) AND strpos(lower(login),lower($1))>0 ORDER BY id LIMIT $3`, query.Search, query.After, query.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.AccountSummary{}
	for rows.Next() {
		var a domain.AccountSummary
		if err := rows.Scan(&a.ID, &a.Login, &a.DisplayName, &a.Email, &a.Phone, &a.Enabled, &a.SuperAdmin, &a.MustChangePassword, &a.Version, &a.ProfileVersion); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
