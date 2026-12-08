// Package config loads a validated startup snapshot from ordered sources.
package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/nexxus-io/keel/foundation/internal/strictjson"
	"github.com/nexxus-io/keel/foundation/postgres"
)

type Settings struct {
	ListenAddr      string            `json:"listen_addr"`
	ShutdownSeconds int               `json:"shutdown_seconds"`
	Postgres        []postgres.Config `json:"postgres"`
}

// Source supplies a JSON configuration overlay. Later sources take precedence.
type Source interface {
	Load(context.Context) ([]byte, error)
}

type File struct{ Path string }

func (f File) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(f.Path)
	if err != nil {
		return nil, errors.New("cannot open configuration file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return nil, errors.New("cannot read configuration file or file too large")
	}
	return data, nil
}

// Load overlays defaults, then sources, then the explicitly supplied address.
// A source replaces the complete postgres array if it sets that property.
func Load(ctx context.Context, addressOverride string, sources ...Source) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	cfg := Defaults()
	cfg.Postgres = nil
	for index, source := range sources {
		if source == nil {
			return Settings{}, fmt.Errorf("config source %d is nil", index)
		}
		data, err := source.Load(ctx)
		if err != nil {
			return Settings{}, fmt.Errorf("config source %d failed: %w", index, err)
		}
		if err := ctx.Err(); err != nil {
			return Settings{}, err
		}
		trimmed := bytes.TrimSpace(data)
		if len(data) > 1<<20 || len(trimmed) == 0 || trimmed[0] != '{' || strictjson.Validate(data) != nil {
			return Settings{}, fmt.Errorf("config source %d is invalid JSON or violates configuration syntax", index)
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cfg); err != nil {
			return Settings{}, fmt.Errorf("config source %d is invalid JSON or has unknown fields", index)
		}
		if decoder.Decode(new(any)) != io.EOF {
			return Settings{}, fmt.Errorf("config source %d contains trailing data", index)
		}
	}
	if addressOverride != "" {
		cfg.ListenAddr = addressOverride
	}
	if err := ValidateSettings(cfg); err != nil {
		return Settings{}, err
	}
	return cfg, nil
}

// Defaults supplies the standard host configuration for typed documents.
func Defaults() Settings {
	return Settings{ListenAddr: "127.0.0.1:8080", ShutdownSeconds: 15, Postgres: []postgres.Config{}}
}

// ValidateSettings checks host settings without initializing any connection.
func ValidateSettings(cfg Settings) error {
	if _, _, err := net.SplitHostPort(cfg.ListenAddr); err != nil {
		return errors.New("invalid listen address")
	}
	if cfg.ShutdownSeconds < 1 || cfg.ShutdownSeconds > 300 {
		return errors.New("shutdown_seconds must be between 1 and 300")
	}
	return nil
}
