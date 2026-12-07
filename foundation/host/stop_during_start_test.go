package host

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nexxus-io/keel/foundation/module"
)

type delayedStart struct {
	entered, release chan struct{}
	stops            atomic.Int32
}

func (*delayedStart) Name() string                       { return "delayed" }
func (*delayedStart) HTTPPrefix() string                 { return "" }
func (*delayedStart) Requires() []string                 { return nil }
func (*delayedStart) RegisterRoutes(module.Router) error { return nil }
func (m *delayedStart) Start(context.Context) error      { close(m.entered); <-m.release; return nil }
func (m *delayedStart) Stop(context.Context) error       { m.stops.Add(1); return nil }

func TestStopDuringStartupClosesGateAndRollsBack(t *testing.T) {
	m := &delayedStart{entered: make(chan struct{}), release: make(chan struct{})}
	h, err := New(m)
	if err != nil {
		t.Fatal(err)
	}
	started, stopped := make(chan error, 1), make(chan error, 1)
	go func() { started <- h.Start(context.Background()) }()
	select {
	case <-m.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("module startup did not start")
	}
	go func() { stopped <- h.Stop(context.Background()) }()
	deadline := time.Now().Add(3 * time.Second)
	for h.gate.Load() != gateClosed {
		if time.Now().After(deadline) {
			close(m.release)
			t.Fatal("stop did not close gate during startup")
		}
		runtime.Gosched()
	}
	close(m.release)
	select {
	case err := <-started:
		if err == nil {
			t.Fatal("startup succeeded after stop")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("startup did not finish")
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stop did not finish")
	}
	if m.stops.Load() != 1 || h.gate.Load() != gateClosed {
		t.Fatalf("stops=%d gate=%d", m.stops.Load(), h.gate.Load())
	}
}
