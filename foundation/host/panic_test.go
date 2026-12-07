package host_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

type panicModule struct {
	name, dependency string
	log              *[]string
	startPanic       bool
	stopPanic        bool
	readyPanic       bool
	stopErr          error
	onStart          func()
}

func (m *panicModule) Name() string     { return m.name }
func (*panicModule) HTTPPrefix() string { return "" }
func (m *panicModule) Requires() []string {
	if m.dependency == "" {
		return nil
	}
	return []string{m.dependency}
}
func (*panicModule) RegisterRoutes(module.Router) error { return nil }
func (m *panicModule) Start(context.Context) error {
	*m.log = append(*m.log, "start:"+m.name)
	if m.onStart != nil {
		m.onStart()
	}
	if m.startPanic {
		panic("sensitive-start-value")
	}
	return nil
}

func TestStartPanicCleanupDoesNotInheritCancellation(t *testing.T) {
	var log []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := &panicModule{name: "first", log: &log}
	second := &panicModule{name: "second", dependency: "first", log: &log, startPanic: true, onStart: cancel}
	h, err := host.New(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); !errors.Is(err, host.ErrModulePanic) || errors.Is(err, context.Canceled) {
		t.Fatalf("cleanup did not get a fresh context: %v", err)
	}
	if want := []string{"start:first", "start:second", "stop:second", "stop:first"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("rollback order %v, want %v", log, want)
	}
}
func (m *panicModule) Stop(ctx context.Context) error {
	*m.log = append(*m.log, "stop:"+m.name)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if m.stopPanic {
		panic("sensitive-stop-value")
	}
	return m.stopErr
}
func (m *panicModule) Ready(context.Context) error {
	if m.readyPanic {
		panic("sensitive-ready-value")
	}
	return nil
}

func TestStartPanicRollsBackPartialModuleAndEarlierDependencies(t *testing.T) {
	var log []string
	cleanupErr := errors.New("cleanup failure")
	first := &panicModule{name: "first", log: &log, stopErr: cleanupErr}
	second := &panicModule{name: "second", dependency: "first", log: &log, startPanic: true, stopPanic: true}
	h, err := host.New(first, second)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Start(context.Background())
	if !errors.Is(err, host.ErrModulePanic) || !errors.Is(err, cleanupErr) {
		t.Fatalf("expected start panic and cleanup failure: %v", err)
	}
	if strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("panic value leaked: %v", err)
	}
	if want := []string{"start:first", "start:second", "stop:second", "stop:first"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("rollback order %v, want %v", log, want)
	}
	checkStatus(t, h.Handler(), "/health/ready", 503)
	if err := h.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(log) != 4 {
		t.Fatalf("rollback ran more than once: %v", log)
	}
}

func TestStopPanicDoesNotPreventStoppingDependencies(t *testing.T) {
	var log []string
	first := &panicModule{name: "first", log: &log}
	second := &panicModule{name: "second", dependency: "first", log: &log, stopPanic: true}
	h, err := host.New(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(context.Background()); !errors.Is(err, host.ErrModulePanic) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("stop panic was not safely reported: %v", err)
	}
	if want := []string{"start:first", "start:second", "stop:second", "stop:first"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("stop order %v, want %v", log, want)
	}
}

func TestReadinessPanicFailsClosedAndCanRecover(t *testing.T) {
	var log []string
	m := &panicModule{name: "one", log: &log, readyPanic: true}
	h, err := host.New(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Stop(context.Background()) })
	checkStatus(t, h.Handler(), "/health/live", 204)
	checkStatus(t, h.Handler(), "/health/ready", 503)
	m.readyPanic = false
	checkStatus(t, h.Handler(), "/health/ready", 204)
}
