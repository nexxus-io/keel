// This example listens only on loopback and is not a production launcher.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/config/nacos"
	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/foundation/postgres"
	"github.com/nexxus-io/keel/foundation/resource"
	"github.com/nexxus-io/keel/foundation/server"
	"github.com/nexxus-io/keel/platform/accountadmin"
	accounthttp "github.com/nexxus-io/keel/platform/accountadmin/httpapi"
	"github.com/nexxus-io/keel/platform/auditadmin"
	audithttp "github.com/nexxus-io/keel/platform/auditadmin/httpapi"
	"github.com/nexxus-io/keel/platform/authorization"
	authhttp "github.com/nexxus-io/keel/platform/authorization/httpapi"
	"github.com/nexxus-io/keel/platform/identity"
	"github.com/nexxus-io/keel/platform/navigation"
	navhttp "github.com/nexxus-io/keel/platform/navigation/httpapi"
	"github.com/nexxus-io/keel/platform/organizationadmin"
	orghttp "github.com/nexxus-io/keel/platform/organizationadmin/httpapi"
	"github.com/nexxus-io/keel/platform/systemmigrate"
)

func run(ctx context.Context, args []string) error {
	if len(args) != 1 || (args[0] != "migrate" && args[0] != "bootstrap" && args[0] != "serve") {
		return errors.New("use migrate, bootstrap or serve")
	}
	var sources []config.Source
	if path := os.Getenv("EXAMPLE_CONFIG_FILE"); path != "" {
		sources = append(sources, config.File{Path: path})
	}
	hostname := os.Getenv("EXAMPLE_NACOS_HOST")
	if hostname == "" && os.Getenv("EXAMPLE_NACOS_DATA_ID") != "" {
		return errors.New("Nacos host is required")
	}
	if hostname != "" {
		port := uint64(8848)
		if value := os.Getenv("EXAMPLE_NACOS_PORT"); value != "" {
			parsed, err := strconv.ParseUint(value, 10, 16)
			if err != nil || parsed == 0 {
				return errors.New("invalid Nacos port")
			}
			port = parsed
		}
		var grpcPort uint64
		if value := os.Getenv("EXAMPLE_NACOS_GRPC_PORT"); value != "" {
			parsed, err := strconv.ParseUint(value, 10, 16)
			if err != nil || parsed == 0 {
				return errors.New("invalid Nacos gRPC port")
			}
			grpcPort = parsed
		}
		group := os.Getenv("EXAMPLE_NACOS_GROUP")
		if group == "" {
			group = "DEFAULT_GROUP"
		}
		scheme := os.Getenv("EXAMPLE_NACOS_SCHEME")
		if scheme == "" {
			scheme = "https"
		}
		sources = append(sources, nacos.Source{Host: hostname, Port: port, GrpcPort: grpcPort, Scheme: scheme,
			Namespace: os.Getenv("EXAMPLE_NACOS_NAMESPACE"), Group: group, DataID: os.Getenv("EXAMPLE_NACOS_DATA_ID"),
			Username: os.Getenv("EXAMPLE_NACOS_USERNAME"), Password: os.Getenv("EXAMPLE_NACOS_PASSWORD"),
			CacheDir: os.Getenv("EXAMPLE_NACOS_CACHE_DIR"), CAFile: os.Getenv("EXAMPLE_NACOS_CA_FILE"),
			CertFile: os.Getenv("EXAMPLE_NACOS_CERT_FILE"), KeyFile: os.Getenv("EXAMPLE_NACOS_KEY_FILE")})
	}
	system := config.Declare("system", config.Defaults, config.ValidateSettings, sources...)
	snapshot, err := config.LoadDocuments(ctx, system)
	if err != nil {
		return err
	}
	settings, err := system.Read(snapshot)
	if err != nil {
		return err
	}
	// Select only the pools required by active modules before creating any client.
	selected, err := postgres.Select(settings.Postgres, "main")
	if err != nil {
		return err
	}
	binding := resource.Declare("postgres", func(ctx context.Context) (*postgres.Pools, error) { return postgres.Open(ctx, selected) }, nil, func(_ context.Context, p *postgres.Pools) error { p.Close(); return nil })
	resources, err := resource.Open(ctx, context.Background(), binding)
	if err != nil {
		return err
	}
	defer resources.Close(context.Background())
	pools, err := binding.Read(resources)
	if err != nil {
		return err
	}
	pool, err := pools.Get("main")
	if err != nil {
		return err
	}
	switch args[0] {
	case "migrate":
		return systemmigrate.Apply(ctx, pool)
	case "bootstrap":
		return identity.BootstrapAdmin(ctx, pool, os.Stdin)
	}
	keyFile, err := os.Open(os.Getenv("EXAMPLE_JWT_KEY_FILE"))
	if err != nil {
		return errors.New("cannot open private JWT key file")
	}
	defer keyFile.Close()
	info, err := keyFile.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() < 32 || info.Size() > 4096 {
		return errors.New("JWT key file must be private and contain 32–4096 bytes")
	}
	key := make([]byte, info.Size())
	if _, err := io.ReadFull(keyFile, key); err != nil {
		return errors.New("cannot read JWT key")
	}
	ids, err := identity.New(pool, identity.Options{JWTKey: key, Issuer: "keel-example", Audience: "workbench", AccessLifetime: 10 * time.Minute, RefreshLifetime: 7 * 24 * time.Hour, SecureCookie: false})
	if err != nil {
		return err
	}
	plan, err := authorization.NewPermissionPlan(nil)
	if err != nil {
		return err
	}
	auth, err := authorization.NewModule(pool, ids, plan.Definitions())
	if err != nil {
		return err
	}
	accounts, err := accountadmin.New(ids, auth)
	if err != nil {
		return err
	}
	accountAPI, err := accounthttp.New(ids, accounts)
	if err != nil {
		return err
	}
	orgs, err := organizationadmin.New(ids, auth)
	if err != nil {
		return err
	}
	orgAPI, err := orghttp.New(ids, orgs)
	if err != nil {
		return err
	}
	rolesAPI, err := authhttp.New(ids, auth)
	if err != nil {
		return err
	}
	audits, err := auditadmin.New(ids, auth)
	if err != nil {
		return err
	}
	auditAPI, err := audithttp.New(ids, audits)
	if err != nil {
		return err
	}
	modules := []module.Module{ids.Module(), auth, accounts, accountAPI, orgs, orgAPI, rolesAPI, audits, auditAPI}
	nav, err := navigation.NewFromModules(pool, ids, auth, modules)
	if err != nil {
		return err
	}
	navAPI, err := navhttp.New(ids, nav)
	if err != nil {
		return err
	}
	modules = append(modules, nav, navAPI)
	if err := plan.ValidateAssembly(auth, modules); err != nil {
		return err
	}
	h, err := host.NewStrict(modules...)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:18082")
	if err != nil {
		return err
	}
	return server.Serve(ctx, listener, h, server.Options{})
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
