// Package httpjson provides strict, size-limited JSON decoding for HTTP adapters.
package httpjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/nexxus-io/keel/foundation/internal/strictjson"
)

var (
	ErrJSONRequired = errors.New("application/json is required")
	ErrTooLarge     = errors.New("request body too large")
	ErrInvalid      = errors.New("invalid JSON request")
)

// Decode accepts one UTF-8 JSON value, canonical lowercase ASCII object keys,
// no duplicates or nulls, and only fields present in out. It returns generic
// errors that never include request content. maxBytes must be positive.
func Decode(w http.ResponseWriter, r *http.Request, maxBytes int64, out any) error {
	if w == nil || r == nil || r.Body == nil || out == nil || maxBytes < 1 {
		return ErrInvalid
	}
	contentTypes := r.Header.Values("Content-Type")
	if len(contentTypes) != 1 {
		return ErrJSONRequired
	}
	media, _, err := mime.ParseMediaType(contentTypes[0])
	if err != nil || media != "application/json" {
		return ErrJSONRequired
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrTooLarge
	}
	if err != nil || strictjson.Validate(body) != nil {
		return ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return ErrInvalid
	}
	return nil
}
