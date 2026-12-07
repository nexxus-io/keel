// Package host assembles explicitly provided modules without importing business code.
package host

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/module"
)

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var httpPrefix = regexp.MustCompile(`^/[A-Za-z0-9/_-]+$`)

// ErrModulePanic identifies a synchronous module lifecycle or readiness panic.
// Panic values are deliberately omitted from errors because they may contain
// credentials or other sensitive module data.
var ErrModulePanic = errors.New("module panicked")

// Host is a single-use lifecycle. Supply only modules enabled for this process.
type Host struct {
	mu      sync.Mutex
	router  *gin.Engine
	modules []module.Module
	started []module.Module
	state   state
	gate    atomic.Uint32
}

type state uint8

const (
	created state = iota
	running
	stopped
)

const (
	gatePending uint32 = iota
	gateOpen
	gateClosed
)

// New validates dependencies and registers routes on a private router. No
// module may depend on the host to discover other modules at runtime.
func New(modules ...module.Module) (*Host, error) {
	return newHost(false, modules...)
}

// NewStrict requires explicit bindings to the exact assembled instances for
// every declared dependency. New retains name-only compatibility with older
// modules but still validates bindings when they are declared.
func NewStrict(modules ...module.Module) (*Host, error) {
	return newHost(true, modules...)
}

func newHost(strict bool, modules ...module.Module) (*Host, error) {
	ordered, err := order(modules)
	if err != nil {
		return nil, err
	}
	if err := validateBindings(ordered, strict); err != nil {
		return nil, err
	}
	if err := validatePrefixes(ordered); err != nil {
		return nil, err
	}
	router := gin.New()
	router.Use(gin.Recovery())
	h := &Host{router: router, modules: ordered}
	router.GET("/health/live", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.GET("/health/ready", func(c *gin.Context) {
		if h.gate.Load() != gateOpen {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		for _, m := range h.modules {
			if checker, ok := m.(module.Readiness); ok {
				if err, _ := invoke(ctx, checker.Ready); err != nil {
					c.Status(http.StatusServiceUnavailable)
					return
				}
			}
		}
		if h.gate.Load() != gateOpen {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
	})
	for _, m := range ordered {
		if err := register(router, m, &h.gate); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// Handler is available before Start. Registered module routes return 503 until
// startup succeeds and after shutdown begins; health and missing routes remain available.
func (h *Host) Handler() http.Handler { return h.router }

// BeginShutdown marks the host unready and rejects new module requests before
// the HTTP server drains those already admitted. It is irreversible.
func (h *Host) BeginShutdown() { h.gate.Store(gateClosed) }

// Start starts modules in dependency order and rolls back on failure.
func (h *Host) Start(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state != created || h.gate.Load() != gatePending {
		return errors.New("host already started or stopped")
	}
	for _, m := range h.modules {
		if err := ctx.Err(); err != nil {
			return h.rollback(ctx, err)
		}
		err, panicked := invoke(ctx, m.Start)
		if err != nil {
			if panicked {
				// Unlike a returned error, a panic may have interrupted the
				// module before it could clean up its partial startup.
				h.started = append(h.started, m)
			}
			return h.rollback(ctx, fmt.Errorf("start module %q: %w", m.Name(), err))
		}
		h.started = append(h.started, m)
	}
	if err := ctx.Err(); err != nil {
		return h.rollback(ctx, err)
	}
	if !h.gate.CompareAndSwap(gatePending, gateOpen) {
		return h.rollback(ctx, errors.New("host shutdown during startup"))
	}
	h.state = running
	return nil
}

func (h *Host) rollback(ctx context.Context, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	h.gate.Store(gateClosed)
	h.state = stopped
	return errors.Join(cause, h.stopModules(cleanup))
}

// Stop marks the host unready, then stops modules in reverse dependency order.
// HTTP servers should drain in-flight requests before calling Stop.
func (h *Host) Stop(ctx context.Context) error {
	h.gate.Store(gateClosed)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == stopped {
		return nil
	}
	h.state = stopped
	return h.stopModules(ctx)
}

func (h *Host) stopModules(ctx context.Context) error {
	var errs []error
	for i := len(h.started) - 1; i >= 0; i-- {
		m := h.started[i]
		if err, _ := invoke(ctx, m.Stop); err != nil {
			errs = append(errs, fmt.Errorf("stop module %q: %w", m.Name(), err))
		}
	}
	h.started = nil
	return errors.Join(errs...)
}

// invoke only isolates synchronous panics in this call. Background goroutines
// remain the module's responsibility. The completed flag also handles
// panic(nil) when legacy panicnil runtime behavior is enabled.
func invoke(ctx context.Context, fn func(context.Context) error) (err error, panicked bool) {
	completed := false
	defer func() {
		if !completed {
			_ = recover()
			err, panicked = ErrModulePanic, true
		}
	}()
	err = fn(ctx)
	completed = true
	return err, false
}

func register(router *gin.Engine, m module.Module, gate *atomic.Uint32) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("register module %q: %v", m.Name(), p)
		}
	}()
	var group *gin.RouterGroup
	if prefix := m.HTTPPrefix(); prefix != "" {
		group = router.Group(prefix)
		group.Use(func(c *gin.Context) {
			if gate.Load() != gateOpen {
				c.Header("Cache-Control", "no-store")
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
			c.Next()
		})
	}
	if err = m.RegisterRoutes(&scopedRouter{group: group}); err != nil {
		return fmt.Errorf("register module %q: %w", m.Name(), err)
	}
	return nil
}

type scopedRouter struct{ group *gin.RouterGroup }

func (r *scopedRouter) Use(handlers ...gin.HandlerFunc) {
	if r.group == nil {
		panic("module has no HTTP prefix")
	}
	r.group.Use(handlers...)
}

func (r *scopedRouter) Handle(method, relative string, handlers ...gin.HandlerFunc) error {
	if r.group == nil {
		return errors.New("module has no HTTP prefix")
	}
	if relative != "" && (!strings.HasPrefix(relative, "/") || path.Clean(relative) != relative || strings.ContainsAny(relative, `?#\\`)) {
		return errors.New("route must be a clean relative path")
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
	default:
		return errors.New("unsupported HTTP method")
	}
	if len(handlers) == 0 {
		return errors.New("route handler is required")
	}
	r.group.Handle(method, relative, handlers...)
	return nil
}

func validateBindings(modules []module.Module, strict bool) error {
	assembled := make(map[string]module.Module, len(modules))
	for _, m := range modules {
		assembled[m.Name()] = m
	}
	for _, consumer := range modules {
		required := make(map[string]bool)
		for _, name := range consumer.Requires() {
			if required[name] && strict {
				return fmt.Errorf("module %q declares duplicate dependency %q", consumer.Name(), name)
			}
			required[name] = true
		}
		declarer, ok := consumer.(module.BoundDependencies)
		if !ok {
			if strict && len(required) != 0 {
				return fmt.Errorf("module %q lacks dependency instance bindings", consumer.Name())
			}
			continue
		}
		seen := make(map[string]bool)
		for _, binding := range declarer.DependencyBindings() {
			if nilModule(binding) {
				return fmt.Errorf("module %q has nil dependency binding", consumer.Name())
			}
			name := binding.Name()
			if !required[name] || seen[name] {
				return fmt.Errorf("module %q has unexpected or duplicate dependency binding %q", consumer.Name(), name)
			}
			seen[name] = true
			actual := assembled[name]
			if reflect.ValueOf(binding).Kind() == reflect.Pointer && reflect.TypeOf(binding).Elem().Size() == 0 {
				return fmt.Errorf("module %q dependency %q has zero-sized identity", consumer.Name(), name)
			}
			if nilModule(actual) || reflect.ValueOf(binding).Kind() != reflect.Pointer || reflect.ValueOf(actual).Kind() != reflect.Pointer || binding != actual {
				return fmt.Errorf("module %q dependency %q is not the assembled instance", consumer.Name(), name)
			}
		}
		if len(seen) != len(required) {
			return fmt.Errorf("module %q has incomplete dependency instance bindings", consumer.Name())
		}
	}
	return nil
}

func validatePrefixes(modules []module.Module) error {
	seen := []string{"/health"}
	for _, m := range modules {
		prefix := m.HTTPPrefix()
		if prefix == "" {
			continue
		}
		if prefix == "/" || !httpPrefix.MatchString(prefix) || path.Clean(prefix) != prefix {
			return fmt.Errorf("module %q has invalid HTTP prefix", m.Name())
		}
		for _, other := range seen {
			if prefix == other || strings.HasPrefix(prefix, other+"/") || strings.HasPrefix(other, prefix+"/") {
				return fmt.Errorf("module %q has overlapping HTTP prefix %q", m.Name(), prefix)
			}
		}
		seen = append(seen, prefix)
	}
	return nil
}

func order(modules []module.Module) ([]module.Module, error) {
	byName := make(map[string]module.Module, len(modules))
	for _, m := range modules {
		if nilModule(m) {
			return nil, errors.New("nil module")
		}
		name := m.Name()
		if !moduleName.MatchString(name) {
			return nil, fmt.Errorf("invalid module name %q", name)
		}
		if _, exists := byName[name]; exists {
			return nil, fmt.Errorf("duplicate module %q", name)
		}
		byName[name] = m
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	visited := make(map[string]uint8, len(names))
	ordered := make([]module.Module, 0, len(names))
	var visit func(string) error
	visit = func(name string) error {
		switch visited[name] {
		case 1:
			return fmt.Errorf("module dependency cycle at %q", name)
		case 2:
			return nil
		}
		m, ok := byName[name]
		if !ok {
			return fmt.Errorf("missing required module %q", name)
		}
		visited[name] = 1
		deps := append([]string(nil), m.Requires()...)
		sort.Strings(deps)
		for _, dep := range deps {
			if err := visit(dep); err != nil {
				return fmt.Errorf("module %q: %w", name, err)
			}
		}
		visited[name] = 2
		ordered = append(ordered, m)
		return nil
	}
	for _, name := range names {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func nilModule(m module.Module) bool {
	if m == nil {
		return true
	}
	v := reflect.ValueOf(m)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
