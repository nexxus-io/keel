package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestAssemblyInjectsOnlyEnabledModuleConfig(t *testing.T) {
	ctx := context.Background()
	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, mods, err := assemble(ctx, false, "", missing); err != nil || len(mods) != 0 {
		t.Fatalf("disabled module config must not load: %v", err)
	}
	if _, _, err := assemble(ctx, true, "", missing); err == nil {
		t.Fatal("required config failed open")
	}
	path := filepath.Join(t.TempDir(), "module.json")
	if err := os.WriteFile(path, []byte(`{"message":"injected"}`), 0600); err != nil {
		t.Fatal(err)
	}
	_, mods, err := assemble(ctx, true, "", path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := host.NewStrict(mods...)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer h.Stop(ctx)
	r := httptest.NewRecorder()
	h.Handler().ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/api/v1/example/hello", nil))
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "injected") {
		t.Fatal(r.Code, r.Body.String())
	}
}
