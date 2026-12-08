package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/nexxus-io/keel/foundation/internal/strictjson"
)

var documentName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// Declaration is an opaque typed startup configuration requirement. Only the
// composition root submits declarations for enabled modules. A declaration
// cannot open runtime resources; its sources and validator only load/validate.
type Declaration interface {
	name() string
	load(context.Context) ([]byte, error)
}

// Document binds a JSON schema, defaults, validation and ordered overlays to
// a typed value. Use plain exported JSON fields. Later overlays replace an
// entire top-level field (including arrays and nested objects). No I/O occurs
// during declaration. Defaults are constructed afresh for each load.
type Document[T any] struct {
	id       string
	defaults func() T
	validate func(T) error
	sources  []Source
}

func Declare[T any](name string, defaults func() T, validate func(T) error, sources ...Source) *Document[T] {
	return &Document[T]{id: name, defaults: defaults, validate: validate, sources: append([]Source(nil), sources...)}
}
func (d *Document[T]) name() string {
	if d == nil {
		return ""
	}
	return d.id
}
func (d *Document[T]) load(ctx context.Context) ([]byte, error) {
	if d.defaults == nil || d.validate == nil {
		return nil, errors.New("defaults and validator are required")
	}
	initial, err := json.Marshal(d.defaults())
	if err != nil {
		return nil, errors.New("invalid defaults")
	}
	fields, err := documentFields(initial)
	if err != nil {
		return nil, errors.New("invalid defaults")
	}
	for i, source := range d.sources {
		if source == nil {
			return nil, fmt.Errorf("source %d is missing", i)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := source.Load(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, fmt.Errorf("source %d unavailable", i)
		}
		overlay, err := documentFields(data)
		if err != nil {
			return nil, fmt.Errorf("source %d invalid JSON", i)
		}
		// Validate each overlay against the declared schema even if a later source
		// overwrites it. Never silently accept misspelled keys or invalid types.
		var check T
		if decodeDocument(data, &check) != nil {
			return nil, fmt.Errorf("source %d does not match schema", i)
		}
		for k, v := range overlay {
			fields[k] = v
		}
	}
	merged, err := json.Marshal(fields)
	if err != nil || len(merged) > 1<<20 {
		return nil, errors.New("cannot merge configuration or merged document too large")
	}
	var value T
	if decodeDocument(merged, &value) != nil {
		return nil, errors.New("configuration does not match schema")
	}
	if d.validate(value) != nil {
		return nil, errors.New("configuration validation failed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return merged, nil
}
func documentFields(data []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(data) > 1<<20 || len(trimmed) == 0 || trimmed[0] != '{' || strictjson.Validate(data) != nil {
		return nil, errors.New("invalid document")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return nil, errors.New("invalid document")
	}
	return fields, nil
}
func decodeDocument(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

// Snapshot contains only configuration declarations actually loaded. It is
// scoped to one composition root, not a global service locator. Read returns
// a fresh typed value so caller mutations cannot alter the loaded snapshot.
type Snapshot struct{ values map[Declaration][]byte }

// LoadDocuments validates declarations before any source is fetched, then loads
// every enabled document. On failure no partial snapshot is returned. The root
// must call resource initializers only after this and cross-document validation.
func LoadDocuments(ctx context.Context, declarations ...Declaration) (*Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, d := range declarations {
		if d == nil || !documentName.MatchString(d.name()) {
			return nil, errors.New("invalid configuration declaration")
		}
		if seen[d.name()] {
			return nil, fmt.Errorf("duplicate configuration declaration %q", d.name())
		}
		seen[d.name()] = true
	}
	values := make(map[Declaration][]byte, len(declarations))
	for _, d := range declarations {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v, err := d.load(ctx)
		if err != nil {
			return nil, fmt.Errorf("configuration %q: %w", d.name(), err)
		}
		values[d] = v
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Snapshot{values: values}, nil
}
func (d *Document[T]) Read(snapshot *Snapshot) (T, error) {
	var result T
	if d == nil || snapshot == nil {
		return result, errors.New("configuration snapshot unavailable")
	}
	data, ok := snapshot.values[d]
	if !ok {
		return result, errors.New("configuration not declared for this snapshot")
	}
	if decodeDocument(data, &result) != nil {
		return result, errors.New("configuration snapshot invalid")
	}
	return result, nil
}
