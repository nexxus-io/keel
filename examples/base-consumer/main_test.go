package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.invalid/keel-consumer-example/internal/examplemodule"
	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
)

func TestOptionalModuleIsolated(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		modules := []module.Module{}
		if enabled {
			modules = append(modules, &examplemodule.Module{})
		}
		h, err := host.NewStrict(modules...)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		h.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/example/hello", nil))
		want := http.StatusNotFound
		if enabled {
			want = http.StatusOK
		}
		if response.Code != want {
			t.Errorf("enabled=%v status=%d want=%d", enabled, response.Code, want)
		}
		if err := h.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}
