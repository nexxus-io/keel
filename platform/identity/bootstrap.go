package identity

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/platform/identity/internal/application"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/ids"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitystore "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
)

var ErrAlreadyInitialized = application.ErrAlreadyInitialized

// BootstrapAdmin reads the initial password once and only creates admin when
// the account table is empty. It never stores or logs a plaintext password.
func BootstrapAdmin(ctx context.Context, pool *pgxpool.Pool, input io.Reader) error {
	if input == nil {
		return errors.New("admin password input is required")
	}
	store, err := identitystore.New(pool)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(input, 75))
	if err != nil {
		return err
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	bootstrap, err := application.NewBootstrap(store, password.Bcrypt{}, ids.UUID{})
	if err != nil {
		return err
	}
	return bootstrap.InitializeAdmin(ctx, secret)
}
