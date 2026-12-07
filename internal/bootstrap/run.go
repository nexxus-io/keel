// Package bootstrap is the application composition root.
package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/config/nacos"
	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/foundation/postgres"
	"github.com/nexxus-io/keel/foundation/server"
	"github.com/nexxus-io/keel/platform/accountadmin"
	accounthttp "github.com/nexxus-io/keel/platform/accountadmin/httpapi"
	"github.com/nexxus-io/keel/platform/auditadmin"
	audithttp "github.com/nexxus-io/keel/platform/auditadmin/httpapi"
	"github.com/nexxus-io/keel/platform/authorization"
	"github.com/nexxus-io/keel/platform/authorization/httpapi"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/navigation"
	navhttp "github.com/nexxus-io/keel/platform/navigation/httpapi"
	"github.com/nexxus-io/keel/platform/organizationadmin"
	orghttp "github.com/nexxus-io/keel/platform/organizationadmin/httpapi"
	"github.com/nexxus-io/keel/platform/systemmigrate"
)

func Run() error {
	command, err := parseCommand(os.Args[1:])
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var sources []config.Source
	if path := os.Getenv("KEEL_CONFIG_FILE"); path != "" {
		sources = append(sources, config.File{Path: path})
	}
	if os.Getenv("KEEL_NACOS_HOST") == "" && os.Getenv("KEEL_NACOS_DATA_ID") != "" {
		return errors.New("Nacos data ID is set but host is missing")
	}
	if hostName := os.Getenv("KEEL_NACOS_HOST"); hostName != "" {
		port := uint64(8848)
		if value := os.Getenv("KEEL_NACOS_PORT"); value != "" {
			var err error
			port, err = strconv.ParseUint(value, 10, 16)
			if err != nil || port == 0 {
				return errors.New("invalid Nacos port")
			}
		}
		var grpcPort uint64
		if value := os.Getenv("KEEL_NACOS_GRPC_PORT"); value != "" {
			var err error
			grpcPort, err = strconv.ParseUint(value, 10, 16)
			if err != nil || grpcPort == 0 {
				return errors.New("invalid Nacos gRPC port")
			}
		}
		cache := os.Getenv("KEEL_NACOS_CACHE_DIR")
		if cache == "" {
			dir, err := os.UserCacheDir()
			if err != nil {
				return errors.New("cannot locate Nacos cache directory")
			}
			cache = filepath.Join(dir, "keel", "nacos")
		}
		group := os.Getenv("KEEL_NACOS_GROUP")
		if group == "" {
			group = "DEFAULT_GROUP"
		}
		scheme := os.Getenv("KEEL_NACOS_SCHEME")
		if scheme == "" {
			scheme = "https"
		}
		sources = append(sources, nacos.Source{
			Host: hostName, Port: port, GrpcPort: grpcPort, Scheme: scheme,
			Namespace: os.Getenv("KEEL_NACOS_NAMESPACE"), Group: group,
			DataID:   os.Getenv("KEEL_NACOS_DATA_ID"),
			Username: os.Getenv("KEEL_NACOS_USERNAME"),
			Password: os.Getenv("KEEL_NACOS_PASSWORD"), CacheDir: cache,
			CAFile:   os.Getenv("KEEL_NACOS_CA_FILE"),
			CertFile: os.Getenv("KEEL_NACOS_CERT_FILE"),
			KeyFile:  os.Getenv("KEEL_NACOS_KEY_FILE"),
		})
	}
	cfg, pools, err := loadAndOpen(ctx, os.Getenv("KEEL_LISTEN_ADDR"), os.Getenv("KEEL_POSTGRES_DSN"), sources, postgres.Open)
	if err != nil {
		return err
	}
	defer pools.Close()
	if command == "migrate-identity" || command == "migrate-system" || command == "bootstrap-identity" || command == "prune-identity-sessions" || command == "check-permission-upgrade" {
		pool, err := pools.Get("main")
		if err != nil {
			return err
		}
		if command == "migrate-identity" {
			return identity.MigrateIdentity(ctx, pool)
		}
		if command == "migrate-system" {
			return migrateSystem(ctx, pool)
		}
		if command == "check-permission-upgrade" {
			return checkPermissionUpgrade(ctx, pool, os.Stdout)
		}
		if command == "prune-identity-sessions" {
			cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			count, err := identity.PruneExpiredSessions(cleanupCtx, pool, 500)
			if err != nil {
				return err
			}
			log.Printf("expired identity sessions removed: %d", count)
			return nil
		}
		if err := identity.BootstrapAdmin(ctx, pool, os.Stdin); err != nil {
			return err
		}
		log.Print("initial admin account created; change its password after login")
		return nil
	}
	var modules []module.Module
	identityEnabled := os.Getenv("KEEL_IDENTITY_ENABLED")
	if identityEnabled != "" && identityEnabled != "0" && identityEnabled != "1" {
		return errors.New("KEEL_IDENTITY_ENABLED must be 0 or 1")
	}
	authorizationEnabled := os.Getenv("KEEL_AUTHORIZATION_ENABLED")
	if authorizationEnabled != "" && authorizationEnabled != "0" && authorizationEnabled != "1" {
		return errors.New("KEEL_AUTHORIZATION_ENABLED must be 0 or 1")
	}
	if authorizationEnabled == "1" && identityEnabled != "1" {
		return errors.New("authorization requires identity to be enabled")
	}
	authorizationHTTPEnabled := os.Getenv("KEEL_AUTHORIZATION_HTTP_ENABLED")
	if authorizationHTTPEnabled != "" && authorizationHTTPEnabled != "0" && authorizationHTTPEnabled != "1" {
		return errors.New("KEEL_AUTHORIZATION_HTTP_ENABLED must be 0 or 1")
	}
	if authorizationHTTPEnabled == "1" && authorizationEnabled != "1" {
		return errors.New("authorization HTTP requires authorization to be enabled")
	}
	accountAdminEnabled := os.Getenv("KEEL_ACCOUNT_ADMIN_ENABLED")
	if accountAdminEnabled != "" && accountAdminEnabled != "0" && accountAdminEnabled != "1" {
		return errors.New("KEEL_ACCOUNT_ADMIN_ENABLED must be 0 or 1")
	}
	if accountAdminEnabled == "1" && authorizationEnabled != "1" {
		return errors.New("account administration requires authorization to be enabled")
	}
	accountHTTPEnabled := os.Getenv("KEEL_ACCOUNT_ADMIN_HTTP_ENABLED")
	if accountHTTPEnabled != "" && accountHTTPEnabled != "0" && accountHTTPEnabled != "1" {
		return errors.New("KEEL_ACCOUNT_ADMIN_HTTP_ENABLED must be 0 or 1")
	}
	if accountHTTPEnabled == "1" && accountAdminEnabled != "1" {
		return errors.New("account administration HTTP requires account administration to be enabled")
	}
	organizationAdminEnabled := os.Getenv("KEEL_ORGANIZATION_ADMIN_ENABLED")
	if organizationAdminEnabled != "" && organizationAdminEnabled != "0" && organizationAdminEnabled != "1" {
		return errors.New("KEEL_ORGANIZATION_ADMIN_ENABLED must be 0 or 1")
	}
	if organizationAdminEnabled == "1" && authorizationEnabled != "1" {
		return errors.New("organization administration requires authorization to be enabled")
	}
	organizationHTTPEnabled := os.Getenv("KEEL_ORGANIZATION_ADMIN_HTTP_ENABLED")
	if organizationHTTPEnabled != "" && organizationHTTPEnabled != "0" && organizationHTTPEnabled != "1" {
		return errors.New("KEEL_ORGANIZATION_ADMIN_HTTP_ENABLED must be 0 or 1")
	}
	if organizationHTTPEnabled == "1" && organizationAdminEnabled != "1" {
		return errors.New("organization administration HTTP requires organization administration to be enabled")
	}
	auditAdminEnabled := os.Getenv("KEEL_AUDIT_ADMIN_ENABLED")
	if auditAdminEnabled != "" && auditAdminEnabled != "0" && auditAdminEnabled != "1" {
		return errors.New("KEEL_AUDIT_ADMIN_ENABLED must be 0 or 1")
	}
	if auditAdminEnabled == "1" && authorizationEnabled != "1" {
		return errors.New("audit administration requires authorization to be enabled")
	}
	auditHTTPEnabled := os.Getenv("KEEL_AUDIT_ADMIN_HTTP_ENABLED")
	if auditHTTPEnabled != "" && auditHTTPEnabled != "0" && auditHTTPEnabled != "1" {
		return errors.New("KEEL_AUDIT_ADMIN_HTTP_ENABLED must be 0 or 1")
	}
	if auditHTTPEnabled == "1" && auditAdminEnabled != "1" {
		return errors.New("audit administration HTTP requires audit administration to be enabled")
	}
	navigationEnabled := os.Getenv("KEEL_NAVIGATION_HTTP_ENABLED")
	if navigationEnabled != "" && navigationEnabled != "0" && navigationEnabled != "1" {
		return errors.New("KEEL_NAVIGATION_HTTP_ENABLED must be 0 or 1")
	}
	if navigationEnabled == "1" && authorizationEnabled != "1" {
		return errors.New("navigation HTTP requires authorization to be enabled")
	}
	var identityRuntime *identity.Runtime
	if identityEnabled == "1" {
		pool, err := pools.Get("main")
		if err != nil {
			return err
		}
		key, err := readKeyFile(os.Getenv("KEEL_JWT_KEY_FILE"))
		if err != nil {
			return err
		}
		secureCookie := os.Getenv("KEEL_DEV_HTTP") != "1"
		if !secureCookie && !loopbackAddress(cfg.ListenAddr) {
			return errors.New("development HTTP is limited to a loopback address")
		}
		identityRuntime, err = identity.New(pool, identity.Options{JWTKey: key, Issuer: "keel", Audience: "workbench", AccessLifetime: 10 * time.Minute, RefreshLifetime: 7 * 24 * time.Hour, SecureCookie: secureCookie})
		if err != nil {
			return err
		}
		modules = append(modules, identityRuntime.Module())
	}
	if authorizationEnabled == "1" {
		pool, err := pools.Get("main")
		if err != nil {
			return err
		}
		plan, err := projectPermissionPlan()
		if err != nil {
			return err
		}
		provider, err := authorization.NewModule(pool, identityRuntime, plan.Definitions())
		if err != nil {
			return err
		}
		modules = append(modules, provider)
		if organizationAdminEnabled == "1" {
			organizations, err := organizationadmin.New(identityRuntime, provider)
			if err != nil {
				return err
			}
			modules = append(modules, organizations)
			if organizationHTTPEnabled == "1" {
				adapter, err := orghttp.New(identityRuntime, organizations)
				if err != nil {
					return err
				}
				modules = append(modules, adapter)
			}
		}
		if accountAdminEnabled == "1" {
			accounts, err := accountadmin.New(identityRuntime, provider)
			if err != nil {
				return err
			}
			modules = append(modules, accounts)
			if accountHTTPEnabled == "1" {
				adapter, err := accounthttp.New(identityRuntime, accounts)
				if err != nil {
					return err
				}
				modules = append(modules, adapter)
			}
		}
		if auditAdminEnabled == "1" {
			admin, err := auditadmin.New(identityRuntime, provider)
			if err != nil {
				return err
			}
			modules = append(modules, admin)
			if auditHTTPEnabled == "1" {
				adapter, err := audithttp.New(identityRuntime, admin)
				if err != nil {
					return err
				}
				modules = append(modules, adapter)
			}
		}
		if authorizationHTTPEnabled == "1" {
			adapter, err := httpapi.New(identityRuntime, provider)
			if err != nil {
				return err
			}
			modules = append(modules, adapter)
		}
		if navigationEnabled == "1" {
			nav, err := navigation.NewFromModules(pool, identityRuntime, provider, modules)
			if err != nil {
				return err
			}
			adapter, err := navhttp.New(identityRuntime, nav)
			if err != nil {
				return err
			}
			modules = append(modules, nav, adapter)
		}
		if err := plan.ValidateAssembly(provider, modules); err != nil {
			return err
		}
	}
	if authorizationEnabled != "1" {
		// A declared permission contributor must not run without the provider.
		empty, err := authorization.NewPermissionPlan(nil)
		if err != nil {
			return err
		}
		if err := empty.ValidateModules(modules); err != nil {
			return err
		}
	}
	h, err := host.NewStrict(modules...)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	log.Printf("starting foundation host on %s with %d module(s)", listener.Addr(), len(modules))
	return server.Serve(ctx, listener, h, server.Options{ShutdownTimeout: time.Duration(cfg.ShutdownSeconds) * time.Second})
}

// The standalone base contains only builtin permissions. A consuming project
// must build its own plan including every enabled business contributor.
func projectPermissionPlan() (*authorization.PermissionPlan, error) {
	return authorization.NewPermissionPlan(nil)
}

// checkPermissionUpgrade reports compatibility with the standalone base only.
func checkPermissionUpgrade(ctx context.Context, pool *pgxpool.Pool, output io.Writer) error {
	if output == nil {
		return errors.New("permission report output required")
	}
	plan, err := projectPermissionPlan()
	if err != nil {
		return err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	report, err := authorization.PreviewPermissionUpgrade(checkCtx, pool, plan.Definitions())
	if err != nil {
		return err
	}
	result := struct {
		TargetModules []string `json:"target_modules"`
		authorization.PermissionUpgradeReport
	}{TargetModules: []string{"authorization"}, PermissionUpgradeReport: report}
	if err := json.NewEncoder(output).Encode(result); err != nil {
		return err
	}
	if !report.Compatible {
		return errors.New("permission upgrade has incompatible roles; review report")
	}
	return nil
}

func parseCommand(args []string) (string, error) {
	if len(args) == 0 {
		return "serve", nil
	}
	if len(args) == 1 {
		switch args[0] {
		case "serve", "migrate-identity", "migrate-system", "bootstrap-identity", "prune-identity-sessions", "check-permission-upgrade":
			return args[0], nil
		}
	}
	return "", errors.New("use serve, migrate-identity, migrate-system, bootstrap-identity, prune-identity-sessions, or check-permission-upgrade")
}

// Each context owns its migration transaction. A later failure leaves earlier
// contexts committed; rerunning checks their history and resumes safely.
func migrateSystem(ctx context.Context, pool *pgxpool.Pool) error {
	return systemmigrate.Apply(ctx, pool)
}

func readKeyFile(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("KEEL_JWT_KEY_FILE is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open JWT key file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("JWT key file must be private and regular")
	}
	key, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(key) < 32 || len(key) > 4096 {
		return nil, errors.New("JWT key must contain 32–4096 bytes")
	}
	return key, nil
}

func loopbackAddress(addr string) bool {
	hostName, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if hostName == "localhost" {
		return true
	}
	ip := net.ParseIP(hostName)
	return ip != nil && ip.IsLoopback()
}
