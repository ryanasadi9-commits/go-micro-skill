// Package service has no outbound ports: the work is pure computation, so the
// service decodes, shrinks and encodes the image itself.
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"time"

	"github.com/yourorg/thumbnails/internal/domain"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
	"github.com/yourorg/thumbnails/pkg/imaging"
)

var _ commands.ThumbnailCommands = (*ThumbnailService)(nil)

// ThumbnailService runs a bounded number of jobs at once, because each one
// holds a decoded image in memory and keeps a CPU busy.
type ThumbnailService struct {
	slots   chan struct{}
	maxWait time.Duration
}

// NewThumbnailService returns a service that runs at most maxJobs jobs at
// once. A request waits at most maxWait for a free slot, then fails with
// domain.ErrBusy, so an overloaded replica sheds load instead of queueing
// until every caller times out.
func NewThumbnailService(maxJobs int, maxWait time.Duration) *ThumbnailService {
	return &ThumbnailService{slots: make(chan struct{}, maxJobs), maxWait: maxWait}
}

// MakeThumbnail checks the requested size, takes a slot before it reads the
// image, and checks the image's dimensions before it decodes the pixels:
// each step bounds the cost of the next. Decoding cannot be interrupted, so
// ctx is checked before it and between the bands of the shrink.
func (s *ThumbnailService) MakeThumbnail(
	ctx context.Context,
	cmd commands.MakeThumbnailCommand,
) (commands.MakeThumbnailResult, error) {
	box, err := domain.NewBox(cmd.Width, cmd.Height)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	release, err := s.acquire(ctx)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	defer release()

	data, err := io.ReadAll(cmd.Image)
	if err != nil {
		return commands.MakeThumbnailResult{}, fmt.Errorf("read image: %w", err)
	}
	cfg, name, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return commands.MakeThumbnailResult{}, decodeError(err)
	}
	format, err := domain.ParseFormat(name)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	if err := domain.CheckImageSize(cfg.Width, cfg.Height); err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return commands.MakeThumbnailResult{}, decodeError(err)
	}
	w, h := box.Fit(src.Bounds().Dx(), src.Bounds().Dy())
	thumb, err := imaging.Shrink(ctx, src, w, h)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	out, err := encode(thumb, format)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	return commands.MakeThumbnailResult{Image: out, ContentType: format.ContentType()}, nil
}

func (s *ThumbnailService) acquire(ctx context.Context) (release func(), err error) {
	release = func() { <-s.slots }
	select {
	case s.slots <- struct{}{}: // a free slot never waits, however short maxWait is
		return release, nil
	default:
	}
	timer := time.NewTimer(s.maxWait)
	defer timer.Stop()
	select {
	case s.slots <- struct{}{}:
		return release, nil
	case <-timer.C:
		return nil, domain.ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// decodeError classifies a decoder's failure. The decoders read only bytes
// already in memory, so every failure is the image's fault.
func decodeError(err error) error {
	var pngUnsupported png.UnsupportedError
	var jpegUnsupported jpeg.UnsupportedError
	if errors.Is(err, image.ErrFormat) || errors.As(err, &pngUnsupported) || errors.As(err, &jpegUnsupported) {
		return fmt.Errorf("%w: %w", domain.ErrUnsupportedImage, err)
	}
	return fmt.Errorf("%w: %w", domain.ErrCorruptImage, err)
}

// encode writes img in format f. A fresh encoding carries none of the
// upload's metadata, such as an EXIF location.
func encode(img image.Image, f domain.Format) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	switch f {
	case domain.PNG:
		err = png.Encode(&buf, img)
	case domain.JPEG:
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return nil, fmt.Errorf("encode %s thumbnail: %w", f, err)
	}
	return buf.Bytes(), nil
}
