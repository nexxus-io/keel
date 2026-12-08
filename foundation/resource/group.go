// Package resource owns explicitly declared startup dependencies. A composition
// root initializes its selected resources after all configuration is validated,
// injects typed handles into modules, then closes the group after modules stop.
package resource

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
)

var validName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

// Declaration is an opaque resource descriptor. Factories must clean up any
// partially constructed resource if they return an error. Ready and Close may
// be omitted when the resource requires neither operation.
type Declaration interface {
	name() string
	open(context.Context) (entry, error)
}
type entry struct {
	value any
	ready func(context.Context) error
	close func(context.Context) error
}
type Binding[T any] struct {
	id      string
	factory func(context.Context) (T, error)
	ready   func(context.Context, T) error
	close   func(context.Context, T) error
}

func Declare[T any](name string, factory func(context.Context) (T, error), ready, close func(context.Context, T) error) *Binding[T] {
	return &Binding[T]{name, factory, ready, close}
}
func (b *Binding[T]) name() string {
	if b == nil {
		return ""
	}
	return b.id
}
func (b *Binding[T]) open(ctx context.Context) (entry, error) {
	if b.factory == nil {
		return entry{}, errors.New("missing resource factory")
	}
	v, err := b.factory(ctx)
	if err != nil {
		return entry{}, errors.New("resource factory failed")
	}
	e := entry{value: v}
	if b.ready != nil {
		e.ready = func(ctx context.Context) error { return b.ready(ctx, v) }
	}
	if b.close != nil {
		e.close = func(ctx context.Context) error { return b.close(ctx, v) }
	}
	return e, nil
}

// Group is scoped to one running application. Its handles may be shared by
// injected modules. Stop those modules before closing the group.
type Group struct {
	mu      sync.Mutex
	ordered []Declaration
	entries map[Declaration]entry
	closed  bool
}

// Open constructs resources in declaration order and rolls back in reverse
// order on failure. The rollback context is independent of startup cancellation.
func Open(ctx context.Context, rollback context.Context, declarations ...Declaration) (*Group, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rollback == nil {
		return nil, errors.New("rollback context required")
	}
	seen := map[string]bool{}
	for _, d := range declarations {
		if d == nil || !validName.MatchString(d.name()) {
			return nil, errors.New("invalid resource name")
		}
		if seen[d.name()] {
			return nil, fmt.Errorf("duplicate resource %q", d.name())
		}
		seen[d.name()] = true
	}
	g := &Group{entries: make(map[Declaration]entry)}
	fail := func(err error) (*Group, error) { return nil, errors.Join(err, g.Close(rollback)) }
	for _, d := range declarations {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		e, err := d.open(ctx)
		if err != nil {
			return fail(fmt.Errorf("resource %q initialization failed", d.name()))
		}
		g.entries[d] = e
		g.ordered = append(g.ordered, d)
		if e.ready != nil && e.ready(ctx) != nil {
			return fail(fmt.Errorf("resource %q not ready", d.name()))
		}
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	return g, nil
}
func (b *Binding[T]) Read(g *Group) (T, error) {
	var zero T
	if b == nil || g == nil {
		return zero, errors.New("resource group unavailable")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return zero, errors.New("resource group closed")
	}
	e, ok := g.entries[b]
	if !ok {
		return zero, errors.New("resource not declared in group")
	}
	v, ok := e.value.(T)
	if !ok {
		return zero, errors.New("resource type mismatch")
	}
	return v, nil
}
func (g *Group) Ready(ctx context.Context) error {
	if g == nil {
		return errors.New("resource group unavailable")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return errors.New("resource group closed")
	}
	for _, d := range g.ordered {
		if err := ctx.Err(); err != nil {
			return err
		}
		e := g.entries[d]
		if e.ready != nil && e.ready(ctx) != nil {
			return fmt.Errorf("resource %q not ready", d.name())
		}
	}
	return ctx.Err()
}
func (g *Group) Close(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil
	}
	g.closed = true
	var errs []error
	for i := len(g.ordered) - 1; i >= 0; i-- {
		d := g.ordered[i]
		if e := g.entries[d]; e.close != nil && e.close(ctx) != nil {
			errs = append(errs, fmt.Errorf("resource %q close failed", d.name()))
		}
	}
	return errors.Join(errs...)
}
