package host_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

type gatedModule struct {
	entered    chan struct{}
	release    chan struct{}
	startCount atomic.Int32
	stopCount  atomic.Int32
}

func (*gatedModule) Name() string       { return "gated" }
func (*gatedModule) HTTPPrefix() string { return "/gated" }
func (*gatedModule) Requires() []string { return nil }
func (m *gatedModule) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "", func(c *gin.Context) { c.Status(http.StatusNoContent) })
}
func (m *gatedModule) Start(ctx context.Context) error {
	m.startCount.Add(1)
	if m.entered != nil {
		close(m.entered)
		select {
		case <-m.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
func (m *gatedModule) Stop(context.Context) error { m.stopCount.Add(1); return nil }

func TestModuleRoutesRespectHostLifecycle(t *testing.T) {
	m := &gatedModule{}
	h, err := host.NewStrict(m)
	if err != nil {
		t.Fatal(err)
	}
	checkStatus(t, h.Handler(), "/health/live", 204)
	checkStatus(t, h.Handler(), "/health/ready", 503)
	checkStatus(t, h.Handler(), "/gated", 503)
	checkStatus(t, h.Handler(), "/missing", 404)
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, h.Handler(), "/gated", 204)
	h.BeginShutdown()
	checkStatus(t, h.Handler(), "/health/live", 204)
	checkStatus(t, h.Handler(), "/health/ready", 503)
	checkStatus(t, h.Handler(), "/gated", 503)
	if err := h.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, h.Handler(), "/gated", 503)
	if m.startCount.Load() != 1 || m.stopCount.Load() != 1 {
		t.Fatal("unexpected lifecycle counts")
	}
}

func TestShutdownDuringStartupNeverReopensRoutes(t *testing.T) {
	m := &gatedModule{entered: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(m.release) }) }
	t.Cleanup(release)
	h, err := host.New(m)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.Start(context.Background()) }()
	select {
	case <-m.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("module startup did not start")
	}
	checkStatus(t, h.Handler(), "/gated", 503)
	h.BeginShutdown()
	release()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "shutdown during startup") {
			t.Fatalf("startup was not canceled by shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("startup did not finish")
	}
	checkStatus(t, h.Handler(), "/gated", 503)
	checkStatus(t, h.Handler(), "/health/ready", 503)
	if m.startCount.Load() != 1 || m.stopCount.Load() != 1 {
		t.Fatal("started module was not rolled back")
	}
	if err := h.Start(context.Background()); err == nil {
		t.Fatal("shutdown host restarted")
	}
	if err := h.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.stopCount.Load() != 1 {
		t.Fatal("module stopped more than once")
	}
}

func TestShutdownBeforeStartupNeverStartsModules(t *testing.T) {
	m := &gatedModule{}
	h, err := host.New(m)
	if err != nil {
		t.Fatal(err)
	}
	h.BeginShutdown()
	if err := h.Start(context.Background()); err == nil {
		t.Fatal("shutdown host started")
	}
	if m.startCount.Load() != 0 {
		t.Fatal("module started during shutdown")
	}
	if err := h.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/gated", nil))
	if w.Code != 503 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("shutdown response: status=%d cache=%q", w.Code, w.Header().Get("Cache-Control"))
	}
}

func TestFailedStartupKeepsRegisteredRoutesClosed(t *testing.T) {
	var log []string
	first := &testModule{name: "first", path: "/first", log: &log}
	second := &testModule{name: "second", path: "/second", deps: []string{"first"}, startErr: context.DeadlineExceeded, log: &log}
	h, err := host.New(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err == nil {
		t.Fatal("startup unexpectedly succeeded")
	}
	checkStatus(t, h.Handler(), "/first", 503)
	checkStatus(t, h.Handler(), "/second", 503)
	checkStatus(t, h.Handler(), "/health/ready", 503)
	if len(log) != 3 || log[0] != "start:first" || log[1] != "start:second" || log[2] != "stop:first" {
		t.Fatalf("rollback order: %v", log)
	}
}
