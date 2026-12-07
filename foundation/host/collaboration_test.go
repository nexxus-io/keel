package host_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

// The consuming module declares the narrow contract it needs. The host does
// not look up services or know either module's implementation.
type deviceReader interface {
	DeviceName(context.Context, string) (string, error)
}

type catalogModule struct{ started atomic.Bool }

func (*catalogModule) Name() string       { return "catalog" }
func (*catalogModule) HTTPPrefix() string { return "/catalog" }
func (*catalogModule) Requires() []string { return nil }
func (*catalogModule) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "", func(c *gin.Context) { c.Status(http.StatusNoContent) })
}
func (m *catalogModule) Start(context.Context) error { m.started.Store(true); return nil }
func (m *catalogModule) Stop(context.Context) error  { m.started.Store(false); return nil }
func (m *catalogModule) DeviceName(_ context.Context, id string) (string, error) {
	if !m.started.Load() || id != "device-1" {
		return "", errors.New("device unavailable")
	}
	return "switch", nil
}

type reportModule struct {
	devices  deviceReader
	provider module.Module
}

func (*reportModule) Name() string                          { return "report" }
func (*reportModule) HTTPPrefix() string                    { return "/report" }
func (*reportModule) Requires() []string                    { return []string{"catalog"} }
func (m *reportModule) DependencyBindings() []module.Module { return []module.Module{m.provider} }
func (*reportModule) Start(context.Context) error           { return nil }
func (*reportModule) Stop(context.Context) error            { return nil }
func (m *reportModule) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "", func(c *gin.Context) {
		name, err := m.devices.DeviceName(c.Request.Context(), "device-1")
		if err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.String(http.StatusOK, name)
	})
}

func TestModulesCommunicateThroughExplicitPort(t *testing.T) {
	provider := &catalogModule{}
	consumer := &reportModule{devices: provider, provider: provider} // Composition root connects the modules.
	h, err := host.NewStrict(consumer, provider)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Stop(context.Background()) })
	w := httptest.NewRecorder()
	h.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/report", nil))
	if w.Code != 200 || w.Body.String() != "switch" {
		t.Fatalf("module collaboration status=%d", w.Code)
	}

	if _, err := host.NewStrict(consumer); err == nil {
		t.Fatal("missing dependency accepted")
	}
	if _, err := host.NewStrict(consumer, &catalogModule{}); err == nil {
		t.Fatal("different provider instance accepted")
	}
	withoutConsumer, err := host.NewStrict(&catalogModule{})
	if err != nil {
		t.Fatal(err)
	}
	if err := withoutConsumer.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = withoutConsumer.Stop(context.Background()) })
	checkStatus(t, withoutConsumer.Handler(), "/catalog", http.StatusNoContent)
	checkStatus(t, withoutConsumer.Handler(), "/report", http.StatusNotFound)
}
