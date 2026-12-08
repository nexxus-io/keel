package main

import (
	"context"
	"errors"
	"net"

	"example.invalid/keel-consumer-example/internal/examplemodule"
	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/module"
)

// assemble is the only place deciding which configuration documents and
// modules to load. The module itself never receives a configuration client.
func assemble(ctx context.Context, enabled bool, systemFile, moduleFile string) (config.Settings, []module.Module, error) {
	var systemSources, moduleSources []config.Source
	if systemFile != "" {
		systemSources = append(systemSources, config.File{Path: systemFile})
	}
	system := config.Declare("system", func() config.Settings { v := config.Defaults(); v.ListenAddr = "127.0.0.1:18081"; return v }, func(v config.Settings) error {
		if err := config.ValidateSettings(v); err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(v.ListenAddr)
		if host != "127.0.0.1" || len(v.Postgres) != 0 {
			return errors.New("example requires loopback and no database")
		}
		return nil
	}, systemSources...)
	declarations := []config.Declaration{system}
	var example *config.Document[examplemodule.Settings]
	if enabled {
		if moduleFile != "" {
			moduleSources = append(moduleSources, config.File{Path: moduleFile})
		}
		example = config.Declare("example", examplemodule.Defaults, examplemodule.Validate, moduleSources...)
		declarations = append(declarations, example)
	}
	snapshot, err := config.LoadDocuments(ctx, declarations...)
	if err != nil {
		return config.Settings{}, nil, err
	}
	cfg, err := system.Read(snapshot)
	if err != nil {
		return config.Settings{}, nil, err
	}
	var modules []module.Module
	if enabled {
		c, err := example.Read(snapshot)
		if err != nil {
			return config.Settings{}, nil, err
		}
		modules = append(modules, examplemodule.New(c))
	}
	return cfg, modules, nil
}
