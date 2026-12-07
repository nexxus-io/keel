package identity

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/nexxus-io/keel/platform/identity/internal/domain"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

var ErrInvalidAccountQuery = domain.ErrInvalidAccountQuery

type AccountQuery struct {
	Search, After string
	Limit         int
}
type AccountSummary struct {
	ID, Login, DisplayName, Email, Phone    string
	Enabled, SuperAdmin, MustChangePassword bool
	Version, ProfileVersion                 int64
}
type AccountQueryExecutor interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// ListAccountsInTransaction is a trusted, unfiltered storage port. The caller
// must authorize and filter every account, and audit before returning results.
// The executor must be in the same configured identity database transaction.
func (r *Runtime) ListAccountsInTransaction(ctx context.Context, tx AccountQueryExecutor, q AccountQuery) ([]AccountSummary, error) {
	if r == nil || r.service == nil || tx == nil {
		return nil, errors.New("identity and transaction are required")
	}
	rows, err := identitystore.ListAccounts(ctx, tx, domain.AccountQuery{Search: q.Search, After: q.After, Limit: q.Limit})
	if err != nil {
		return nil, err
	}
	result := make([]AccountSummary, 0, len(rows))
	for _, a := range rows {
		result = append(result, AccountSummary{ID: a.ID, Login: a.Login, DisplayName: a.DisplayName, Email: a.Email, Phone: a.Phone, Enabled: a.Enabled, SuperAdmin: a.SuperAdmin, MustChangePassword: a.MustChangePassword, Version: a.Version, ProfileVersion: a.ProfileVersion})
	}
	return result, nil
}
