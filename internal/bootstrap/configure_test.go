package bootstrap

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nexxus-io/keel/foundation/config"
	"github.com/nexxus-io/keel/foundation/postgres"
)

type sourceFunc func(context.Context) ([]byte, error)

func (f sourceFunc) Load(ctx context.Context) ([]byte, error) { return f(ctx) }

func TestRemoteConfigCompletesBeforeOpeningDataSources(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	var mu sync.Mutex
	opened := false
	source := sourceFunc(func(ctx context.Context) ([]byte, error) {
		close(started)
		select {
		case <-release:
			return []byte(`{"postgres":[{"name":"main","dsn":"postgres://remote/db"}]}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	open := func(_ context.Context, sources []postgres.Config) (*postgres.Pools, error) {
		mu.Lock()
		opened = true
		mu.Unlock()
		if len(sources) != 1 || sources[0].DSN != "postgres://remote/db" {
			t.Errorf("remote data source was not applied")
		}
		return &postgres.Pools{}, nil
	}
	done := make(chan error, 1)
	go func() {
		local := sourceFunc(func(context.Context) ([]byte, error) {
			return []byte(`{"postgres":[{"name":"main","dsn":"postgres://local/db"}]}`), nil
		})
		_, _, err := loadAndOpen(context.Background(), "", "", []config.Source{local, source}, open)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("remote source did not start")
	}
	mu.Lock()
	prematurelyOpened := opened
	mu.Unlock()
	if prematurelyOpened {
		t.Fatal("data sources opened before remote config completed")
	}
	unblock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !opened {
		t.Fatal("data sources were not opened")
	}
}

func TestRemoteFailureNeverOpensDataSources(t *testing.T) {
	for _, source := range []config.Source{
		sourceFunc(func(context.Context) ([]byte, error) { return nil, errors.New("unavailable") }),
		sourceFunc(func(context.Context) ([]byte, error) { return []byte(`{"unknown":true}`), nil }),
		sourceFunc(func(context.Context) ([]byte, error) {
			return []byte(`{"postgres":[{"name":"main","dsn":"private-value","dsn":"ambiguous"}]}`), nil
		}),
		sourceFunc(func(context.Context) ([]byte, error) { return []byte(`{"postgres":null}`), nil }),
	} {
		called := false
		local := sourceFunc(func(context.Context) ([]byte, error) {
			return []byte(`{"postgres":[{"name":"main","dsn":"local-value"}]}`), nil
		})
		_, _, err := loadAndOpen(context.Background(), "", "explicit-override", []config.Source{local, source}, func(context.Context, []postgres.Config) (*postgres.Pools, error) {
			called = true
			return &postgres.Pools{}, nil
		})
		if err == nil || called {
			t.Fatalf("failed remote config must prevent data source initialization")
		}
		if strings.Contains(err.Error(), "private-value") {
			t.Fatal("config error exposed the data source value")
		}
	}
}

func TestMainDataSourceOverrideIsExplicit(t *testing.T) {
	source := sourceFunc(func(context.Context) ([]byte, error) {
		return []byte(`{"postgres":[{"name":"main","dsn":"postgres://remote/db"},{"name":"reporting","dsn":"postgres://remote/report"}]}`), nil
	})
	_, pools, err := loadAndOpen(context.Background(), "", "postgres://local/override", []config.Source{source}, func(_ context.Context, sources []postgres.Config) (*postgres.Pools, error) {
		if len(sources) != 2 || !strings.Contains(sources[0].DSN, "local/override") || !strings.Contains(sources[1].DSN, "remote/report") {
			t.Error("override changed an unexpected data source")
		}
		return &postgres.Pools{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pools.Close()
}

func TestCancellationDuringPoolInitializationFailsStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, pools, err := loadAndOpen(ctx, "", "", nil, func(context.Context, []postgres.Config) (*postgres.Pools, error) {
		cancel()
		return &postgres.Pools{}, nil
	})
	if !errors.Is(err, context.Canceled) || pools != nil {
		t.Fatalf("cancelled initialization returned pools=%v error=%v", pools != nil, err)
	}
}
