// Package upload reads a request body as a plain io.Reader whose errors say
// what went wrong, so code that knows no HTTP can act on them.
package upload

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/httpserver"
)

var ErrIncompleteBody = errs.New(errs.Invalid, "INCOMPLETE_BODY", "the request body did not arrive in full")

// Reader reads at most limit bytes of r's body.
func Reader(w http.ResponseWriter, r *http.Request, limit int64) io.Reader {
	return reader{http.MaxBytesReader(w, r.Body, limit)}
}

type reader struct{ r io.Reader }

func (b reader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	var tooBig *http.MaxBytesError
	switch {
	case err == nil || errors.Is(err, io.EOF):
		return n, err
	case errors.As(err, &tooBig):
		return n, httpserver.ErrBodyTooLarge
	default: // the client disconnected or sent too slowly
		return n, fmt.Errorf("%w: %w", ErrIncompleteBody, err)
	}
}
