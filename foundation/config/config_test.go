package config_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/foundation/config"
)

type source string

func (s source) Load(context.Context) ([]byte, error) { return []byte(s), nil }

type badSource struct{}

func (badSource) Load(context.Context) ([]byte, error) { return nil, errors.New("offline") }

type cancelSource struct{ cancel context.CancelFunc }

func (s cancelSource) Load(context.Context) ([]byte, error) {
	s.cancel()
	return []byte(`{}`), nil
}

func TestCancelledConfigurationIsNotAccepted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := config.Load(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled empty load: %v", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if _, err := config.Load(ctx, "", cancelSource{cancel}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled source load: %v", err)
	}
}

func TestSourcesAndOverrides(t *testing.T) {
	cfg, err := config.Load(context.Background(), "127.0.0.1:9191", source(`{"listen_addr":"127.0.0.1:1111","shutdown_seconds":5}`), source(`{"shutdown_seconds":7}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:9191" || cfg.ShutdownSeconds != 7 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestRejectInvalidSources(t *testing.T) {
	for _, src := range []config.Source{source(`{"unknown":1}`), source(`{} {}`), source(`{"shutdown_seconds":0}`), badSource{}} {
		if _, err := config.Load(context.Background(), "", src); err == nil {
			t.Fatalf("expected invalid config: %T", src)
		}
	}
}

func TestConfigurationRequiresUnambiguousJSON(t *testing.T) {
	secret := "postgres://private-secret"
	for _, tc := range []struct{ name, value string }{
		{"duplicate top-level field", `{"postgres":[],"postgres":[]}`},
		{"duplicate nested field", `{"postgres":[{"name":"main","dsn":"` + secret + `","dsn":"other"}]}`},
		{"case alias", `{"postgres":[],"Postgres":[]}`},
		{"null root", `null`},
		{"null array", `{"postgres":null}`},
		{"null nested field", `{"postgres":[{"name":"main","dsn":null}]}`},
		{"array root", `[]`},
		{"trailing object", `{} {}`},
		{"invalid utf8", string([]byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'})},
		{"oversize", `{"listen_addr":"` + strings.Repeat("a", 1<<20) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(context.Background(), "", source(tc.value))
			if err == nil {
				t.Fatal("expected configuration to be rejected")
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatal("configuration error exposed a data source secret")
			}
		})
	}
}

func TestConfigurationOverlayReplacesPostgresArray(t *testing.T) {
	cfg, err := config.Load(context.Background(), "", source(`{"postgres":[{"name":"old","dsn":"old-dsn"}],"shutdown_seconds":5}`), source(`{"postgres":[{"name":"main","dsn":"new-dsn","max_connections":3}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Postgres) != 1 || cfg.Postgres[0].Name != "main" || cfg.Postgres[0].DSN != "new-dsn" || cfg.Postgres[0].MaxConnections != 3 || cfg.ShutdownSeconds != 5 {
		t.Fatalf("unexpected overlay: %+v", cfg)
	}
}
