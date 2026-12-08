package resource_test

import (
	"context"
	"errors"
	"github.com/nexxus-io/keel/foundation/resource"
	"reflect"
	"testing"
)

func TestRollbackAndReadiness(t *testing.T) {
	ctx := context.Background()
	var actions []string
	declare := func(n string, fail bool) *resource.Binding[string] {
		return resource.Declare(n, func(context.Context) (string, error) { actions = append(actions, "open "+n); return n, nil }, func(context.Context, string) error {
			if fail {
				return errors.New("secret")
			}
			return nil
		}, func(context.Context, string) error { actions = append(actions, "close "+n); return nil })
	}
	a, b := declare("a", false), declare("b", true)
	if g, err := resource.Open(ctx, ctx, a, b); g != nil || err == nil {
		t.Fatal("expected rollback")
	}
	if !reflect.DeepEqual(actions, []string{"open a", "open b", "close b", "close a"}) {
		t.Fatal(actions)
	}
	actions = nil
	g, err := resource.Open(ctx, ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	v, err := a.Read(g)
	if err != nil || v != "a" {
		t.Fatal(v, err)
	}
	if _, err = b.Read(g); err == nil {
		t.Fatal("undeclared resource read")
	}
	if err = g.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	g.Close(ctx)
	g.Close(ctx)
	if !reflect.DeepEqual(actions, []string{"open a", "close a"}) {
		t.Fatal(actions)
	}
	if _, err = a.Read(g); err == nil {
		t.Fatal("read after close")
	}
}
