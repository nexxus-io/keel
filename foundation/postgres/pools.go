// Package postgres initializes explicitly configured PostgreSQL data sources.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var validName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Config contains connection information and limits for one data source.
// Never log DSN: it can contain credentials.
type Config struct {
	Name           string `json:"name"`
	DSN            string `json:"dsn"`
	MaxConnections int32  `json:"max_connections"`
}

type Pools struct {
	byName map[string]*pgxpool.Pool
	once   sync.Once
}

// Open validates the entire configuration and pings each configured pool.
// Failure closes all pools already opened; no failed dependency is hidden.
func Open(ctx context.Context, sources []Config) (*Pools, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	configs := append([]Config(nil), sources...)
	sort.Slice(configs, func(i, j int) bool { return configs[i].Name < configs[j].Name })
	parsed := make(map[string]*pgxpool.Config, len(configs))
	for _, source := range configs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validName.MatchString(source.Name) {
			return nil, errors.New("invalid PostgreSQL source name")
		}
		if _, ok := parsed[source.Name]; ok {
			return nil, fmt.Errorf("duplicate PostgreSQL source %q", source.Name)
		}
		if source.DSN == "" || source.MaxConnections < 0 {
			return nil, fmt.Errorf("invalid PostgreSQL source %q", source.Name)
		}
		cfg, err := pgxpool.ParseConfig(source.DSN)
		if err != nil {
			return nil, fmt.Errorf("invalid PostgreSQL configuration for %q", source.Name)
		}
		if source.MaxConnections > 0 {
			cfg.MaxConns = source.MaxConnections
		}
		parsed[source.Name] = cfg
	}
	p := &Pools{byName: make(map[string]*pgxpool.Pool, len(configs))}
	for _, source := range configs {
		if err := ctx.Err(); err != nil {
			p.Close()
			return nil, err
		}
		pool, err := pgxpool.NewWithConfig(ctx, parsed[source.Name])
		if err != nil {
			p.Close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("cannot initialize PostgreSQL source %q", source.Name)
		}
		p.byName[source.Name] = pool
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err != nil {
			p.Close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("cannot connect to PostgreSQL source %q", source.Name)
		}
	}
	if err := ctx.Err(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Get retrieves a configured pool. Callers must not close individual pools.
func (p *Pools) Get(name string) (*pgxpool.Pool, error) {
	if p == nil {
		return nil, errors.New("PostgreSQL pools not initialized")
	}
	pool, ok := p.byName[name]
	if !ok {
		return nil, fmt.Errorf("PostgreSQL source %q not configured", name)
	}
	return pool, nil
}

// Close closes all pools. Pool names remain available but cannot be reused.
func (p *Pools) Close() {
	if p == nil {
		return
	}
	p.once.Do(func() {
		for _, pool := range p.byName {
			pool.Close()
		}
	})
}
