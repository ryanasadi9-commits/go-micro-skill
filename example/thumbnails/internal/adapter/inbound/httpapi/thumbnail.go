package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
)

type thumbnailHandler struct {
	thumbnails commands.ThumbnailCommands
	maxBody    int64
}

// The image format comes from the body's bytes, never from its Content-Type.
func (h thumbnailHandler) makeThumbnail(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	res, err := h.thumbnails.MakeThumbnail(r.Context(), commands.MakeThumbnailCommand{
		Image:  bodyReader{http.MaxBytesReader(w, r.Body, h.maxBody)},
		Width:  dimension(q.Get("width")),
		Height: dimension(q.Get("height")),
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", res.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(res.Image)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Image) // the client may be gone; nothing left to report
	return nil
}

func dimension(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// bodyReader turns the failures of reading a request body into errors the
// service can act on, because the service knows no HTTP.
type bodyReader struct{ r io.Reader }

func (b bodyReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	var tooBig *http.MaxBytesError
	switch {
	case err == nil || errors.Is(err, io.EOF):
		return n, err
	case errors.As(err, &tooBig):
		return n, errBodyTooLarge
	default: // the client disconnected or sent too slowly
		return n, fmt.Errorf("%w: %w", errIncompleteBody, err)
	}
}
