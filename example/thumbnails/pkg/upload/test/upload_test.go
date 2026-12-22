package upload_test

import (
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/thumbnails/pkg/upload"
)

func TestReaderSaysWhatWentWrong(t *testing.T) {
	read := func(body io.Reader, limit int64) (string, error) {
		req := httptest.NewRequestWithContext(t.Context(), "POST", "/", body)
		b, err := io.ReadAll(upload.Reader(httptest.NewRecorder(), req, limit))
		return string(b), err
	}
	if got, err := read(strings.NewReader("abc"), 3); err != nil || got != "abc" {
		t.Fatalf("within the limit: %q, %v", got, err)
	}
	if _, err := read(strings.NewReader("abcd"), 3); !errors.Is(err, httpserver.ErrBodyTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := read(iotest.ErrReader(io.ErrUnexpectedEOF), 3); !errors.Is(err, upload.ErrIncompleteBody) {
		t.Fatalf("a broken upload: %v", err)
	}
}
