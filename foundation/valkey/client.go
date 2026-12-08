// Package valkey provides explicitly configured, owned Valkey connections.
package valkey

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"strings"
	"time"

	client "github.com/valkey-io/valkey-go"
)

// Config describes a standalone Valkey endpoint and its selected logical DB.
// Passwords and connection details must not be included in application logs.
type Config struct {
	Address       string
	Username      string
	Password      string
	Database      int
	TLS           bool
	TLSServerName string
	TLSCAFile     string
	DialTimeout   time.Duration
	IOTimeout     time.Duration
}

// Open connects to one standalone instance and verifies the selected database.
// Client-side caching and transparent command retries are disabled so callers
// can implement revocation and non-idempotent token rotation explicitly.
func Open(ctx context.Context, cfg Config) (client.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(cfg.Address)
	if err != nil || strings.TrimSpace(host) == "" || port == "" || cfg.Database < 0 || cfg.DialTimeout < 0 || cfg.IOTimeout < 0 {
		return nil, errors.New("invalid Valkey configuration")
	}
	if !cfg.TLS && (cfg.TLSServerName != "" || cfg.TLSCAFile != "") {
		return nil, errors.New("Valkey TLS settings require TLS")
	}
	dialTimeout, ioTimeout := cfg.DialTimeout, cfg.IOTimeout
	if dialTimeout == 0 {
		dialTimeout = 5 * time.Second
	}
	if ioTimeout == 0 {
		ioTimeout = 5 * time.Second
	}
	var tlsConfig *tls.Config
	if cfg.TLS {
		serverName := cfg.TLSServerName
		if serverName == "" {
			serverName = host
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
		if cfg.TLSCAFile != "" {
			pem, err := os.ReadFile(cfg.TLSCAFile)
			if err != nil {
				return nil, errors.New("cannot read Valkey CA file")
			}
			roots, err := x509.SystemCertPool()
			if err != nil || roots == nil {
				roots = x509.NewCertPool()
			}
			if !roots.AppendCertsFromPEM(pem) {
				return nil, errors.New("invalid Valkey CA file")
			}
			tlsConfig.RootCAs = roots
		}
	}
	c, err := client.NewClient(client.ClientOption{
		InitAddress: []string{cfg.Address}, Username: cfg.Username, Password: cfg.Password,
		SelectDB: cfg.Database, TLSConfig: tlsConfig, Dialer: net.Dialer{Timeout: dialTimeout},
		ConnWriteTimeout: ioTimeout, ForceSingleClient: true, DisableCache: true, DisableRetry: true,
	})
	if err != nil {
		return nil, errors.New("cannot initialize Valkey client")
	}
	if err := ctx.Err(); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.Do(ctx, c.B().Ping().Build()).Error(); err != nil {
		c.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("cannot connect to Valkey")
	}
	return c, nil
}
