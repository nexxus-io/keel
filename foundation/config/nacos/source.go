// Package nacos adapts Nacos configuration to a startup configuration source.
package nacos

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/config"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
	if s.Group == "" || s.DataID == "" {
		return nil, errors.New("invalid Nacos group or data ID")
	}
	session, err := s.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.Document(s.Group, s.DataID).Load(ctx)
}

// Session is one startup-only client shared by the composition root for
// multiple declared documents in a single namespace. Close releases SDK
// resources and deletes the isolated cache. It does not implement hot reload.
type Session struct {
	mu         sync.Mutex
	client     client
	startupDir string
	closed     bool
}

// Open initializes a Nacos connection without requesting a document. Group
// and DataID on Source are ignored here; choose them in Document.
func (s Source) Open(ctx context.Context) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(s.Host) == "" || s.Port < 1 || s.Port > 65535 {
		return nil, errors.New("invalid Nacos host or port")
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
	if err != nil || client == nil {
		os.RemoveAll(startupDir)
		return nil, errors.New("cannot initialize Nacos client")
	}
	session := &Session{client: client, startupDir: startupDir}
	if err := ctx.Err(); err != nil {
		session.Close()
		return nil, err
	}
	return session, nil
}

type document struct {
	session       *Session
	group, dataID string
}

// Document returns a configuration source without making a remote request.
func (s *Session) Document(group, dataID string) config.Source { return document{s, group, dataID} }
func (d document) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.session == nil || strings.TrimSpace(d.group) == "" || strings.TrimSpace(d.dataID) == "" {
		return nil, errors.New("invalid Nacos document")
	}
	s := d.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.client == nil {
		return nil, errors.New("Nacos startup session closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err := s.client.GetConfig(vo.ConfigParam{DataId: d.dataID, Group: d.group})
	if err != nil || strings.TrimSpace(value) == "" || len(value) > 1<<20 {
		return nil, errors.New("cannot load Nacos configuration")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []byte(value), nil
}
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.client != nil {
		s.client.CloseClient()
	}
	if s.startupDir != "" {
		os.RemoveAll(s.startupDir)
	}
}
