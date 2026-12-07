package server_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/foundation/server"
)

func TestServeAndShutdown(t *testing.T) {
	h, err := host.New()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, ln, h, server.Options{ShutdownTimeout: time.Second}) }()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, requestErr := client.Get("http://" + ln.Addr().String() + "/health/ready")
		if requestErr == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not become ready: %v", requestErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

type slowModule struct {
	entered chan struct{}
	release chan struct{}
	stopped chan struct{}
}

func (*slowModule) Name() string                 { return "slow" }
func (*slowModule) HTTPPrefix() string           { return "/slow" }
func (*slowModule) Requires() []string           { return nil }
func (*slowModule) Start(context.Context) error  { return nil }
func (m *slowModule) Stop(context.Context) error { close(m.stopped); return nil }
func (m *slowModule) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "", func(c *gin.Context) { close(m.entered); <-m.release; c.Status(http.StatusNoContent) })
}

func TestShutdownDrainsBeforeStoppingModules(t *testing.T) {
	m := &slowModule{entered: make(chan struct{}), release: make(chan struct{}), stopped: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(m.release) }) }
	t.Cleanup(release)
	h, err := host.New(m)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, ln, h, server.Options{ShutdownTimeout: 3 * time.Second}) }()
	client := &http.Client{Timeout: 5 * time.Second}
	response := make(chan error, 1)
	go func() {
		resp, err := client.Get("http://" + ln.Addr().String() + "/slow")
		if err == nil {
			resp.Body.Close()
		}
		response <- err
	}()
	select {
	case <-m.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach module")
	}
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for {
		w := httptest.NewRecorder()
		h.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
		if w.Code == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("host did not mark itself unready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	rejected := httptest.NewRecorder()
	h.Handler().ServeHTTP(rejected, httptest.NewRequest(http.MethodGet, "/slow", nil))
	if rejected.Code != http.StatusServiceUnavailable {
		t.Fatalf("new request during shutdown: %d", rejected.Code)
	}
	select {
	case <-m.stopped:
		t.Fatal("module stopped before request drained")
	default:
	}
	release()
	select {
	case err := <-response:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request did not finish")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
	select {
	case <-m.stopped:
	default:
		t.Fatal("module did not stop")
	}
}
