package upgrade_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIsolatedDatabaseURL(t *testing.T) {
	for _, tc := range []struct {
		name, dsn string
		valid     bool
	}{
		{"valid URL", "postgres://tester:secret@127.0.0.1:5432/admin?sslmode=disable", true},
		{"keyword connection string", "host=127.0.0.1 dbname=admin", false},
		{"query overrides database", "postgres://tester:secret@127.0.0.1:5432/admin?dbname=other", false},
		{"invalid URL", "://secret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := isolatedDatabaseURL(tc.dsn, "keel_test_example")
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if err != nil {
				if strings.Contains(err.Error(), "secret") {
					t.Fatal("error exposed credentials")
				}
				return
			}
			cfg, err := pgxpool.ParseConfig(value)
			if err != nil || cfg.ConnConfig.Database != "keel_test_example" {
				t.Fatal("connection does not select the isolated database")
			}
		})
	}
}
