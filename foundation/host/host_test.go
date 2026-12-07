package host_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

type testModule struct {
	name       string
	deps       []string
	path       string
	relative   string
	background bool
	log        *[]string
	startErr   error
}

func (m *testModule) Name() string { return m.name }
func (m *testModule) HTTPPrefix() string {
	if m.background {
		return ""
	}
	if m.path != "" {
		return m.path
	}
	return "/" + m.name
}
func (m *testModule) Requires() []string { return m.deps }
func (m *testModule) RegisterRoutes(r module.Router) error {
	if m.path != "" {
		return r.Handle(http.MethodGet, m.relative, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	}
	return nil
}
func (m *testModule) Start(context.Context) error {
	*m.log = append(*m.log, "start:"+m.name)
	return m.startErr
}
func (m *testModule) Stop(context.Context) error {
	*m.log = append(*m.log, "stop:"+m.name)
	return nil
}

type readinessModule struct {
	*testModule
	healthy atomic.Bool
}

func (m *readinessModule) Ready(context.Context) error {
	if !m.healthy.Load() {
		return errors.New("dependency unavailable")
	}
	return nil
}

func TestDependencyReadiness(t *testing.T) {
	var log []string
	m := &readinessModule{testModule: &testModule{name: "identity", log: &log}}
	m.healthy.Store(true)
	h, err := host.New(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Stop(context.Background()) })
	checkStatus(t, h.Handler(), "/health/ready", 204)
	m.healthy.Store(false)
	checkStatus(t, h.Handler(), "/health/live", 204)
	checkStatus(t, h.Handler(), "/health/ready", 503)
}

func TestLifecycleAndOptionalModule(t *testing.T) {
	var log []string
	base := &testModule{name: "identity", path: "/identity", log: &log}
	sample := &testModule{name: "sample", deps: []string{"identity"}, path: "/sample", log: &log}

	withSample, err := host.New(sample, base)
	if err != nil {
		t.Fatal(err)
	}
	checkStatus(t, withSample.Handler(), "/health/ready", 503)
	if err := withSample.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, withSample.Handler(), "/health/ready", 204)
	checkStatus(t, withSample.Handler(), "/sample", 204)
	if err := withSample.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, withSample.Handler(), "/health/ready", 503)
	want := []string{"start:identity", "start:sample", "stop:sample", "stop:identity"}
	if !reflect.DeepEqual(log, want) {
		t.Fatalf("lifecycle %v, want %v", log, want)
	}

	withoutSample, err := host.New(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := withoutSample.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = withoutSample.Stop(context.Background()) })
	checkStatus(t, withoutSample.Handler(), "/identity", 204)
	checkStatus(t, withoutSample.Handler(), "/sample", 404)
	background, err := host.New(&testModule{name: "scheduler", background: true, log: &log})
	if err != nil {
		t.Fatal(err)
	}
	if err := background.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := background.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestValidationAndRollback(t *testing.T) {
	var log []string
	one := &testModule{name: "one", log: &log}
	missing := &testModule{name: "two", deps: []string{"missing"}, log: &log}
	cycle := &testModule{name: "two", deps: []string{"one"}, log: &log}
	cycleOne := &testModule{name: "one", deps: []string{"two"}, log: &log}
	duplicatePath := &testModule{name: "two", path: "/same", log: &log}
	withPath := &testModule{name: "one", path: "/same", log: &log}
	for _, tt := range []struct {
		name     string
		modules  []module.Module
		contains string
	}{
		{"duplicate", []module.Module{one, one}, "duplicate"},
		{"missing", []module.Module{missing}, "missing required"},
		{"cycle", []module.Module{cycle, cycleOne}, "cycle"},
		{"route conflict", []module.Module{duplicatePath, withPath}, "overlapping"},
		{"prefix escape", []module.Module{&testModule{name: "evil", path: "/evil", relative: "/../health/live", log: &log}}, "register module"},
		{"reserved health", []module.Module{&testModule{name: "evil", path: "/health/live", log: &log}}, "overlapping"},
		{"nil", []module.Module{(*testModule)(nil)}, "nil"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := host.New(tt.modules...)
			if err == nil || !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("got %v", err)
			}
		})
	}
	failure := errors.New("unavailable")
	two := &testModule{name: "two", deps: []string{"one"}, log: &log, startErr: failure}
	h, err := host.New(two, one)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
	if want := []string{"start:one", "start:two", "stop:one"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v", log)
	}
	checkStatus(t, h.Handler(), "/health/ready", 503)
}

func checkStatus(t *testing.T, h http.Handler, path string, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != want {
		t.Fatalf("%s status %d, want %d", path, w.Code, want)
	}
}
