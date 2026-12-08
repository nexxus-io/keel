package nacos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"github.com/nexxus-io/keel/foundation/config"
)

type fakeClient struct {
	body   string
	err    error
	closed bool
	got    vo.ConfigParam
}

func (f *fakeClient) GetConfig(param vo.ConfigParam) (string, error) {
	f.got = param
	return f.body, f.err
}
func (f *fakeClient) CloseClient() { f.closed = true }

func TestLoadSnapshotAndClose(t *testing.T) {
	fake := &fakeClient{body: `{"listen_addr":"127.0.0.1:8081"}`}
	var startupDir string
	cacheRoot := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(filepath.Join(cacheRoot, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheRoot, "cache", "old-config"), []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	source := Source{Host: "nacos.internal", Port: 8848, Scheme: "https", Group: "test", DataID: "app.json", CacheDir: cacheRoot, newClient: func(param vo.NacosClientParam) (client, error) {
		if !param.ClientConfig.TLSCfg.Enable || param.ClientConfig.TLSCfg.TrustAll {
			t.Fatal("TLS verification not enabled")
		}
		if !param.ClientConfig.DisableUseSnapShot || !param.ClientConfig.NotLoadCacheAtStart {
			t.Fatal("SDK snapshot fallback is not disabled")
		}
		startupDir = filepath.Dir(param.ClientConfig.CacheDir)
		if filepath.Dir(startupDir) != cacheRoot || filepath.Dir(param.ClientConfig.LogDir) != startupDir || !strings.HasPrefix(filepath.Base(startupDir), "startup-") {
			t.Fatal("startup cache and logs must use an isolated directory")
		}
		entries, err := os.ReadDir(startupDir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("startup cache was not empty: %v", err)
		}
		return fake, nil
	}}
	data, err := source.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != fake.body || !fake.closed || fake.got.DataId != "app.json" || fake.got.Group != "test" {
		t.Fatal("unexpected Nacos request or cleanup")
	}
	if _, err := os.Stat(startupDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("startup cache was not cleaned up: %v", err)
	}
}

func TestFailureDoesNotFallBack(t *testing.T) {
	fake := &fakeClient{err: errors.New("unavailable")}
	source := Source{Host: "nacos.internal", Port: 8848, Scheme: "https", Group: "test", DataID: "app.json", CacheDir: filepath.Join(t.TempDir(), "private"), newClient: func(vo.NacosClientParam) (client, error) { return fake, nil }}
	if _, err := source.Load(context.Background()); err == nil {
		t.Fatal("unavailable Nacos accepted")
	}
	if !fake.closed {
		t.Fatal("Nacos client was not closed")
	}
}

func TestSnapshotMustPassConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"valid snapshot", `{"postgres":[{"name":"main","dsn":"postgres://example/db"}]}`, true},
		{"ambiguous snapshot", `{"postgres":[{"name":"main","dsn":"postgres://example/db","dsn":"other"}]}`, false},
		{"null snapshot", `{"postgres":null}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{body: tc.body}
			source := Source{Host: "nacos.internal", Port: 8848, Scheme: "https", Group: "test", DataID: "app.json", CacheDir: filepath.Join(t.TempDir(), "private"), newClient: func(vo.NacosClientParam) (client, error) { return fake, nil }}
			_, err := config.Load(context.Background(), "", source)
			if (err == nil) != tc.valid || !fake.closed {
				t.Fatalf("valid=%v error=%v client_closed=%v", tc.valid, err, fake.closed)
			}
		})
	}
}

func TestExplicitGRPCPortAndDefaultBounds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		port, grpc uint64
		wantError  bool
	}{
		{"default", 8848, 0, false},
		{"explicit", 65000, 45678, false},
		{"default overflow", 64536, 0, true},
		{"explicit overflow", 8848, 65536, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			source := Source{Host: "nacos.internal", Port: tc.port, GrpcPort: tc.grpc, Scheme: "http", Group: "test", DataID: "app.json", CacheDir: filepath.Join(t.TempDir(), "private"), newClient: func(param vo.NacosClientParam) (client, error) {
				called = true
				if len(param.ServerConfigs) != 1 || param.ServerConfigs[0].Port != tc.port || param.ServerConfigs[0].GrpcPort != tc.grpc {
					t.Error("incorrect Nacos server ports")
				}
				return &fakeClient{body: `{}`}, nil
			}}
			_, err := source.Load(context.Background())
			if (err != nil) != tc.wantError || called == tc.wantError {
				t.Fatalf("error=%v factory called=%v", err, called)
			}
		})
	}
}

func TestSharedStartupSessionFetchesOnlyDeclaredDocuments(t *testing.T) {
	fake := &fakeClient{body: `{}`}
	opened := 0
	s := Source{Host: "nacos.internal", Port: 8848, Scheme: "https", CacheDir: filepath.Join(t.TempDir(), "private"), newClient: func(vo.NacosClientParam) (client, error) { opened++; return fake, nil }}
	session, err := s.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	a, b := session.Document("SYSTEM", "app.json"), session.Document("MODULE", "cmdb.json")
	if _, err = a.Load(context.Background()); err != nil || fake.got.DataId != "app.json" {
		t.Fatal(err)
	}
	if _, err = b.Load(context.Background()); err != nil || fake.got.DataId != "cmdb.json" || opened != 1 {
		t.Fatal("client not reused")
	}
	session.Close()
	session.Close()
	if !fake.closed {
		t.Fatal("client not closed")
	}
	if _, err = b.Load(context.Background()); err == nil {
		t.Fatal("closed session accepted")
	}
}
