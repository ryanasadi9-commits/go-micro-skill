// Package jsonbody reads one JSON request body with a size limit.
package jsonbody

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/httpserver"
)

var ErrBadJSON = errs.New(errs.Invalid, "INVALID_JSON",
	"request body must be one JSON object with only the documented fields")

// Decode reads exactly one JSON object of at most limit bytes into dst and
// rejects unknown fields, which catches client typos. Ignore unknown fields
// instead if clients may send fields from a newer API version.
func Decode(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return httpserver.ErrBodyTooLarge
		}
		return ErrBadJSON
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrBadJSON
	}
	return nil
}
