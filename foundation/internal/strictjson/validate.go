// Package strictjson validates the shared JSON syntax rules for trusted
// configuration and HTTP inputs before decoding into typed Go structures.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var errInvalid = errors.New("invalid JSON")

// Validate rejects invalid UTF-8, duplicate or noncanonical object keys,
// null values, trailing data and deeply nested input. It never returns input.
func Validate(data []byte) error {
	if !utf8.Valid(data) {
		return errInvalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if err := value(d, 0); err != nil {
		return errInvalid
	}
	if _, err := d.Token(); err != io.EOF {
		return errInvalid
	}
	return nil
}

func value(d *json.Decoder, depth int) error {
	if depth > 32 {
		return errInvalid
	}
	token, err := d.Token()
	if err != nil || token == nil {
		return errInvalid
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			keyToken, err := d.Token()
			if err != nil {
				return errInvalid
			}
			key, ok := keyToken.(string)
			if !ok {
				return errInvalid
			}
			for _, ch := range key {
				if (ch < 'a' || ch > 'z') && ch != '_' {
					return errInvalid
				}
			}
			if seen[key] {
				return errInvalid
			}
			seen[key] = true
			if err := value(d, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err := value(d, depth+1); err != nil {
				return err
			}
		}
	default:
		return errInvalid
	}
	_, err = d.Token()
	return err
}
