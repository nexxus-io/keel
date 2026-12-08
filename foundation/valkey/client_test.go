package valkey_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nexxus-io/keel/foundation/valkey"
)

func TestRejectInvalidConfig(t *testing.T) {
	for _, cfg := range []valkey.Config{
		{}, {Address: "localhost:6379", Database: -1},
		{Address: "localhost:6379", TLSServerName: "cache.test"},
		{Address: "localhost:6379", DialTimeout: -time.Second},
	} {
		if c, err := valkey.Open(context.Background(), cfg); err == nil {
			c.Close()
			t.Fatal("invalid Valkey config accepted")
		}
	}
}

func TestRejectInvalidCAAndCancelledContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.pem")
	if err := os.WriteFile(path, []byte("invalid certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	if c, err := valkey.Open(context.Background(), valkey.Config{Address: "127.0.0.1:1", TLS: true, TLSCAFile: path}); err == nil {
		c.Close()
		t.Fatal("invalid CA accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if c, err := valkey.Open(ctx, valkey.Config{Address: "127.0.0.1:1"}); !errors.Is(err, context.Canceled) {
		if c != nil {
			c.Close()
		}
		t.Fatalf("cancelled initialization: %v", err)
	}
}

func TestSelectedLogicalDatabase(t *testing.T) {
	addr := os.Getenv("KEEL_TEST_VALKEY_ADDR")
	if addr == "" {
		t.Skip("set KEEL_TEST_VALKEY_ADDR to a dedicated local Valkey test instance")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("test Valkey must use a loopback IP")
	}
	ctx := context.Background()
	first, err := valkey.Open(ctx, valkey.Config{Address: addr, Database: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Close)
	second, err := valkey.Open(ctx, valkey.Config{Address: addr, Database: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Close)
	key := "keel:test:db-selection:" + time.Now().UTC().Format("20060102150405.000000000")
	t.Cleanup(func() {
		if err := first.Do(ctx, first.B().Del().Key(key).Build()).Error(); err != nil {
			t.Errorf("clean up test key: %v", err)
		}
	})
	if err := first.Do(ctx, first.B().Set().Key(key).Value("test").ExSeconds(30).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if n, err := second.Do(ctx, second.B().Exists().Key(key).Build()).AsInt64(); err != nil || n != 0 {
		t.Fatal("logical databases were not isolated", err)
	}
}
