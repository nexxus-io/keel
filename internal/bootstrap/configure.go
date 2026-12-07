package bootstrap

import (
	"context"
	"errors"

	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/postgres"
)

// loadAndOpen is the only startup path to data sources. All configured
// sources (including Nacos) must finish and validate before any pool is opened.
func loadAndOpen(ctx context.Context, listenOverride, mainDSNOverride string, sources []config.Source, open func(context.Context, []postgres.Config) (*postgres.Pools, error)) (config.Settings, *postgres.Pools, error) {
	if open == nil {
		return config.Settings{}, nil, errors.New("data source initializer is required")
	}
	cfg, err := config.Load(ctx, listenOverride, sources...)
	if err != nil {
		return config.Settings{}, nil, err
	}
	if mainDSNOverride != "" {
		found := false
		for i := range cfg.Postgres {
			if cfg.Postgres[i].Name == "main" {
				cfg.Postgres[i].DSN = mainDSNOverride
				found = true
			}
		}
		if !found {
			cfg.Postgres = append(cfg.Postgres, postgres.Config{Name: "main", DSN: mainDSNOverride})
		}
	}
	if err := ctx.Err(); err != nil {
		return config.Settings{}, nil, err
	}
	pools, err := open(ctx, cfg.Postgres)
	if err != nil {
		if pools != nil {
			pools.Close()
		}
		return config.Settings{}, nil, err
	}
	if pools == nil {
		return config.Settings{}, nil, errors.New("data source initializer returned no pool registry")
	}
	if err := ctx.Err(); err != nil {
		pools.Close()
		return config.Settings{}, nil, err
	}
	return cfg, pools, nil
}
