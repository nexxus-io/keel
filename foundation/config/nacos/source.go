// Package nacos adapts Nacos configuration to a startup configuration source.
package nacos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

type Source struct {
	Host      string
	Port      uint64
	GrpcPort  uint64
	Scheme    string
	Namespace string
	Group     string
	DataID    string
	Username  string
	Password  string
	CacheDir  string
	CAFile    string
	CertFile  string
	KeyFile   string
	newClient func(vo.NacosClientParam) (client, error)
}

type client interface {
	GetConfig(vo.ConfigParam) (string, error)
	CloseClient()
}

// Load fetches a configuration snapshot. The SDK method has no context
// parameter; it uses its own request timeout and cannot be interrupted by ctx
// until the SDK call returns.
func (s Source) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.Host) == "" || s.Port < 1 || s.Port > 65535 || s.Group == "" || s.DataID == "" {
		return nil, errors.New("invalid Nacos host, port, group or data ID")
	}
	if s.GrpcPort > 65535 || (s.GrpcPort == 0 && s.Port > 64535) {
		return nil, errors.New("invalid Nacos gRPC port")
	}
	if s.Scheme != "http" && s.Scheme != "https" {
		return nil, errors.New("invalid Nacos scheme")
	}
	if (s.CertFile == "") != (s.KeyFile == "") {
		return nil, errors.New("Nacos client certificate and key must be supplied together")
	}
	if s.Scheme == "http" && (s.CAFile != "" || s.CertFile != "") {
		return nil, errors.New("Nacos TLS certificates require https")
	}
	if s.CacheDir == "" {
		return nil, errors.New("Nacos private cache directory is required")
	}
	if err := os.MkdirAll(s.CacheDir, 0700); err != nil {
		return nil, errors.New("cannot initialize Nacos cache")
	}
	info, err := os.Stat(s.CacheDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Nacos cache directory must be private")
	}
	// The SDK checks failover files before contacting the server even with
	// snapshots disabled. An isolated, initially empty directory prevents a
	// previous invocation's failover files from silently replacing Nacos.
	startupDir, err := os.MkdirTemp(s.CacheDir, "startup-")
	if err != nil {
		return nil, errors.New("cannot initialize Nacos startup cache")
	}
	defer os.RemoveAll(startupDir)
	cc := constant.NewClientConfig(
		constant.WithNamespaceId(s.Namespace),
		constant.WithUsername(s.Username),
		constant.WithPassword(s.Password),
		constant.WithTimeoutMs(5000),
		constant.WithNotLoadCacheAtStart(true),
		constant.WithDisableUseSnapShot(true),
		constant.WithCacheDir(filepath.Join(startupDir, "cache")),
		constant.WithLogDir(filepath.Join(startupDir, "log")),
		constant.WithLogLevel("error"),
		constant.WithTLS(constant.TLSConfig{Appointed: true, Enable: s.Scheme == "https", CaFile: s.CAFile, CertFile: s.CertFile, KeyFile: s.KeyFile}),
	)
	sc := constant.NewServerConfig(s.Host, s.Port, constant.WithScheme(s.Scheme), constant.WithContextPath("/nacos"), constant.WithGrpcPort(s.GrpcPort))
	factory := s.newClient
	if factory == nil {
		factory = func(param vo.NacosClientParam) (client, error) { return clients.NewConfigClient(param) }
	}
	client, err := factory(vo.NacosClientParam{ClientConfig: cc, ServerConfigs: []constant.ServerConfig{*sc}})
	if err != nil {
		return nil, errors.New("cannot initialize Nacos client")
	}
	defer client.CloseClient()
	value, err := client.GetConfig(vo.ConfigParam{DataId: s.DataID, Group: s.Group})
	if err != nil || strings.TrimSpace(value) == "" || len(value) > 1<<20 {
		return nil, errors.New("cannot load Nacos configuration")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}
