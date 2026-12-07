package httpjson_test

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nexxus-io/keel/foundation/httpjson"
)

func TestDecodeStrictContract(t *testing.T) {
	for _, tc := range []struct {
		name, body, contentType string
		limit                   int64
		want                    error
	}{
		{"valid", `{"name":"alice","scope":{"kind":"all"}}`, "application/json; charset=utf-8", 1000, nil},
		{"wrong content", `{}`, "text/plain", 1000, httpjson.ErrJSONRequired},
		{"too large", `{"name":"long"}`, "application/json", 5, httpjson.ErrTooLarge},
		{"duplicate", `{"name":"a","name":"b"}`, "application/json", 1000, httpjson.ErrInvalid},
		{"nested duplicate", `{"scope":{"kind":"all","kind":"self"}}`, "application/json", 1000, httpjson.ErrInvalid},
		{"unicode alias", `{"ſcope":{}}`, "application/json", 1000, httpjson.ErrInvalid},
		{"case alias", `{"NAME":"a"}`, "application/json", 1000, httpjson.ErrInvalid},
		{"unknown", `{"unknown":1}`, "application/json", 1000, httpjson.ErrInvalid},
		{"null", `{"name":null}`, "application/json", 1000, httpjson.ErrInvalid},
		{"trailing", `{} {}`, "application/json", 1000, httpjson.ErrInvalid},
		{"invalid utf8", string([]byte{'{', '"', 'n', 'a', 'm', 'e', '"', ':', '"', 0xff, '"', '}'}), "application/json", 1000, httpjson.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			var out struct {
				Name  string `json:"name"`
				Scope struct {
					Kind string `json:"kind"`
				} `json:"scope"`
			}
			if err := httpjson.Decode(w, req, tc.limit, &out); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
