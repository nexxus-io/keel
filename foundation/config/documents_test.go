package config_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/foundation/config"
)

type moduleConfig struct {
	Timeout int      `json:"timeout"`
	Pools   []string `json:"pools"`
}
type sourceFunc func(context.Context) ([]byte, error)

func (f sourceFunc) Load(ctx context.Context) ([]byte, error) { return f(ctx) }
func defaults() moduleConfig                                  { return moduleConfig{Timeout: 10, Pools: []string{}} }
func valid(c moduleConfig) error {
	if c.Timeout < 1 {
		return errors.New("invalid timeout secret")
	}
	return nil
}
func TestTypedDocumentsLoadOnlySelectedAndCopy(t *testing.T) {
	calls := 0
	off := config.Declare("disabled", defaults, valid, sourceFunc(func(context.Context) ([]byte, error) { calls++; return nil, errors.New("offline") }))
	on := config.Declare("enabled", defaults, valid, source(`{"timeout":15,"pools":["main","reporting"]}`), source(`{"pools":["main"]}`))
	snap, err := config.LoadDocuments(context.Background(), on)
	if err != nil {
		t.Fatal(err)
	}
	c, err := on.Read(snap)
	if err != nil || c.Timeout != 15 || len(c.Pools) != 1 || c.Pools[0] != "main" {
		t.Fatalf("bad document: %v", err)
	}
	c.Pools[0] = "mutated"
	c2, _ := on.Read(snap)
	if c2.Pools[0] != "main" {
		t.Fatal("snapshot mutated")
	}
	if _, err = off.Read(snap); err == nil || calls != 0 {
		t.Fatal("disabled configuration loaded")
	}
}
func TestDocumentValidationFailsClosed(t *testing.T) {
	for _, value := range []string{`{"timeout":0}`, `{"timeout":null}`, `{"timeout":1,"timeout":2}`, `{"unknown":"secret"}`, `{"timeout":"secret"}`} {
		d := config.Declare("enabled", defaults, valid, source(value))
		snap, err := config.LoadDocuments(context.Background(), d)
		if err == nil || snap != nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected failure semantics: %v", err)
		}
	}
	calls := 0
	d := config.Declare("enabled", defaults, valid, sourceFunc(func(context.Context) ([]byte, error) { calls++; return []byte(`{}`), nil }))
	other := config.Declare("enabled", defaults, valid)
	if _, err := config.LoadDocuments(context.Background(), d, other); err == nil || calls != 0 {
		t.Fatal("duplicate declaration must fail before I/O")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := config.LoadDocuments(ctx, d); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
