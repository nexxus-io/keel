package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/nexxus-io/keel/foundation/postgres"
)

func TestCancelledOpenDoesNotReturnRegistry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, configs := range [][]postgres.Config{nil, {{Name: "main", DSN: "postgres://localhost/db"}}} {
		pool, err := postgres.Open(ctx, configs)
		if pool != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled initialization returned pool=%v error=%v", pool != nil, err)
		}
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, configs := range [][]postgres.Config{
		{{Name: "UPPER", DSN: "postgres://localhost/db"}},
		{{Name: "main", DSN: ""}},
		{{Name: "main", DSN: "postgres://localhost/db"}, {Name: "main", DSN: "postgres://localhost/db"}},
	} {
		if p, err := postgres.Open(context.Background(), configs); err == nil {
			p.Close()
			t.Fatal("expected invalid config")
		}
	}
}

func TestMultiplePostgresSources(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set KEEL_TEST_DATABASE_URL for isolated PostgreSQL test")
	}
	p, err := postgres.Open(context.Background(), []postgres.Config{{Name: "main", DSN: dsn}, {Name: "reporting", DSN: dsn}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, name := range []string{"main", "reporting"} {
		pool, err := p.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		var value int
		if err := pool.QueryRow(context.Background(), "SELECT 1").Scan(&value); err != nil || value != 1 {
			t.Fatalf("%s: %v, value %d", name, err, value)
		}
	}
	if _, err := p.Get("missing"); err == nil {
		t.Fatal("missing source should fail")
	}
}
