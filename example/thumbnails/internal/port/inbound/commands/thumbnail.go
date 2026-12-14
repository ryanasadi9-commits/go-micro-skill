package commands

import (
	"context"
	"io"
)

type ThumbnailCommands interface {
	MakeThumbnail(ctx context.Context, cmd MakeThumbnailCommand) (MakeThumbnailResult, error)
}

// MakeThumbnailCommand carries the image as a reader, not bytes, so a request
// that waits for a free slot holds no image in memory. The transport bounds
// its length.
type MakeThumbnailCommand struct {
	Image  io.Reader
	Width  int
	Height int
}

type MakeThumbnailResult struct {
	Image       []byte
	ContentType string // image/png or image/jpeg
}
